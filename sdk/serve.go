// Package sdk 把实现了 plugin.Plugin 的包托管成外部进程插件（55-7c）。
//
// 与内置轨同一份契约代码：插件作者写 Go 接口，编进 krss（内置轨）或编成 pluginsrv（外部轨），二选一。
// 通信走 Unix socket + JSON（协议表见 docs/plugins/protocol.md；宿主侧适配器见 sdk/plugin/remote.go）：
//
//	GET  /ready                     就绪探针
//	GET  /meta                      Meta + 各扩展点清单
//	GET  /settings · PUT /settings  插件设置（存插件目录下的 settings.json）
//	POST /actions/:actionId/execute 动作执行（ActionRequest → {} / {"error"}）
//	POST /actions/:actionId/test    动作自测（{} → {} / {"error"}）
//	POST /actions/:actionId/invoke  界面直调（InvokeRequest → InvokeResult）
//	POST /entry-processors/:id      阅读期处理（{feed, entry} → {entry}）
//	POST /fetch-classifiers/:id     失败归类（{feed, statusCode, bodyHead, error} → {message}）
//	POST /decorate                  正文装饰区间（DecorateRequest → {decorations}）
//	POST /capabilities/:key         能力注册表派发（CapabilityRequest → CapabilityResult）
//	POST /public                    匿名公开只读路由（PublicHTTPRequest → PublicHTTPResponse）
//	GET  /ui/<rest>                 插件自带界面资源（56-26：实现 plugin.UIAssets 即可；
//	                                bridge.js 由 SDK 自己发，插件不必带）
//
// 安全：只听 krss 建好的 Unix socket（0600），token 从 KRSS_PLUGIN_SOCKET/TOKEN 环境变量拿，
// 每个请求都要带 X-Krss-Plugin-Token。不开 TCP、不监听局域网。
package sdk

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/kue02/krss/sdk/model"
	"github.com/kue02/krss/sdk/plugin"
)

