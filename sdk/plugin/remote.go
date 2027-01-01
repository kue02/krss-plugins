// 外部插件客户端 + 适配器（55-7b）。
//
// 外部插件是**独立进程**，krss 宿主建 Unix socket（0600），插件 dial 它说 HTTP + JSON；
// 这里的适配器把远端能力包成与内置**同形**的 plugin.Action / EntryProcessor / FetchClassifier，
// 于是规则引擎、阅读期钩子、设置页面对 registry 说话时**分不清对面是内置还是外部**。
//
// 协议表（服务端实现见 sdk/serve.go 与 sdk/plugin 包内的适配器）：
//
//	GET  /ready                         就绪探针
//	GET  /meta                          Meta + 各扩展点清单
//	GET  /settings · PUT /settings      插件设置
//	POST /actions/:actionId/execute     动作执行（ActionRequest → {} / {"error"}）
//	POST /actions/:actionId/test        动作自测（{} → {} / {"error"}）
//	POST /entry-processors/:id          阅读期处理（{feed, entry} → {entry}）
//	POST /fetch-classifiers/:id         失败归类（{feed, statusCode, bodyHead, error} → {message}）
//	GET  /ui/<rest>                     插件自带界面资源（56-24；宿主把 /api/plugins/:id/ui/* 转过来）
//
// 安全面：只听 Unix socket（不监听 TCP、不出局域网），每个请求带 X-Krss-Plugin-Token（每次 spawn 新生成）。
package plugin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/kue02/krss/sdk/model"
)

// ErrActionNotTestable 插件没给这个动作实现 ActionTester（远端 /test 返回 400 时用它；
// service 层把它翻成 ErrPluginActionNotTestable，与内置轨同一句文案）。
var ErrActionNotTestable = errors.New("plugin: 动作不支持测试")

// remoteRequestTimeout 单次 RPC 的超时（本地 socket，正常都在毫秒级；超时说明插件卡死了）。
const remoteRequestTimeout = 15 * time.Second

// remoteActionInvokeTimeout 界面直调动作（POST /actions/:actionId/invoke）的预算：5 分钟。
//
// 为什么只有这一条 RPC 单独放宽：invoke 是唯一可能带大载荷回来的调用 —— 主题商店导入要经
// 宿主代抓下载最多 40MiB 的 VSIX（宿主代抓上限 pluginNetMaxBytes 与插件侧 themeMaxVSIXBytes
// 都是 40MiB），代抓回给插件时 base64 还要膨胀 4/3（≈53MiB）；插件解包总量上限 64MiB，
// 再把主题 JSON 写回宿主（响应上限 maxPluginResponseBytes = 96MiB）。
// 40MiB 按 512KiB/s 的慢链路要 ≈80s，加上一次 Gallery 查询、解包与回传，最坏约 2 分钟；
// 取 5 分钟留 2.5× 余量。仍然是**有界**超时，不是「永不超时」。
//
// 其它 RPC（就绪探针 / /meta / 设置读写 / execute / test / entry processor /
// fetch classifier / decorate / capability / UI 资源）一律保持 remoteRequestTimeout = 15s：
// 插件卡死仍然要能快速判出来。
const remoteActionInvokeTimeout = 5 * time.Minute

// maxPluginResponseBytes 插件一次 RPC 响应的上限：96MiB。
//
// 对应主题商店三道闸 16MiB / 64 条 / 64MiB（单条主题 16MiB、一次最多 64 条、总量 64MiB，
// 见 backend/cmd/plugins/vscode-theme-store/main.go），JSON 转义与外层包装再留一半余量。
// 原内置服务（theme_marketplace_service.go）用 c.JSON 直接回浏览器，没有这个上限；
// 旧的 8MiB 上限相对原服务是容量回归：超过就被 io.LimitReader 静默截断，
// JSON 解析失败后被当成「插件没有响应」，插件声明的闸门在 8MiB 以上全部失效。
const maxPluginResponseBytes = 96 << 20

// maxUIAssetBytes 插件自带界面资源的上限（HTML/JS/CSS/图片），保持 8MiB 不变。
const maxUIAssetBytes = 8 << 20

// errResponseTooLarge 响应超过上限（readLimited 读满 max+1 字节时给出）。
var errResponseTooLarge = errors.New("plugin: 响应超过上限")

// readLimited 读 r 的全部内容，最多 max 字节。
//
// 与 io.ReadAll(io.LimitReader(r, max)) 的区别：**超限时返回错误**，
// 而不是把截断的半截数据当成功结果交给上层（上层会拿它去解析 JSON，失败后误判成插件没响应）。
func readLimited(r io.Reader, max int64) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > max {
		return nil, fmt.Errorf("%w: 超过 %d 字节", errResponseTooLarge, max)
	}
	return raw, nil
}

// RemoteClient 外部插件的 Unix socket 客户端（一个插件进程一个）。
type RemoteClient struct {
	socketPath string
	token      string
	// http 快预算（remoteRequestTimeout）：除动作直调外的一切 RPC。
	http *http.Client
	// httpInvoke 长预算（remoteActionInvokeTimeout）：只给动作直调用。
	// 与 http **共用同一个 Transport**（连接复用与关闭都不变），只有 Timeout 不同。
	httpInvoke *http.Client
}

// NewRemoteClient 造一个指向 plugin.sock 的客户端（token 由宿主 spawn 时生成并注入插件）。
func NewRemoteClient(socketPath, token string) *RemoteClient {
	return newRemoteClient(socketPath, token, remoteRequestTimeout, remoteActionInvokeTimeout)
}

// newRemoteClient 与 NewRemoteClient 同形，只是把两档预算显式传进来：单测用极短的值验
// 「invoke 走长预算、其它 RPC 仍走短预算」，不必真等 15s。生产只走上面那两个常量。
func newRemoteClient(socketPath, token string, fast, invoke time.Duration) *RemoteClient {
	dialer := &net.Dialer{Timeout: 2 * time.Second}
	transport := &http.Transport{
		// URL 的 host 只是占位，真正连的是插件目录下的 socket 文件。
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socketPath)
		},
		MaxIdleConns:    4,
		IdleConnTimeout: 30 * time.Second,
	}
	return &RemoteClient{
		socketPath: socketPath,
		token:      token,
		http:       &http.Client{Transport: transport, Timeout: fast},
		httpInvoke: &http.Client{Transport: transport, Timeout: invoke},
	}
}

// SocketPath 插件 socket 路径（日志与排障用）。
func (c *RemoteClient) SocketPath() string { return c.socketPath }

// Close 关掉空闲连接（插件停用 / 进程退出后调，别把 fd 留着）。
// 两个 client 共用同一个 Transport，关一次就够。
func (c *RemoteClient) Close() {
	if c == nil || c.http == nil {
		return
	}
	if tr, ok := c.http.Transport.(*http.Transport); ok {
		tr.CloseIdleConnections()
	}
}

// do 发一次 RPC：body 编码成 JSON，2xx 时把响应解进 out；非 2xx 提取 {"error"} 变成 error。
// 走快预算的 client；动作直调（invokeAction）显式用长预算的那个。
func (c *RemoteClient) do(ctx context.Context, method, path string, body, out interface{}) error {
	return c.doWith(ctx, c.http, method, path, body, out)
}