// Serve 起 Unix socket 服务并阻塞到 ctx 取消 / 进程收到信号。
// p 是插件实现；socket 路径与 token 由宿主通过环境变量注入。
func Serve(ctx context.Context, p plugin.Plugin) error {
	socketPath := strings.TrimSpace(os.Getenv("KRSS_PLUGIN_SOCKET"))
	if socketPath == "" {
		return errors.New("sdk: KRSS_PLUGIN_SOCKET 未设置（应由 krss 宿主注入）")
	}
	token := strings.TrimSpace(os.Getenv("KRSS_PLUGIN_TOKEN"))
	if token == "" {
		return errors.New("sdk: KRSS_PLUGIN_TOKEN 未设置（应由 krss 宿主注入）")
	}

	// 进程启动期自限资源（rlimit；平台差异见 limits_unix.go / limits_windows.go）。
	// 远程访问插件（实现 RemoteAccessProvider，或宿主注入 KRSS_PLUGIN_REMOTE_ACCESS=1）是长驻隧道进程：
	// 跳过累计 CPU 与地址空间两项自限，保留 NOFILE / FSIZE（Linux 另保留 NPROC）。
	_, remoteAccess := p.(plugin.RemoteAccessProvider)
	applyProcessLimits(remoteAccess || strings.TrimSpace(os.Getenv("KRSS_PLUGIN_REMOTE_ACCESS")) == "1")

	srv := &server{plugin: p, token: token, store: newFileSettings(socketPath)}
	// 外部插件若实现了 SettingsReceiver，注入基于 settings.json 的设置存储，
	// 让插件在 classifier/processor/action 内也能读到自身设置（内置轨是宿主直接注入）。
	injectSettings(p, srv.store)
	mux := srv.routes()

	// 直接 listen 宿主给的 socket 文件路径；权限 0600（krss 单用户进程拥有）。
	_ = os.Remove(socketPath)
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return fmt.Errorf("sdk: listen %s: %w", socketPath, err)
	}
	if err := os.Chmod(socketPath, 0o600); err != nil {
		_ = listener.Close()
		return fmt.Errorf("sdk: chmod %s: %w", socketPath, err)
	}

	httpSrv := &http.Server{Handler: auth(token, mux)}
	errCh := make(chan error, 1)
	go func() { errCh <- httpSrv.Serve(listener) }()

	select {
	case <-ctx.Done():
		_ = httpSrv.Close()
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// auth 每个请求都校验 token（本地 socket 也不是裸奔）。
func auth(token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Krss-Plugin-Token") != token {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "bad token"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

type server struct {
	plugin plugin.Plugin
	token  string
	store  *fileSettings
	// caps 插件进程侧的能力宿主（K0 · F3）。routes() 里按需建，测试直接构造 server 也能用。
	caps *plugin.CapabilityHost
}

// routes 全部路由。单独拆出来是为了让 /ui/ 这类不经过 socket 的路径也能在 httptest 里整条测
// （Serve 负责 listen/chmod/signal，没法定点打某一个 handler）。
func (s *server) routes() *http.ServeMux {
	mux := http.NewServeMux()
	if s.caps == nil {
		host, err := plugin.NewCapabilityHost(context.Background(), s.plugin, s.pluginID())
		if err == nil {
			s.caps = host
		}
	}
	// 路由常量与宿主侧适配器（sdk/plugin/remote.go）共用同一份（K0 · F5「SDK 同源」）。
	mux.HandleFunc(plugin.RouteReady, s.ok)
	mux.HandleFunc(plugin.RouteMeta, s.meta)
	mux.HandleFunc(plugin.RouteSettings, s.settings)
	mux.HandleFunc(plugin.RouteActions, s.action)
	mux.HandleFunc(plugin.RouteEntryProcessors, s.entryProcessor)
	mux.HandleFunc(plugin.RouteFetchClassifiers, s.fetchClassifier)
	mux.HandleFunc(plugin.RouteDecorate, s.decorate)
	mux.HandleFunc(plugin.RouteFeedIcon, s.feedIcon)
	mux.HandleFunc(plugin.RouteFeedBadges, s.feedBadges)
	mux.HandleFunc(plugin.RouteReadabilityMatch, s.readabilityMatch)
	mux.HandleFunc(plugin.RouteReadabilityExtract, s.readabilityExtract)
	mux.HandleFunc(plugin.RouteOriginalSiteMatch, s.originalSiteMatch)
	mux.HandleFunc(plugin.RouteOriginalSiteRender, s.originalSiteRender)
	mux.HandleFunc(plugin.RouteUI, s.uiAsset)
	mux.HandleFunc(plugin.RouteCapabilities, s.capability)
	mux.HandleFunc(plugin.RouteTasks, s.task)
	mux.HandleFunc(plugin.RouteRemoteAccess, s.remoteAccess)
	mux.HandleFunc(plugin.RoutePublic, s.publicHTTP)
	mux.HandleFunc(plugin.RouteAPI, s.apiHTTP)
	mux.HandleFunc(plugin.RouteEvents, s.event)
	mux.HandleFunc(plugin.RouteLifecycle, s.lifecycle)
	return mux
}

// pluginID 这个进程代表的插件 id：宿主注入的 KRSS_PLUGIN_ID 优先（外部实例以 manifest 为准）。
func (s *server) pluginID() string {
	if override := strings.TrimSpace(os.Getenv("KRSS_PLUGIN_ID")); override != "" {
		return override
	}
	return s.plugin.Meta().ID
}

// capability 能力注册表的通用派发入口：POST /capabilities/<key>（K0 · F3）。
// 插件没登记这个 key ⇒ 404（宿主侧适配器翻成 plugin.ErrCapabilityUnknown）。
func (s *server) capability(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	key := strings.Trim(strings.TrimPrefix(r.URL.Path, plugin.RouteCapabilities), "/")
	if key == "" || strings.Contains(key, "/") {
		writeError(w, http.StatusNotFound, fmt.Errorf("%v: %s", plugin.ErrCapabilityUnknown, r.URL.Path))
		return
	}
	var req plugin.CapabilityRequest
	if r.ContentLength > 0 {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	}
	req.Key = key
	ctx := r.Context()
	if req.Chain != nil {
		ctx = plugin.InteropChainIntoContext(ctx, *req.Chain)
	}
	result, err := s.caps.Dispatch(ctx, req)
	if err != nil {
		if errors.Is(err, plugin.ErrCapabilityUnknown) {
			writeError(w, http.StatusNotFound, err)
			return
		}
		writeJSON(w, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, result)
}

func (s *server) ok(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }

// task 异步任务处理器入口（P4-3）：POST /tasks/<handler>。宿主 worker 后台调用；
// 任务本身的排队 / 超时 / 取消由宿主任务服务管，这里只负责把一次执行转给插件 handler。
func (s *server) task(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	handlerID := lastPathSegment(r.URL.Path)
	tp, ok := s.plugin.(plugin.TaskProvider)
	if !ok {
		writeError(w, http.StatusNotFound, plugin.ErrTaskHandlerNotFound)
		return
	}
	var target plugin.TaskHandler
	for _, h := range tp.TaskHandlers() {
		if h != nil && h.HandlerID() == handlerID {
			target = h
			break
		}
	}
	if target == nil {
		writeError(w, http.StatusNotFound, plugin.ErrTaskHandlerNotFound)
		return
	}
	var req plugin.TaskRequest
	if r.ContentLength > 0 {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	}
	req.Handler = handlerID
	result, err := target.Run(r.Context(), req)
	if err != nil {
		writeJSON(w, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, result)
}

// event 宿主事件投递入口：POST /events。宿主只推送 manifest 里订阅的事件；
// 插件没实现 EventHandler 回 404。事件处理出错由宿主隔离，这里只回传 error。
func (s *server) event(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	handler, ok := s.plugin.(plugin.EventHandler)
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("插件未实现事件处理器"))
		return
	}
	var ev plugin.Event
	if r.ContentLength > 0 {
		if err := json.NewDecoder(r.Body).Decode(&ev); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	}
	if ev.PluginID == "" {
		ev.PluginID = s.pluginID()
	}
	if err := handler.HandleEvent(r.Context(), ev); err != nil {
		writeJSON(w, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, map[string]string{})
}

// lifecycle 生命周期钩子入口：POST /lifecycle。插件没实现 LifecycleHandler 直接回空对象（宿主视为 no-op）。
func (s *server) lifecycle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	handler, ok := s.plugin.(plugin.LifecycleHandler)
	if !ok {
		writeJSON(w, map[string]string{})
		return
	}
	var ev plugin.LifecycleEvent
	if r.ContentLength > 0 {
		if err := json.NewDecoder(r.Body).Decode(&ev); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	}
	if ev.PluginID == "" {
		ev.PluginID = s.pluginID()
	}
	if err := handler.HandleLifecycle(r.Context(), ev); err != nil {
		writeJSON(w, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, map[string]string{})
}

type metaResponse struct {
	ID               string                   `json:"id"`
	Name             string                   `json:"name"`
	Description      string                   `json:"description"`
	Version          string                   `json:"version"`
	Builtin          bool                     `json:"builtin"`
	APIVersion       int                      `json:"apiVersion"`
	Actions          []actionMetaJSON         `json:"actions"`
	Sections         []plugin.SettingsSection `json:"sections"`
	EntryProcessors  []idOnly                 `json:"entryProcessors"`
	FetchClassifiers []idOnly                 `json:"fetchClassifiers"`
	Capabilities     []string                 `json:"capabilities"`
	// CapabilityKeys 插件主动登记的能力 key（K0 · F3）；宿主注册表按它逐条登记转发 handler。
	CapabilityKeys []string `json:"capabilityKeys,omitempty"`
	// Providers 插件声明的 Provider（P4-4）；宿主按 kind 选择生效。
	Providers []plugin.ProviderDescriptor `json:"providers,omitempty"`
	// TaskHandlers 异步任务处理器清单（P4-3；§2.6 起条目可带 schedule）；宿主 worker 按 ID 后台调用。
	TaskHandlers []plugin.TaskHandlerMeta `json:"taskHandlers,omitempty"`
	// PipelineStages 流水线阶段清单（P4-5）：阶段名列表。
	PipelineStages []stageOnly `json:"pipelineStages,omitempty"`
	// FavoriteSources 收藏来源清单（favorites.sync / favorites.write 扩展点）。
	FavoriteSources []plugin.FavoriteSourceDescriptor `json:"favoriteSources,omitempty"`
	// MCPTools MCP 出站工具清单（mcp.tool 扩展点）。
	MCPTools []plugin.MCPToolDescriptor `json:"mcpTools,omitempty"`
	// SearchProviders 搜索扩展来源清单（search.provider 扩展点）。
	SearchProviders []plugin.SearchProviderInfo `json:"searchProviders,omitempty"`
	// CommentProviders 评论来源清单（comments.provider 扩展点）。
	CommentProviders []plugin.CommentProviderInfo `json:"commentProviders,omitempty"`
	// I18n 插件自带字典（K0 · F1）；manifest 里有则以 manifest 为准（宿主信任边界在磁盘）。
	I18n map[string]map[string]string `json:"i18n,omitempty"`
	// RemoteAccess 插件实现了 RemoteAccessProvider（远程访问状态可查）。
	RemoteAccess bool `json:"remoteAccess,omitempty"`
	// APIRoutes 插件声明的需鉴权 API 路由前缀（manifest 的 apiRoutes；宿主侧仍以磁盘 manifest 为准）。
	APIRoutes []plugin.APIRoute `json:"apiRoutes,omitempty"`
}

type actionMetaJSON struct {
	ActionID string         `json:"actionId"`
	Label    string         `json:"label"`
	Fields   []plugin.Field `json:"fields"`
}

type idOnly struct {
	ID string `json:"id"`
}

type stageOnly struct {
	Name string `json:"name"`
}

func (s *server) meta(w http.ResponseWriter, _ *http.Request) {
	meta := s.plugin.Meta()
	// 外部实例的身份以 manifest（宿主）为准：宿主通过 KRSS_PLUGIN_ID 注入，覆盖包内 Meta.ID。
	// （同一个 demo 包编成内置轨时 id=demo、编成外部轨放进 demo-ext/ 时 id=demo-ext）
	if override := strings.TrimSpace(os.Getenv("KRSS_PLUGIN_ID")); override != "" {
		meta.ID = override
		meta.Builtin = false
	}
	out := metaResponse{
		ID:             meta.ID,
		Name:           meta.Name,
		Description:    meta.Description,
		Version:        meta.Version,
		Builtin:        meta.Builtin,
		APIVersion:     plugin.ProtocolVersion,
		Sections:       s.plugin.SettingsSections(),
		Capabilities:   s.capabilities(),
		CapabilityKeys: s.caps.Keys(),
		I18n:           meta.I18n,
		APIRoutes:      meta.APIRoutes,
	}
	if _, ok := s.plugin.(plugin.RemoteAccessProvider); ok {
		out.RemoteAccess = true
	}
	for _, action := range s.plugin.Actions() {
		out.Actions = append(out.Actions, actionMetaJSON{ActionID: action.ID(), Label: action.Label(), Fields: action.Fields()})
	}
	for _, p := range s.plugin.EntryProcessors() {
		out.EntryProcessors = append(out.EntryProcessors, idOnly{ID: p.ID()})
	}
	for _, c := range s.plugin.FetchClassifiers() {
		out.FetchClassifiers = append(out.FetchClassifiers, idOnly{ID: c.ID()})
	}
	if prov, ok := s.plugin.(plugin.ProviderProvider); ok {
		out.Providers = plugin.NormalizeProviderDescriptors(meta.ID, prov.Providers())
	}
	if tp, ok := s.plugin.(plugin.TaskProvider); ok {
		for _, h := range tp.TaskHandlers() {
			if h != nil && h.HandlerID() != "" {
				item := plugin.TaskHandlerMeta{ID: h.HandlerID()}
				if scheduled, ok := h.(plugin.ScheduledTaskHandler); ok {
					item.Schedule = scheduled.TaskSchedule()
				}
				out.TaskHandlers = append(out.TaskHandlers, item)
			}
		}
	}
	if pp, ok := s.plugin.(plugin.PipelineProvider); ok {
		for _, st := range pp.PipelineStages() {
			if st != nil && plugin.ValidPipelineStage(st.StageName()) {
				out.PipelineStages = append(out.PipelineStages, stageOnly{Name: st.StageName()})
			}
		}
	}
	if fs, ok := s.plugin.(plugin.FavoriteSourceProvider); ok {
		out.FavoriteSources = fs.FavoriteSources()
	}
	if mt, ok := s.plugin.(plugin.MCPToolProvider); ok {
		out.MCPTools = mt.MCPTools()
	}
	if sp, ok := s.plugin.(plugin.SearchProvider); ok {
		out.SearchProviders = sp.SearchProviders()
	}
	if cp, ok := s.plugin.(plugin.CommentProvider); ok {
		out.CommentProviders = cp.CommentProviders()
	}
	writeJSON(w, out)
}

func (s *server) settings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, map[string]interface{}{"values": s.store.All()})
	case http.MethodPut:
		var body struct {
			Values map[string]string `json:"values"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		if err := s.store.Replace(body.Values); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, map[string]interface{}{"values": s.store.All()})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *server) action(w http.ResponseWriter, r *http.Request) {
	// /actions/:actionId/execute 或 /actions/:actionId/test
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) != 3 || parts[0] != "actions" {
		writeError(w, http.StatusNotFound, errors.New("not found"))
		return
	}
	actionID, mode := parts[1], parts[2]

	var target plugin.Action
	for _, action := range s.plugin.Actions() {
		if action.ID() == actionID {
			target = action
			break
		}
	}
	if target == nil {
		writeError(w, http.StatusNotFound, fmt.Errorf("action %q not found", actionID))
		return
	}

	switch mode {
	case "execute":
		var req plugin.ActionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		if err := target.Execute(r.Context(), req); err != nil {
			writeJSON(w, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, map[string]string{})
	case "invoke":
		// 56-31：界面直调（右键菜单/工具栏/正文浮动条）。动作没实现 plugin.Invoker 就 400。
		invoker, ok := target.(plugin.Invoker)
		if !ok {
			writeError(w, http.StatusBadRequest, errors.New("action not invokable"))
			return
		}
		var req plugin.InvokeRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		result, err := invoker.Invoke(r.Context(), req)
		if err != nil {
			writeJSON(w, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, result)
	case "test":
		tester, ok := target.(plugin.ActionTester)
		if !ok {
			writeError(w, http.StatusBadRequest, errors.New("action not testable"))
			return
		}
		if err := tester.Test(r.Context()); err != nil {
			writeJSON(w, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, map[string]string{})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (s *server) entryProcessor(w http.ResponseWriter, r *http.Request) {
	id := lastPathSegment(r.URL.Path)
	var target plugin.EntryProcessor
	for _, p := range s.plugin.EntryProcessors() {
		if p.ID() == id {
			target = p
			break
		}
	}
	if target == nil {
		writeError(w, http.StatusNotFound, fmt.Errorf("entry processor %q not found", id))
		return
	}
	var body struct {
		Feed  model.Feed  `json:"feed"`
		Entry model.Entry `json:"entry"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out, err := target.Process(r.Context(), body.Entry)
	if err != nil {
		writeJSON(w, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, map[string]interface{}{"entry": out})
}

func (s *server) fetchClassifier(w http.ResponseWriter, r *http.Request) {
	id := lastPathSegment(r.URL.Path)
	var target plugin.FetchClassifier
	for _, c := range s.plugin.FetchClassifiers() {
		if c.ID() == id {
			target = c
			break
		}
	}
	if target == nil {
		writeError(w, http.StatusNotFound, fmt.Errorf("fetch classifier %q not found", id))
		return
	}
	var body struct {
		Feed       model.Feed `json:"feed"`
		StatusCode int        `json:"statusCode"`
		BodyHead   string     `json:"bodyHead"` // base64
		Error      string     `json:"error"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	raw, _ := base64.StdEncoding.DecodeString(body.BodyHead)
	var fetchErr error
	if body.Error != "" {
		fetchErr = errors.New(body.Error)
	}
	message := target.Classify(r.Context(), body.Feed, body.StatusCode, raw, fetchErr)
	writeJSON(w, map[string]string{"message": message})
}

func lastPathSegment(p string) string {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	return parts[len(parts)-1]
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

// fileSettings 插件设置存插件目录下的 settings.json（外部插件不碰 krss 的 DB）。
type fileSettings struct {
	mu   sync.Mutex
	path string
}

func newFileSettings(socketPath string) *fileSettings {
	// socket 与 settings.json 同放插件目录（宿主把 socket 建在 plugins/<id>/ 下）
	return &fileSettings{path: filepath.Join(filepath.Dir(socketPath), "settings.json")}
}

func (f *fileSettings) All() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	raw, err := os.ReadFile(f.path)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	return out
}

func (f *fileSettings) Replace(values map[string]string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.replaceLocked(values)
}

func (f *fileSettings) replaceLocked(values map[string]string) error {
	if values == nil {
		values = map[string]string{}
	}
	raw, err := json.MarshalIndent(values, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(f.path, raw, 0o600)
}

// Update 在**同一把锁**里做「读 → 改 → 写」。
//
// 只读后写的话，两个并发 Set 会互相覆盖（后写的把先写的键丢了）：插件 UI 保存表单
// 与插件代码自己写一个键可能同时发生。整段持锁比给每个键加锁简单，代价可以忽略
// （settings.json 只有几个键）。
func (f *fileSettings) Update(mutate func(map[string]string)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	all := map[string]string{}
	if raw, err := os.ReadFile(f.path); err == nil {
		_ = json.Unmarshal(raw, &all)
	}
	if all == nil {
		all = map[string]string{}
	}
	mutate(all)
	return f.replaceLocked(all)
}

// writeFileAtomic 先写同目录临时文件再 rename。
//
// 直接 os.WriteFile 会在写入中途留下半截 JSON（进程被 kill、磁盘满、并发读），
// 下次 All() 解析失败就变成「设置全丢」。rename 在同一文件系统内是原子的，
// 读的人要么看到旧的完整文件，要么看到新的完整文件。
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".settings-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }() // rename 成功后这里删不到东西，失败时清掉残留
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// decorate 正文装饰（56-31）：把「哪一段、什么样式」交回宿主画。
// 插件没实现 RenderDecorator 时回空数组而不是报错 —— 宿主对每个启用插件都会问一遍，
// 报错会变成每条目每次阅读都刷一条 warning。
func (s *server) decorate(w http.ResponseWriter, r *http.Request) {
	decorator, ok := s.plugin.(plugin.RenderDecorator)
	if !ok {
		writeJSON(w, map[string]any{"decorations": []plugin.Decoration{}})
		return
	}
	var req plugin.DecorateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	items, err := decorator.Decorate(r.Context(), req)
	if err != nil {
		writeJSON(w, map[string]string{"error": err.Error()})
		return
	}
	if items == nil {
		items = []plugin.Decoration{}
	}
	writeJSON(w, map[string]any{"decorations": items})
}

// capabilities 列出本插件实现的可选扩展点，供宿主侧适配器决定是否走对应 RPC。
func (s *server) capabilities() []string {
	caps := []string{}
	if _, ok := s.plugin.(plugin.UIAssets); ok {
		caps = append(caps, "ui")
	}
	if _, ok := s.plugin.(plugin.RenderDecorator); ok {
		caps = append(caps, "decorator")
	}
	if _, ok := s.plugin.(plugin.FeedIconProvider); ok {
		caps = append(caps, "feed-icon")
	}
	if _, ok := s.plugin.(plugin.FeedBadgeProvider); ok {
		caps = append(caps, "feed-badges")
	}
	if _, ok := s.plugin.(plugin.ReadabilityExtractor); ok {
		caps = append(caps, "readability")
	}
	if _, ok := s.plugin.(plugin.OriginalSiteRenderer); ok {
		caps = append(caps, "original-site")
	}
	if _, ok := s.plugin.(plugin.RemoteAccessProvider); ok {
		caps = append(caps, "remote-access")
	}
	if _, ok := s.plugin.(plugin.PublicHTTPProvider); ok {
		caps = append(caps, plugin.CapabilityPublicHTTP)
	}
	if _, ok := s.plugin.(plugin.APIHTTPProvider); ok {
		caps = append(caps, plugin.CapabilityAPIHTTP)
	}
	if _, ok := s.plugin.(plugin.CommentProvider); ok {
		caps = append(caps, "comments-provider")
	}
	if _, ok := s.plugin.(plugin.FavoriteSourceProvider); ok {
		caps = append(caps, "favorite-source")
	}
	return caps
}

// remoteAccess GET /remote-access：插件实现 RemoteAccessProvider 时返回状态快照；
// 没实现（或其它方法）分别回 404 / 405。宿主单次调用有 1–2s 超时，实现方只读内存快照。
func (s *server) remoteAccess(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	provider, ok := s.plugin.(plugin.RemoteAccessProvider)
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("远程访问未实现（插件没有实现 RemoteAccessProvider）"))
		return
	}
	writeJSON(w, provider.RemoteAccess(r.Context()))
}

// publicHTTP POST /public：匿名公开只读请求（宿主按 manifest.publicRoutes 匹配并完成限流/安全头后转发）。
// 插件实现 PublicHTTPProvider 才会注册可用；未实现 / 非 POST 分别回 404 / 405。
func (s *server) publicHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	provider, ok := s.plugin.(plugin.PublicHTTPProvider)
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("公开路由未实现（插件没有实现 PublicHTTPProvider）"))
		return
	}
	var req plugin.PublicHTTPRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	resp, err := provider.ServePublic(r.Context(), req)
	if err != nil {
		writeJSON(w, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, resp)
}

// apiHTTP POST /api：需鉴权的对外 API 请求（宿主按 manifest.apiRoutes 匹配并完成限流/安全头后转发）。
// 插件实现 APIHTTPProvider 才会注册可用；未实现 / 非 POST 分别回 404 / 405。
func (s *server) apiHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	provider, ok := s.plugin.(plugin.APIHTTPProvider)
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("API 路由未实现（插件没有实现 APIHTTPProvider）"))
		return
	}
	var req plugin.APIHTTPRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	resp, err := provider.ServeAPI(r.Context(), req)
	if err != nil {
		writeJSON(w, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, resp)
}

// parseURLOrNil 解析 URL 字符串；空串 / 解析失败返回 nil（插件侧 Match* 需容忍 nil）。
func parseURLOrNil(raw string) *url.URL {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil
	}
	return u
}

// feedIcon POST /feed-icon {feed} -> {icon}
func (s *server) feedIcon(w http.ResponseWriter, r *http.Request) {
	provider, ok := s.plugin.(plugin.FeedIconProvider)
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("unsupported: feed-icon"))
		return
	}
	var body struct {
		Feed model.Feed `json:"feed"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if rich, ok := s.plugin.(plugin.FeedIconWithBadgeProvider); ok {
		res, err := rich.FeedIconWithBadge(r.Context(), body.Feed)
		if err != nil {
			writeJSON(w, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, map[string]string{"icon": res.Icon, "badgeIcon": res.BadgeIcon})
		return
	}
	icon, err := provider.FeedIcon(r.Context(), body.Feed)
	if err != nil {
		writeJSON(w, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, map[string]string{"icon": icon})
}

// feedBadges POST /feed-badges {feed} -> {badges:[{id,label?,description?,revision?}]}
func (s *server) feedBadges(w http.ResponseWriter, r *http.Request) {
	provider, ok := s.plugin.(plugin.FeedBadgeProvider)
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("unsupported: feed-badges"))
		return
	}
	var body struct {
		Feed model.FeedBadgeContext `json:"feed"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	hits, err := provider.FeedBadges(r.Context(), body.Feed)
	if err != nil {
		writeJSON(w, map[string]string{"error": err.Error()})
		return
	}
	if hits == nil {
		hits = []plugin.FeedBadgeHit{}
	}
	writeJSON(w, map[string]any{"badges": hits})
}

// readabilityMatch POST /readability/match {url} -> {match}
func (s *server) readabilityMatch(w http.ResponseWriter, r *http.Request) {
	extractor, ok := s.plugin.(plugin.ReadabilityExtractor)
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("unsupported: readability"))
		return
	}
	var body struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, map[string]bool{"match": extractor.MatchReadability(r.Context(), parseURLOrNil(body.URL))})
}

// readabilityExtract POST /readability/extract {url, body(base64)} -> {html}
func (s *server) readabilityExtract(w http.ResponseWriter, r *http.Request) {
	extractor, ok := s.plugin.(plugin.ReadabilityExtractor)
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("unsupported: readability"))
		return
	}
	var body struct {
		URL  string `json:"url"`
		Body string `json:"body"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	raw, err := base64.StdEncoding.DecodeString(body.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	html, err := extractor.ExtractReadable(r.Context(), parseURLOrNil(body.URL), raw)
	if err != nil {
		writeJSON(w, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, map[string]string{"html": html})
}

// originalSiteMatch POST /original-site/match {url} -> {match}
func (s *server) originalSiteMatch(w http.ResponseWriter, r *http.Request) {
	renderer, ok := s.plugin.(plugin.OriginalSiteRenderer)
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("unsupported: original-site"))
		return
	}
	var body struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, map[string]bool{"match": renderer.MatchOriginalSite(r.Context(), parseURLOrNil(body.URL))})
}

// originalSiteRender POST /original-site/render {url, body(base64)} -> {html}
func (s *server) originalSiteRender(w http.ResponseWriter, r *http.Request) {
	renderer, ok := s.plugin.(plugin.OriginalSiteRenderer)
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("unsupported: original-site"))
		return
	}
	var body struct {
		URL  string `json:"url"`
		Body string `json:"body"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	raw, err := base64.StdEncoding.DecodeString(body.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	html, err := renderer.RenderOriginalSite(r.Context(), parseURLOrNil(body.URL), raw)
	if err != nil {
		writeJSON(w, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, map[string]string{"html": html})
}

// injectSettings 若插件实现了 plugin.SettingsReceiver，注入基于 settings.json 的设置存储。
// 独立成函数便于单测（Serve 本身要建 socket，不好整条测）。
func injectSettings(p plugin.Plugin, fs *fileSettings) {
	if recv, ok := p.(plugin.SettingsReceiver); ok {
		recv.ConfigureSettings(newPrefixStore(fs))
	}
}

// prefixStore 把 plugin.Settings 的完整键（plugin.<id>.<key>）映射到 settings.json 的裸键。
// 宿主的 /settings 对外部插件用裸键，而插件代码（与内置轨共享）用 plugin.Settings 拼完整键，
// 这层把前缀剥掉，两种轨读到同一份设置。
type prefixStore struct{ fs *fileSettings }

func newPrefixStore(fs *fileSettings) prefixStore { return prefixStore{fs: fs} }

// bareKey 去掉 plugin.<id>. 前缀，得到 settings.json 里的裸键；不带前缀的原样返回。
func bareKey(key string) string {
	const p = "plugin."
	if !strings.HasPrefix(key, p) {
		return key
	}
	rest := key[len(p):]
	if i := strings.Index(rest, "."); i >= 0 {
		return rest[i+1:]
	}
	return key
}

func (s prefixStore) Get(_ context.Context, key string) (*model.Setting, error) {
	v, ok := s.fs.All()[bareKey(key)]
	if !ok {
		return nil, nil
	}
	return &model.Setting{Key: key, Value: v}, nil
}

func (s prefixStore) Set(_ context.Context, key, value string) error {
	return s.fs.Update(func(all map[string]string) { all[bareKey(key)] = value })
}

func (s prefixStore) Delete(_ context.Context, key string) error {
	return s.fs.Update(func(all map[string]string) { delete(all, bareKey(key)) })
}