// doWith 与 do 同形，只是显式指定用哪个 http.Client（ctx 仍放第一个参数）。
func (c *RemoteClient) doWith(ctx context.Context, client *http.Client, method, path string, body, out interface{}) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("plugin: 编码请求 %s: %w", path, err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://plugin"+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("X-Krss-Plugin-Token", c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		// 连不上 / 超时：插件没工作，是我们这边联系不上它（502）
		return fmt.Errorf("%w: 调用 %s: %v", ErrTransport, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := readLimited(resp.Body, maxPluginResponseBytes)
	if err != nil {
		return fmt.Errorf("%w: 读 %s 响应: %w", ErrTransport, path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var failure struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &failure)
		message := strings.TrimSpace(failure.Error)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		if message == "" {
			message = resp.Status
		}
		if resp.StatusCode == http.StatusBadRequest && strings.Contains(message, "not testable") {
			return ErrActionNotTestable
		}
		// 插件**答话了**，只是内容是错误 ⇒ 交给上层翻 4xx，别当网关故障
		return &rpcError{status: resp.StatusCode, message: fmt.Sprintf("%s: %s", ErrPluginError, message)}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%w: 解析 %s 响应: %v", ErrTransport, path, err)
	}
	return nil
}

// rpcError 插件答话但内容是错误（非 2xx）。携带状态码，宿主侧据此区分 404（没这个能力 / 动作）与 5xx。
// Unwrap 到 ErrPluginError，errors.Is 的既有判断不受影响。
type rpcError struct {
	status  int
	message string
}

func (e *rpcError) Error() string   { return e.message }
func (e *rpcError) StatusCode() int { return e.status }
func (e *rpcError) Unwrap() error   { return ErrPluginError }

// statusCoder 携带 HTTP 状态码的错误。
type statusCoder interface{ StatusCode() int }

// isNotFound 判断一次 RPC 失败是不是「插件那边没有这个路由」（404）。
func isNotFound(err error) bool {
	var sc statusCoder
	return errors.As(err, &sc) && sc.StatusCode() == http.StatusNotFound
}

// Ready 就绪探针（宿主 spawn 后轮询它；10s 起不来算崩溃）。
func (c *RemoteClient) Ready(ctx context.Context) error {
	return c.do(ctx, http.MethodGet, "/ready", nil, nil)
}

// ServePublic 调插件进程的 POST /public（匿名公开只读请求），超时由调用方 ctx 控制。
func (c *RemoteClient) ServePublic(ctx context.Context, req PublicHTTPRequest) (PublicHTTPResponse, error) {
	var out struct {
		PublicHTTPResponse
		Error string `json:"error,omitempty"`
	}
	if err := c.do(ctx, http.MethodPost, RoutePublic, req, &out); err != nil {
		return PublicHTTPResponse{}, err
	}
	if out.Error != "" {
		return PublicHTTPResponse{}, errors.New(out.Error)
	}
	return out.PublicHTTPResponse, nil
}

// ServeAPI 调插件进程的 POST /api（需鉴权的对外 API 请求），超时由调用方 ctx 控制。
func (c *RemoteClient) ServeAPI(ctx context.Context, req APIHTTPRequest) (APIHTTPResponse, error) {
	var out struct {
		APIHTTPResponse
		Error string `json:"error,omitempty"`
	}
	if err := c.do(ctx, http.MethodPost, RouteAPI, req, &out); err != nil {
		return APIHTTPResponse{}, err
	}
	if out.Error != "" {
		return APIHTTPResponse{}, errors.New(out.Error)
	}
	return out.APIHTTPResponse, nil
}

// metaResponse 与 sdk 的 /meta 响应对齐（字段名以 sdk/serve.go 为准）。
type metaResponse struct {
	ID               string             `json:"id"`
	Name             string             `json:"name"`
	Description      string             `json:"description"`
	Version          string             `json:"version"`
	Builtin          bool               `json:"builtin"`
	APIVersion       int                `json:"apiVersion"`
	Actions          []remoteActionMeta `json:"actions"`
	Sections         []SettingsSection  `json:"sections"`
	Settings         *SettingsSchema    `json:"settings,omitempty"`
	EntryProcessors  []idOnly           `json:"entryProcessors"`
	FetchClassifiers []idOnly           `json:"fetchClassifiers"`
	Capabilities     []string           `json:"capabilities"`
	// CapabilityKeys 插件主动登记的能力 key（K0 · F3；/meta.capabilities 是扩展点清单，两者不是一回事）。
	CapabilityKeys []string `json:"capabilityKeys,omitempty"`
	// Provides 插件 manifest 声明的对外能力 key（宿主信任边界以磁盘 manifest 为准；/meta 自报仅作兜底）。
	Provides []string `json:"provides,omitempty"`
	// Providers 插件声明的 Provider（P4-4）。
	Providers []ProviderDescriptor `json:"providers,omitempty"`
	// TaskHandlers 异步任务处理器清单（P4-3；§2.6 起条目可带 schedule）。
	TaskHandlers []TaskHandlerMeta `json:"taskHandlers,omitempty"`
	// PipelineStages 流水线阶段清单（P4-5）。
	PipelineStages []remoteStage `json:"pipelineStages,omitempty"`
	// FavoriteSources 收藏来源清单（favorites 扩展点）。
	FavoriteSources []FavoriteSourceDescriptor `json:"favoriteSources,omitempty"`
	// MCPTools MCP 出站工具清单（mcp.tool 扩展点）。
	MCPTools []MCPToolDescriptor `json:"mcpTools,omitempty"`
	// SearchProviders 搜索扩展来源清单（search.provider 扩展点）。
	SearchProviders []SearchProviderInfo `json:"searchProviders,omitempty"`
	// CommentProviders 评论来源清单（comments.provider 扩展点）。
	CommentProviders []CommentProviderInfo `json:"commentProviders,omitempty"`
	// APIRoutes 插件声明的需鉴权 API 路由前缀（manifest 的 apiRoutes）。
	APIRoutes []APIRoute `json:"apiRoutes,omitempty"`
	// I18n 插件自报的字典（K0 · F1）；宿主 manifest 里有则以 manifest 为准。
	I18n map[string]map[string]string `json:"i18n,omitempty"`
	// RemoteAccess 插件实现了 RemoteAccessProvider（/meta.capabilities 含 "remote-access"）。
	RemoteAccess bool `json:"remoteAccess,omitempty"`
}

type remoteStage struct {
	Name string `json:"name"`
}

type remoteActionMeta struct {
	ActionID string  `json:"actionId"`
	Label    string  `json:"label"`
	Fields   []Field `json:"fields"`
}

type idOnly struct {
	ID string `json:"id"`
}

// Plugin 拉 /meta 并包成 plugin.Plugin（宿主拿到它就 registry.Register）。
func (c *RemoteClient) Plugin(ctx context.Context) (Plugin, error) {
	var meta metaResponse
	if err := c.do(ctx, http.MethodGet, "/meta", nil, &meta); err != nil {
		return nil, err
	}
	if strings.TrimSpace(meta.ID) == "" {
		return nil, errors.New("plugin: 外部插件 /meta 没有 id")
	}
	caps := make(map[string]bool, len(meta.Capabilities))
	for _, name := range meta.Capabilities {
		caps[name] = true
	}
	return &remotePlugin{
		client:         c,
		meta:           meta,
		apiVersion:     meta.APIVersion,
		caps:           caps,
		capabilityKeys: append([]string(nil), meta.CapabilityKeys...),
	}, nil
}

// UIAsset 取一块插件自带的界面资源（56-24）。
// 与 do 的区别：响应是**原始字节**（HTML/JS/CSS/图片），不是 JSON，所以自己发一次 GET。
// 404 单独给 ErrUIAssetNotFound（宿主回 404，让浏览器/前端看到「资源没了」而不是「插件坏了」）。
// 超时由调用方控制（service 层 5s）；这里仍受 client 的 15s 总超时兜底。
func (c *RemoteClient) UIAsset(ctx context.Context, subpath string) (UIAssetFile, error) {
	path := UIAssetPath(subpath)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://plugin"+path, nil)
	if err != nil {
		return UIAssetFile{}, err
	}
	req.Header.Set("X-Krss-Plugin-Token", c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		return UIAssetFile{}, fmt.Errorf("plugin: 取界面资源 %s 失败: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return UIAssetFile{}, ErrUIAssetNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return UIAssetFile{}, fmt.Errorf("plugin: %s 返回 %d", path, resp.StatusCode)
	}
	body, err := readLimited(resp.Body, maxUIAssetBytes)
	if err != nil {
		// 超限也走这里：明确报「响应超过上限」，不返回被截断的资源
		return UIAssetFile{}, fmt.Errorf("plugin: 读 %s 响应失败: %w", path, err)
	}
	return UIAssetFile{Body: body, ContentType: resp.Header.Get("Content-Type")}, nil
}

// GetSettings 读插件设置（裸键，不带 plugin.<id>. 前缀；掩码在 service 层统一做）。
func (c *RemoteClient) GetSettings(ctx context.Context) (map[string]string, error) {
	var out struct {
		Values map[string]string `json:"values"`
	}
	if err := c.do(ctx, http.MethodGet, RouteSettings, nil, &out); err != nil {
		return nil, err
	}
	if out.Values == nil {
		out.Values = map[string]string{}
	}
	return out.Values, nil
}

// PutSettings 整体替换插件设置，返回替换后的值。
func (c *RemoteClient) PutSettings(ctx context.Context, values map[string]string) (map[string]string, error) {
	if values == nil {
		values = map[string]string{}
	}
	var out struct {
		Values map[string]string `json:"values"`
	}
	body := map[string]map[string]string{"values": values}
	if err := c.do(ctx, http.MethodPut, RouteSettings, body, &out); err != nil {
		return nil, err
	}
	if out.Values == nil {
		out.Values = map[string]string{}
	}
	return out.Values, nil
}

// TestAction 让插件动作自己发一条测试（Bark「发送测试推送」的同形能力）。
func (c *RemoteClient) TestAction(ctx context.Context, actionID string) error {
	var out struct {
		Error string `json:"error"`
	}
	path := ActionPath(actionID, ActionModeTest)
	if err := c.do(ctx, http.MethodPost, path, map[string]string{}, &out); err != nil {
		return err
	}
	if out.Error != "" {
		return errors.New(out.Error)
	}
	return nil
}

// executeAction 把一次命中 POST 给插件；插件回 {"error":…} 视作失败（与内置 action 返 error 同义）。
func (c *RemoteClient) executeAction(ctx context.Context, actionID string, req ActionRequest) error {
	var out struct {
		Error string `json:"error"`
	}
	path := ActionPath(actionID, ActionModeExecute)
	if err := c.do(ctx, http.MethodPost, path, req, &out); err != nil {
		return err
	}
	if out.Error != "" {
		return errors.New(out.Error)
	}
	return nil
}

// processEntry 把条目交给插件处理，返回处理后的条目。
func (c *RemoteClient) processEntry(ctx context.Context, id string, feed model.Feed, entry model.Entry) (model.Entry, error) {
	var out struct {
		Entry model.Entry `json:"entry"`
		Error string      `json:"error"`
	}
	body := map[string]interface{}{"feed": feed, "entry": entry}
	if err := c.do(ctx, http.MethodPost, EntryProcessorPath(id), body, &out); err != nil {
		return entry, err
	}
	if out.Error != "" {
		return entry, errors.New(out.Error)
	}
	return out.Entry, nil
}

// classify 让插件归类一次抓取失败；空串 = 不认（调用方按原样透传）。
func (c *RemoteClient) classify(ctx context.Context, id string, feed model.Feed, statusCode int, bodyHead []byte, fetchErr error) string {
	var out struct {
		Message string `json:"message"`
	}
	body := map[string]interface{}{
		"feed":       feed,
		"statusCode": statusCode,
		"bodyHead":   base64.StdEncoding.EncodeToString(bodyHead),
	}
	if fetchErr != nil {
		body["error"] = fetchErr.Error()
	}
	if err := c.do(ctx, http.MethodPost, FetchClassifierPath(id), body, &out); err != nil {
		return ""
	}
	return out.Message
}

// remotePlugin 把外部插件包成 plugin.Plugin（registry 与引擎零感知）。
type remotePlugin struct {
	client *RemoteClient
	meta   metaResponse
	// apiVersion /meta 里自报的协议版本（宿主注册时校验，见 plugin.ProtocolVersion）。
	apiVersion int
	// 以下三项来自**宿主的 manifest**（plugin.json），不是插件自报的 /meta：
	// 界面贡献、视图、权限都属于「宿主信任边界」，以磁盘上的文件为准。
	manifestContributions   []Contribution
	manifestViews           []View
	manifestPermissions     []string
	manifestNetwork         *NetworkConfig
	manifestCredentialSites []string
	// manifestCredentialSiteFrom 自托管实例 URL 的设置项 key（manifest 的 credentialSiteFrom）。
	manifestCredentialSiteFrom string
	// 设置分区同样属于「宿主信任边界」：以 plugin.json 为准，插件进程 /meta 自报仅作过渡兜底。
	manifestSections []SettingsSection
	// manifestSettings 是 plugin.json 声明的 settings.schema；宿主信任边界以磁盘为准。
	manifestSettings *SettingsSchema
	// manifestSync 是 plugin.json 声明的 sync 能力段（订阅变更/额外字段/文件夹约束/新增路由）。
	manifestSync *SyncCapabilities
	// caps 是插件自报（/meta.capabilities）的可选扩展点集合，决定适配器是否发对应 RPC。
	caps map[string]bool
	// capabilityKeys 是插件主动登记的能力 key（/meta.capabilityKeys，K0 · F3）。
	capabilityKeys []string
	// manifestAreas / manifestI18n 来自宿主的 manifest（plugin.json）：统一形状的界面贡献
	// 与插件自带字典都属于「宿主信任边界」，以磁盘上的文件为准（K0 · F1）。
	manifestAreas []AreaContribution
	manifestI18n  map[string]map[string]string
	// manifestTitle 是 manifest 里可选的卡片标题文本引用（审查 P2-10），同样以磁盘为准。
	manifestTitle json.RawMessage
	// manifestIcon 是 manifest 里声明的插件图标名（宿主信任边界，以磁盘为准）。
	manifestIcon string
	// manifestEvents 是 manifest 里声明订阅的宿主事件（宿主信任边界，以磁盘为准）。
	manifestEvents []string
	// manifestPublicRoutes 是 manifest 里声明的匿名公开路由前缀（宿主信任边界，以磁盘为准）。
	manifestPublicRoutes []PublicRoute
	// manifestAPIRoutes 是 manifest 里声明的需鉴权 API 路由前缀（宿主信任边界，以磁盘为准）。
	manifestAPIRoutes []APIRoute
	// manifestBadges 是 manifest 里声明的通用订阅图标角标（SDK 0.1.9，以磁盘为准）。
	manifestBadges []FeedBadgeSpec
	// manifestDependencies 是 manifest 里声明的插件依赖（宿主信任边界，以磁盘为准）。
	manifestDependencies []PluginDependency
	// manifestProvides 是 manifest 里声明的对外能力 key（宿主信任边界，以磁盘为准）。
	manifestProvides []string
}

// APIVersion 外部适配器自报的协议版本（供宿主注册时校验；不属于 plugin.Plugin 主契约）。
func (p *remotePlugin) APIVersion() int { return p.apiVersion }

// WithManifest 把 manifest 里声明的界面贡献 / 视图 / 权限 / 出网策略 / 站点凭证挂到适配器上。
// 没有这一步，外部插件写了 plugin.json 也不会出现在右键菜单、视图切换器里，
// 权限裁剪也会把它的 entries:full 当成没申请（56-31），站点凭证也对不上。
func (p *remotePlugin) WithSyncManifest(sync *SyncCapabilities) *remotePlugin {
	p.manifestSync = sync
	return p
}

func (p *remotePlugin) WithManifest(contributions []Contribution, views []View, permissions []string, network *NetworkConfig, credentialSites []string, sections []SettingsSection, settings *SettingsSchema) *remotePlugin {
	p.manifestContributions = contributions
	p.manifestViews = views
	p.manifestPermissions = permissions
	p.manifestNetwork = network
	p.manifestCredentialSites = credentialSites
	p.manifestSections = sections
	p.manifestSettings = settings
	return p
}

// WithCredentialSiteFrom 挂上自托管实例 URL 对应的设置项 key（宿主信任边界在 manifest）。
func (p *remotePlugin) WithCredentialSiteFrom(settingKey string) *remotePlugin {
	p.manifestCredentialSiteFrom = settingKey
	return p
}

// WithAreaManifest 把 manifest 里声明的统一形状贡献与插件字典挂到适配器上（K0 · F1）。
func (p *remotePlugin) WithAreaManifest(areas []AreaContribution, i18n map[string]map[string]string) *remotePlugin {
	p.manifestAreas = areas
	p.manifestI18n = i18n
	return p
}

// AreaContributions 实现 AreaContributionsProvider。
func (p *remotePlugin) AreaContributions() []AreaContribution { return p.manifestAreas }

// WithTitle 把 manifest 里可选的卡片标题文本引用挂到适配器上（审查 P2-10）。
func (p *remotePlugin) WithTitle(title json.RawMessage) *remotePlugin {
	p.manifestTitle = title
	return p
}

// WithIcon 把 manifest 里声明的图标名挂到适配器上。
func (p *remotePlugin) WithIcon(icon string) *remotePlugin {
	p.manifestIcon = icon
	return p
}

// WithEvents 把 manifest 里声明订阅的宿主事件挂到适配器上。
func (p *remotePlugin) WithEvents(events []string) *remotePlugin {
	p.manifestEvents = append([]string(nil), events...)
	return p
}

// WithPublicRoutes 把 manifest 里声明的匿名公开路由前缀挂到适配器上（宿主信任边界，以磁盘为准）。
func (p *remotePlugin) WithPublicRoutes(routes []PublicRoute) *remotePlugin {
	p.manifestPublicRoutes = append([]PublicRoute(nil), routes...)
	return p
}

// WithDependencies 把 manifest 里声明的插件依赖挂到适配器上（宿主信任边界，以磁盘为准）。
func (p *remotePlugin) WithDependencies(deps []PluginDependency) *remotePlugin {
	p.manifestDependencies = append([]PluginDependency(nil), deps...)
	return p
}

// WithBadges 把 manifest 里声明的通用订阅图标角标挂到适配器上。
func (p *remotePlugin) WithBadges(badges []FeedBadgeSpec) *remotePlugin {
	p.manifestBadges = append([]FeedBadgeSpec(nil), badges...)
	return p
}

// WithProvides 把 manifest 里声明的对外能力 key 挂到适配器上（宿主信任边界，以磁盘为准）。
func (p *remotePlugin) WithProvides(provides []string) *remotePlugin {
	p.manifestProvides = append([]string(nil), provides...)
	return p
}

// ServePublic 实现 PublicHTTPProvider：把宿主转发来的匿名公开请求送给插件进程的 /public。
func (p *remotePlugin) ServePublic(ctx context.Context, req PublicHTTPRequest) (PublicHTTPResponse, error) {
	return p.client.ServePublic(ctx, req)
}

// WithAPIRoutes 把 manifest 里声明的需鉴权 API 路由前缀挂到适配器上（宿主信任边界，以磁盘为准）。
func (p *remotePlugin) WithAPIRoutes(routes []APIRoute) *remotePlugin {
	p.manifestAPIRoutes = append([]APIRoute(nil), routes...)
	return p
}

// ServeAPI 实现 APIHTTPProvider：把宿主转发来的 API 请求送给插件进程的 /api。
func (p *remotePlugin) ServeAPI(ctx context.Context, req APIHTTPRequest) (APIHTTPResponse, error) {
	return p.client.ServeAPI(ctx, req)
}

// ReportsCapability 实现 CapabilityReporter：转达插件 /meta.capabilities 的自报结果。
func (p *remotePlugin) ReportsCapability(name string) bool { return p.hasCapability(name) }

// ReportedCapabilities 实现 ReportedCapabilityLister：返回 /meta.capabilities 自报的全部能力名（副本）。
func (p *remotePlugin) ReportedCapabilities() []string {
	return append([]string(nil), p.meta.Capabilities...)
}

// CapabilityKeys 实现 CapabilityDispatcher：插件进程登记了哪些能力 key。
func (p *remotePlugin) CapabilityKeys() []string { return p.capabilityKeys }

// DispatchCapability 实现 CapabilityDispatcher：按 key 转给插件进程的 /capabilities/<key>。
func (p *remotePlugin) DispatchCapability(ctx context.Context, req CapabilityRequest) (CapabilityResult, error) {
	// 同步源（sync.source）的 pull/push 可能一次跑很久（插件内部还要经宿主代抓上游、
	// 翻页、限速），与动作直调同一档 5 分钟长预算；其它能力保持 15s 快预算。
	if req.Key == CapabilityKeySyncSource {
		return p.client.capabilityWith(ctx, p.client.longBudgetClient(), req.Key, req)
	}
	return p.client.capability(ctx, req.Key, req)
}

func (p *remotePlugin) Contributions() []Contribution { return p.manifestContributions }

func (p *remotePlugin) Views() []View { return p.manifestViews }

func (p *remotePlugin) Meta() Meta {
	settings := p.manifestSettings
	if settings == nil {
		settings = p.meta.Settings
	}
	i18n := p.manifestI18n
	if i18n == nil {
		i18n = p.meta.I18n
	}
	provides := p.manifestProvides
	if provides == nil {
		provides = p.meta.Provides
	}
	return Meta{
		ID:                 p.meta.ID,
		Name:               p.meta.Name,
		Description:        p.meta.Description,
		Version:            p.meta.Version,
		Icon:               p.manifestIcon,
		Builtin:            false,
		Transport:          TransportHTTP,
		Permissions:        p.manifestPermissions,
		Network:            p.manifestNetwork,
		CredentialSites:    p.manifestCredentialSites,
		CredentialSiteFrom: p.manifestCredentialSiteFrom,
		Settings:           settings,
		Sync:               p.manifestSync,
		I18n:               i18n,
		Title:              p.manifestTitle,
		PublicRoutes:       p.manifestPublicRoutes,
		APIRoutes:          p.manifestAPIRoutes,
		Events:             p.manifestEvents,
		Dependencies:       p.manifestDependencies,
		Badges:             p.manifestBadges,
		Provides:           provides,
	}
}

func (p *remotePlugin) Actions() []Action {
	out := make([]Action, 0, len(p.meta.Actions))
	for _, meta := range p.meta.Actions {
		out = append(out, &remoteAction{meta: meta, client: p.client})
	}
	return out
}

// SettingsSections 设置分区以 plugin.json 的 sections 为准（宿主信任边界在磁盘）；
// 仅有旧插件在 /meta 自报 sections、plugin.json 尚未补声明，此时才回退到 meta.Sections，
// 待官方插件 manifest 补上 sections 后即可删除该兜底。
func (p *remotePlugin) SettingsSections() []SettingsSection {
	if len(p.manifestSections) > 0 {
		return p.manifestSections
	}
	return p.meta.Sections
}

func (p *remotePlugin) EntryProcessors() []EntryProcessor {
	out := make([]EntryProcessor, 0, len(p.meta.EntryProcessors))
	for _, item := range p.meta.EntryProcessors {
		out = append(out, &remoteEntryProcessor{id: item.ID, client: p.client})
	}
	return out
}

func (p *remotePlugin) FetchClassifiers() []FetchClassifier {
	out := make([]FetchClassifier, 0, len(p.meta.FetchClassifiers))
	for _, item := range p.meta.FetchClassifiers {
		out = append(out, &remoteFetchClassifier{id: item.ID, client: p.client})
	}
	return out
}

// remoteAction 把外部插件的动作包成 plugin.Action（含可选 Test）。
type remoteAction struct {
	meta   remoteActionMeta
	client *RemoteClient
}

func (a *remoteAction) ID() string      { return a.meta.ActionID }
func (a *remoteAction) Label() string   { return a.meta.Label }
func (a *remoteAction) Fields() []Field { return a.meta.Fields }

func (a *remoteAction) Execute(ctx context.Context, req ActionRequest) error {
	return a.client.executeAction(ctx, a.meta.ActionID, req)
}

// Test 实现 ActionTester：插件那边没实现 ActionTester 时返回 ErrActionNotTestable。
func (a *remoteAction) Test(ctx context.Context) error {
	return a.client.TestAction(ctx, a.meta.ActionID)
}

// remoteEntryProcessor 把外部插件的阅读期处理器包成 plugin.EntryProcessor。
// 协议里没有「匹配条件」（v1 由插件自己在 Process 里判断），所以 Matches 恒为 true。
type remoteEntryProcessor struct {
	id     string
	client *RemoteClient
}

func (p *remoteEntryProcessor) ID() string { return p.id }
func (p *remoteEntryProcessor) Matches(_ model.Feed, _ model.Entry) bool {
	return true
}

func (p *remoteEntryProcessor) Process(ctx context.Context, entry model.Entry) (model.Entry, error) {
	// 必须用宿主传入的 ctx：读路径给每个插件单独设了超时，用 context.Background()
	// 会让超时形同虚设，插件卡死时照样拖住正文读取。
	return p.client.processEntry(ctx, p.id, model.Feed{}, entry)
}

// remoteFetchClassifier 把外部插件的失败归类器包成 plugin.FetchClassifier。
type remoteFetchClassifier struct {
	id     string
	client *RemoteClient
}

func (c *remoteFetchClassifier) ID() string { return c.id }

func (c *remoteFetchClassifier) Classify(ctx context.Context, feed model.Feed, statusCode int, bodyHead []byte, fetchErr error) string {
	return c.client.classify(ctx, c.id, feed, statusCode, bodyHead, fetchErr)
}

// ID 返回插件 id（ReadabilityExtractor / OriginalSiteRenderer 接口要求）。
func (p *remotePlugin) ID() string { return p.meta.ID }

// hasCapability 判断插件是否自报实现了某扩展点。
func (p *remotePlugin) hasCapability(name string) bool {
	if p.caps == nil {
		return false
	}
	return p.caps[name]
}

// urlString 把 *url.URL 安全转成字符串（nil → 空串）。
func urlString(u *url.URL) string {
	if u == nil {
		return ""
	}
	return u.String()
}

// FeedIcon 实现 FeedIconProvider：把「这条订阅该用什么图标」的判定转给插件进程。
func (p *remotePlugin) FeedIcon(ctx context.Context, feed model.Feed) (string, error) {
	res, err := p.FeedIconWithBadge(ctx, feed)
	if err != nil {
		return "", err
	}
	return res.Icon, nil
}

// FeedIconWithBadge 实现 FeedIconWithBadgeProvider：一次 RPC 同时取回主图标与可选小徽标。
// 旧版插件不认识 badgeIcon 字段也不影响：响应里缺省即为空串。
func (p *remotePlugin) FeedIconWithBadge(ctx context.Context, feed model.Feed) (FeedIconResult, error) {
	if !p.hasCapability("feed-icon") {
		return FeedIconResult{}, nil
	}
	var out struct {
		Icon      string `json:"icon"`
		BadgeIcon string `json:"badgeIcon"`
		Error     string `json:"error"`
	}
	if err := p.client.do(ctx, http.MethodPost, RouteFeedIcon, map[string]any{"feed": feed}, &out); err != nil {
		return FeedIconResult{}, err
	}
	if out.Error != "" {
		return FeedIconResult{}, errors.New(out.Error)
	}
	return FeedIconResult{Icon: out.Icon, BadgeIcon: out.BadgeIcon}, nil
}

// FeedBadges 实现 FeedBadgeProvider：把「这条订阅命中哪些 manifest.badges 徽标及其动态内容」转给插件进程。
// 旧版插件没有 feed-badges 能力时直接返回空列表，不发 RPC。
func (p *remotePlugin) FeedBadges(ctx context.Context, feed model.FeedBadgeContext) ([]FeedBadgeHit, error) {
	if !p.hasCapability("feed-badges") {
		return nil, nil
	}
	var out struct {
		Badges []FeedBadgeHit `json:"badges"`
		// 兼容旧 SDK 返回的 badgeIds：只有新版返回 badges 为空时才回落，防止混装老插件进程时丢徽标。
		BadgeIDs []string `json:"badgeIds"`
		Error    string   `json:"error"`
	}
	if err := p.client.do(ctx, http.MethodPost, RouteFeedBadges, map[string]any{"feed": feed}, &out); err != nil {
		return nil, err
	}
	if out.Error != "" {
		return nil, errors.New(out.Error)
	}
	if len(out.Badges) == 0 && len(out.BadgeIDs) > 0 {
		hits := make([]FeedBadgeHit, 0, len(out.BadgeIDs))
		for _, id := range out.BadgeIDs {
			hits = append(hits, FeedBadgeHit{ID: id})
		}
		return hits, nil
	}
	return out.Badges, nil
}

// MatchReadability 实现 ReadabilityExtractor：命中判定走插件进程（未声明能力直接 false，不发 RPC）。
func (p *remotePlugin) MatchReadability(ctx context.Context, u *url.URL) bool {
	if !p.hasCapability("readability") {
		return false
	}
	var out struct {
		Match bool `json:"match"`
	}
	if err := p.client.do(ctx, http.MethodPost, RouteReadabilityMatch, map[string]string{"url": urlString(u)}, &out); err != nil {
		return false
	}
	return out.Match
}

// ExtractReadable 实现 ReadabilityExtractor：把网页 body 交给插件抽正文。
func (p *remotePlugin) ExtractReadable(ctx context.Context, u *url.URL, body []byte) (string, error) {
	if !p.hasCapability("readability") {
		return "", nil
	}
	var out struct {
		HTML  string `json:"html"`
		Error string `json:"error"`
	}
	req := map[string]string{"url": urlString(u), "body": base64.StdEncoding.EncodeToString(body)}
	if err := p.client.do(ctx, http.MethodPost, RouteReadabilityExtract, req, &out); err != nil {
		return "", err
	}
	if out.Error != "" {
		return "", errors.New(out.Error)
	}
	return out.HTML, nil
}

// MatchOriginalSite 实现 OriginalSiteRenderer：命中判定走插件进程。
func (p *remotePlugin) MatchOriginalSite(ctx context.Context, u *url.URL) bool {
	if !p.hasCapability("original-site") {
		return false
	}
	var out struct {
		Match bool `json:"match"`
	}
	if err := p.client.do(ctx, http.MethodPost, RouteOriginalSiteMatch, map[string]string{"url": urlString(u)}, &out); err != nil {
		return false
	}
	return out.Match
}

// RenderOriginalSite 实现 OriginalSiteRenderer：整页 HTML 交给插件转成可内嵌文档。
func (p *remotePlugin) RenderOriginalSite(ctx context.Context, u *url.URL, body []byte) (string, error) {
	if !p.hasCapability("original-site") {
		return "", nil
	}
	var out struct {
		HTML  string `json:"html"`
		Error string `json:"error"`
	}
	req := map[string]string{"url": urlString(u), "body": base64.StdEncoding.EncodeToString(body)}
	if err := p.client.do(ctx, http.MethodPost, RouteOriginalSiteRender, req, &out); err != nil {
		return "", err
	}
	if out.Error != "" {
		return "", errors.New(out.Error)
	}
	return out.HTML, nil
}

// AttachCredentialSiteFrom 将 manifest 的自托管站点来源设置项 key 挂到远端适配器。
// 单独提供 helper 而不扩 AttachManifest 签名，避免既有调用点与测试被迫改动。
func AttachCredentialSiteFrom(p Plugin, settingKey string) Plugin {
	if rp, ok := p.(*remotePlugin); ok {
		rp.WithCredentialSiteFrom(settingKey)
	}
	return p
}

// AttachManifest 给外部插件适配器挂上 manifest 声明（界面贡献 / 视图 / 权限 / 出网策略 / 站点凭证）。
// 宿主拿到的 Plugin 是接口，WithManifest 在包内，所以用这个函数做类型断言；
// 非外部插件（内置、壳、占位）原样返回，不影响。
func AttachManifest(p Plugin, contributions []Contribution, views []View, permissions []string, network *NetworkConfig, credentialSites []string, sections []SettingsSection, settings *SettingsSchema) Plugin {
	if remote, ok := p.(*remotePlugin); ok {
		return remote.WithManifest(contributions, views, permissions, network, credentialSites, sections, settings)
	}
	return p
}

// AttachAreaManifest 给外部插件适配器挂上 manifest 里的统一形状贡献与插件字典（K0 · F1）。
// 非外部插件原样返回，不影响。
// AttachSyncManifest 把 manifest 的 sync 段挂到外部插件适配器上（宿主信任边界以磁盘为准）。
// 非外部插件原样返回。
func AttachSyncManifest(p Plugin, sync *SyncCapabilities) Plugin {
	if remote, ok := p.(*remotePlugin); ok {
		return remote.WithSyncManifest(sync)
	}
	return p
}

func AttachAreaManifest(p Plugin, areas []AreaContribution, i18n map[string]map[string]string) Plugin {
	if remote, ok := p.(*remotePlugin); ok {
		return remote.WithAreaManifest(areas, i18n)
	}
	return p
}

// AttachTitle 给外部插件适配器挂上 manifest 里可选的卡片标题文本引用（审查 P2-10）。
// 非外部插件原样返回，不影响。
func AttachTitle(p Plugin, title json.RawMessage) Plugin {
	if remote, ok := p.(*remotePlugin); ok {
		return remote.WithTitle(title)
	}
	return p
}

// AttachIcon 给外部插件适配器挂上 manifest 里声明的图标名。
// 非外部插件原样返回，不影响。
func AttachIcon(p Plugin, icon string) Plugin {
	if remote, ok := p.(*remotePlugin); ok {
		return remote.WithIcon(icon)
	}
	return p
}

// AttachEvents 给外部插件适配器挂上 manifest 里声明订阅的宿主事件。
// 非外部插件原样返回，不影响。
func AttachEvents(p Plugin, events []string) Plugin {
	if remote, ok := p.(*remotePlugin); ok {
		return remote.WithEvents(events)
	}
	return p
}

// AttachPublicRoutes 给外部插件适配器挂上 manifest 里声明的匿名公开路由前缀（宿主信任边界，以磁盘为准）。
// 非外部插件原样返回，不影响。
func AttachPublicRoutes(p Plugin, routes []PublicRoute) Plugin {
	if remote, ok := p.(*remotePlugin); ok {
		return remote.WithPublicRoutes(routes)
	}
	return p
}

// AttachAPIRoutes 给外部插件适配器挂上 manifest 里声明的需鉴权 API 路由前缀（宿主信任边界，以磁盘为准）。
// 非外部插件原样返回，不影响。
func AttachAPIRoutes(p Plugin, routes []APIRoute) Plugin {
	if remote, ok := p.(*remotePlugin); ok {
		return remote.WithAPIRoutes(routes)
	}
	return p
}

// AttachBadges 给外部插件适配器挂上 manifest 里声明的通用订阅图标角标（宿主信任边界以磁盘为准）。
// 非外部插件原样返回，不影响。
func AttachBadges(p Plugin, badges []FeedBadgeSpec) Plugin {
	if remote, ok := p.(*remotePlugin); ok {
		return remote.WithBadges(badges)
	}
	return p
}

// AttachDependencies 给外部插件适配器挂上 manifest 里声明的插件依赖（宿主信任边界，以磁盘为准）。
// 非外部插件原样返回，不影响。
func AttachDependencies(p Plugin, deps []PluginDependency) Plugin {
	if remote, ok := p.(*remotePlugin); ok {
		return remote.WithDependencies(deps)
	}
	return p
}

// AttachProvides 给外部插件适配器挂上 manifest 里声明的对外能力 key（宿主信任边界以磁盘为准）。
// 非外部插件原样返回，不影响。
func AttachProvides(p Plugin, provides []string) Plugin {
	if remote, ok := p.(*remotePlugin); ok {
		return remote.WithProvides(provides)
	}
	return p
}

// invokeAction 把界面直调转给插件进程（56-31）。
// 与 executeAction 的区别：要回 InvokeResult（toast 文案 / 刷新键 / 导出文件），而不只是「成功/失败」。
func (c *RemoteClient) invokeAction(ctx context.Context, actionID string, req InvokeRequest) (InvokeResult, error) {
	var out struct {
		InvokeResult
		Error string `json:"error"`
	}
	path := ActionPath(actionID, ActionModeInvoke)
	// 动作直调是唯一可能带大载荷回来的 RPC：走长预算的 client（见 remoteActionInvokeTimeout）。
	client := c.httpInvoke
	if client == nil {
		client = c.http
	}
	if err := c.doWith(ctx, client, http.MethodPost, path, req, &out); err != nil {
		return InvokeResult{}, err
	}
	if out.Error != "" {
		return InvokeResult{}, errors.New(out.Error)
	}
	return out.InvokeResult, nil
}

// Invoke 让外部插件的动作支持界面直调（与内置同形）。
// 不做类型断言兜底：插件没实现 Invoker 时由插件侧回 400「action not invokable」。
func (a *remoteAction) Invoke(ctx context.Context, req InvokeRequest) (InvokeResult, error) {
	return a.client.invokeAction(ctx, a.meta.ActionID, req)
}

// Decorate 让外部插件的正文装饰能力与内置同形（56-31）。
// 插件没实现 RenderDecorator 时 SDK 回空数组 ⇒ 这里得到空切片，宿主不会画任何东西。
func (p *remotePlugin) Decorate(ctx context.Context, req DecorateRequest) ([]Decoration, error) {
	return p.client.decorate(ctx, req)
}

func (c *RemoteClient) decorate(ctx context.Context, req DecorateRequest) ([]Decoration, error) {
	var out struct {
		Decorations []Decoration `json:"decorations"`
		Error       string       `json:"error"`
	}
	if err := c.do(ctx, http.MethodPost, RouteDecorate, req, &out); err != nil {
		return nil, err
	}
	if out.Error != "" {
		return nil, errors.New(out.Error)
	}
	return out.Decorations, nil
}

// longBudgetClient 长预算 client（5 分钟），供动作直调与 sync.source 能力派发复用。
func (c *RemoteClient) longBudgetClient() *http.Client {
	if c.httpInvoke != nil {
		return c.httpInvoke
	}
	return c.http
}

// capability 按 key 调一次插件进程登记的能力（K0 · F3）。
// 插件进程没登记这个 key ⇒ 404 ⇒ ErrCapabilityUnknown（与内置轨的语义一致）。
func (c *RemoteClient) capability(ctx context.Context, key string, req CapabilityRequest) (CapabilityResult, error) {
	return c.capabilityWith(ctx, c.http, key, req)
}

// capabilityWith 与 capability 同形，只是显式指定用哪个 http.Client（快/长预算）。
func (c *RemoteClient) capabilityWith(ctx context.Context, client *http.Client, key string, req CapabilityRequest) (CapabilityResult, error) {
	var out struct {
		CapabilityResult
		Error string `json:"error"`
	}
	if err := c.doWith(ctx, client, http.MethodPost, CapabilityPath(key), req, &out); err != nil {
		if isNotFound(err) {
			return CapabilityResult{}, fmt.Errorf("%w: %s", ErrCapabilityUnknown, key)
		}
		return CapabilityResult{}, err
	}
	if out.Error != "" {
		return CapabilityResult{}, errors.New(out.Error)
	}
	return out.CapabilityResult, nil
}
