// Package nowledgemem 把本机 Nowledge Mem 的工作记忆与最近记忆映射成 Krss 的外部记忆 Provider。
//
// 契约：
//   - ProviderProvider 声明 kind="memory"、id="nowledgemem" 的 Provider；
//   - CapabilityProvider 注册 "memory.context"：收到 MemoryRequest 后读取 Mem HTTP API，
//     返回只读 MemoryResponse；
//   - 设置：base_url（默认 http://127.0.0.1:14242）、api_key（云端/鉴权实例可选）、
//     space_id（默认 default）；
//   - settings.schema 动作 memory.test：检查 Mem 服务与工作记忆是否可读。
//
// 只读：插件不调用任何写入类 Mem API，也不把外部记忆写回 Krss 画像。
package nowledgemem

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/kue02/krss/sdk/plugin"
)

// Plugin Nowledge Mem 外部记忆插件实例。
type Plugin struct{}

// New 造插件实例。
func New() plugin.Plugin { return Plugin{} }

const (
	pluginID          = "nowledge-mem"
	providerID        = "nowledgemem"
	defaultBaseURL    = "http://127.0.0.1:14242"
	defaultSpaceID    = "default"
	requestTimeout    = 1500 * time.Millisecond
	cacheTTLSeconds   = 300
	maxWorkingBullets = 8
	maxContentRunes   = 800
)

var (
	store      plugin.SettingsStore
	httpClient = &http.Client{Timeout: requestTimeout}
)

// Configure 装配出网 client 与设置存储（main.go 启动时注入；测试可传 httptest client + fake store）。
func Configure(client *http.Client, settings plugin.SettingsStore) {
	if client != nil {
		httpClient = client
	}
	store = settings
}

func (Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:          pluginID,
		Name:        "Nowledge Mem",
		Description: "把本机 Nowledge Mem 的当前工作记忆与最近记忆作为 Krss 外部记忆通道（只读）",
		Version:     "0.0.1",
		Builtin:     false,
		Permissions: []string{plugin.PermissionMemoryContext, plugin.PermissionLocalNetwork},
	}
}

func (Plugin) Actions() []plugin.Action                   { return []plugin.Action{testAction{}} }
func (Plugin) SettingsSections() []plugin.SettingsSection { return nil }
func (Plugin) EntryProcessors() []plugin.EntryProcessor   { return nil }
func (Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// Providers 声明一个 memory 类型的 Provider（宿主推荐高级设置里显示为外部记忆通道）。
func (Plugin) Providers() []plugin.ProviderDescriptor {
	return []plugin.ProviderDescriptor{{
		Kind:  plugin.ProviderKindMemory,
		ID:    providerID,
		Label: "Nowledge Mem",
		Caps:  []string{plugin.PermissionMemoryContext},
	}}
}

// RegisterCapabilities 注册 memory.context 能力。
func (Plugin) RegisterCapabilities(_ context.Context, r *plugin.CapabilityRegistrar) error {
	return r.Register(plugin.PermissionMemoryContext, handleMemoryContext)
}

func handleMemoryContext(ctx context.Context, req plugin.CapabilityRequest) (plugin.CapabilityResult, error) {
	var in plugin.MemoryRequest
	if len(req.Payload) > 0 {
		if err := json.Unmarshal(req.Payload, &in); err != nil {
			return plugin.CapabilityResult{}, fmt.Errorf("解析外部记忆请求失败：%w", err)
		}
	}
	out, err := Recall(ctx, in)
	if err != nil {
		return plugin.CapabilityResult{}, err
	}
	payload, err := json.Marshal(out)
	if err != nil {
		return plugin.CapabilityResult{}, fmt.Errorf("编码外部记忆结果失败：%w", err)
	}
	return plugin.CapabilityResult{Payload: payload}, nil
}

// ---- 配置 ----

type config struct {
	baseURL string
	apiKey  string
	spaceID string
}

func loadConfig(ctx context.Context) config {
	s := plugin.Settings{PluginID: pluginID, Store: store}
	cfg := config{
		baseURL: strings.TrimRight(strings.TrimSpace(s.Get(ctx, "base_url")), "/"),
		apiKey:  strings.TrimSpace(s.Get(ctx, "api_key")),
		spaceID: strings.TrimSpace(s.Get(ctx, "space_id")),
	}
	if cfg.baseURL == "" {
		cfg.baseURL = defaultBaseURL
	}
	if cfg.spaceID == "" {
		cfg.spaceID = defaultSpaceID
	}
	return cfg
}

// ---- Nowledge Mem HTTP API 形状 ----

type workingMemoryResponse struct {
	Exists    bool   `json:"exists"`
	Content   string `json:"content"`
	Date      string `json:"date"`
	SpaceID   string `json:"space_id"`
	UpdatedAt string `json:"updated_at"`
	Parsed    struct {
		Briefing string `json:"briefing"`
	} `json:"parsed"`
}

type memoryRecord struct {
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	Content    string  `json:"content"`
	Source     string  `json:"source"`
	Time       string  `json:"time"`
	CreatedAt  string  `json:"created_at"`
	UpdatedAt  string  `json:"updated_at"`
	Importance float64 `json:"importance"`
	Confidence float64 `json:"confidence"`
	UnitType   string  `json:"unit_type"`
	SpaceID    string  `json:"space_id"`
}

type memoryListResponse struct {
	Memories []memoryRecord `json:"memories"`
}

type memorySearchResult struct {
	Memory          memoryRecord `json:"memory"`
	SimilarityScore float64      `json:"similarity_score"`
}

type healthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version"`
}

// ---- 召回 ----

// Recall 读取 Nowledge Mem：有 Query 走记忆搜索；无 Query 先取工作记忆（Focus / Briefing 按条拆分），
// 剩余名额补最近记忆。返回均按宿主 MemoryItem 形状，不写回任何状态。
func Recall(ctx context.Context, req plugin.MemoryRequest) (plugin.MemoryResponse, error) {
	if strings.TrimSpace(req.ProviderID) != "" && strings.TrimSpace(req.ProviderID) != providerID {
		return plugin.MemoryResponse{}, fmt.Errorf("不支持的 Nowledge Mem Provider：%s", req.ProviderID)
	}
	cfg := loadConfig(ctx)
	limit := req.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}

	if q := strings.TrimSpace(req.Query); q != "" {
		items, err := searchMemories(ctx, cfg, q, limit)
		if err != nil {
			return plugin.MemoryResponse{Error: err.Error()}, nil
		}
		return plugin.MemoryResponse{Items: items, CacheTTLSeconds: cacheTTLSeconds}, nil
	}

	items := make([]plugin.MemoryItem, 0, limit)
	working, wmErr := fetchWorkingMemory(ctx, cfg)
	if wmErr == nil && working.Exists {
		items = append(items, workingMemoryItems(working, limit)...)
		if len(items) > limit {
			items = items[:limit]
		}
	}
	remaining := limit - len(items)
	if remaining > 0 {
		recent, listErr := listRecentMemories(ctx, cfg, remaining)
		if listErr == nil {
			items = append(items, recent...)
		} else if wmErr != nil {
			// 工作记忆与最近记忆都不可用：把更贴近根因的错误交给宿主（宿主会静默降级）。
			return plugin.MemoryResponse{Error: listErr.Error()}, nil
		}
	}
	if len(items) > limit {
		items = items[:limit]
	}
	return plugin.MemoryResponse{Items: items, CacheTTLSeconds: cacheTTLSeconds}, nil
}

func fetchWorkingMemory(ctx context.Context, cfg config) (workingMemoryResponse, error) {
	var out workingMemoryResponse
	if err := getJSON(ctx, cfg, "/agent/working-memory", &out); err != nil {
		return workingMemoryResponse{}, err
	}
	return out, nil
}

func listRecentMemories(ctx context.Context, cfg config, limit int) ([]plugin.MemoryItem, error) {
	q := url.Values{}
	q.Set("limit", fmt.Sprintf("%d", limit))
	if cfg.spaceID != "" {
		q.Set("space_id", cfg.spaceID)
	}
	var out memoryListResponse
	if err := getJSON(ctx, cfg, "/memories?"+q.Encode(), &out); err != nil {
		return nil, err
	}
	items := make([]plugin.MemoryItem, 0, len(out.Memories))
	for _, rec := range out.Memories {
		if item, ok := memoryRecordItem(rec, 0); ok {
			items = append(items, item)
		}
	}
	return items, nil
}

func searchMemories(ctx context.Context, cfg config, query string, limit int) ([]plugin.MemoryItem, error) {
	reqBody := map[string]any{
		"query": query,
		"limit": limit,
		"mode":  "fast",
	}
	if cfg.spaceID != "" {
		reqBody["space_id"] = cfg.spaceID
	}
	var results []memorySearchResult
	if err := postJSON(ctx, cfg, "/memories/search", reqBody, &results); err != nil {
		return nil, err
	}
	items := make([]plugin.MemoryItem, 0, len(results))
	for _, res := range results {
		if item, ok := memoryRecordItem(res.Memory, res.SimilarityScore); ok {
			items = append(items, item)
		}
	}
	return items, nil
}

// workingMemoryItems 把 Working Memory Markdown 按小节里的 "- " 列表项拆成独立记忆条目：
// Focus Areas 在前、Briefing 在后（单条整块会让词项匹配被整篇内容稀释，无法指出命中标签）。
func workingMemoryItems(wm workingMemoryResponse, limit int) []plugin.MemoryItem {
	sections := splitWorkingMemory(wm.Content)
	focus := sections["focus areas"]
	briefing := sections["briefing"]
	if len(focus) == 0 && len(briefing) == 0 {
		// 解析不到标准小节时退回整块内容，不丢工作记忆。
		text := strings.TrimSpace(wm.Content)
		if text == "" {
			return nil
		}
		return []plugin.MemoryItem{{
			ID:        "working:raw",
			Title:     "Working Memory",
			Summary:   truncateRunes(text, 240),
			Text:      truncateRunes(text, maxContentRunes),
			Source:    "Nowledge Mem · Working Memory",
			UpdatedAt: firstNonEmpty(wm.UpdatedAt, wm.Date),
		}}
	}
	out := make([]plugin.MemoryItem, 0, len(focus)+len(briefing))
	appendLine := func(section string, idx int, line string) {
		id := fmt.Sprintf("working:%s:%d", section, idx)
		out = append(out, plugin.MemoryItem{
			ID:        id,
			Title:     truncateRunes(line, 60),
			Summary:   truncateRunes(line, 240),
			Text:      truncateRunes(line, maxContentRunes),
			URL:       extractMemoryURL(line),
			Source:    "Nowledge Mem · " + section,
			UpdatedAt: firstNonEmpty(wm.UpdatedAt, wm.Date),
		})
	}
	for i, line := range focus {
		appendLine("Focus", i, line)
	}
	for i, line := range briefing {
		appendLine("Briefing", i, line)
	}
	// 工作记忆条数有限，最多取 maxWorkingBullets 条，剩余名额留给最近记忆。
	if len(out) > maxWorkingBullets {
		out = out[:maxWorkingBullets]
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// splitWorkingMemory 解析 "## Focus Areas" / "## Briefing" 这类二级或三级标题下的 "- " 条目。
func splitWorkingMemory(content string) map[string][]string {
	out := map[string][]string{}
	current := ""
	for _, raw := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "#") {
			title := strings.TrimSpace(strings.TrimLeft(line, "#"))
			current = strings.ToLower(title)
			continue
		}
		if current == "" || !isBulletLine(line) {
			continue
		}
		text := strings.TrimSpace(strings.TrimLeft(line, "-*•"))
		if text != "" {
			out[current] = append(out[current], text)
		}
	}
	return out
}

func isBulletLine(line string) bool {
	return strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") || strings.HasPrefix(line, "• ")
}

func memoryRecordItem(rec memoryRecord, score float64) (plugin.MemoryItem, bool) {
	content := strings.TrimSpace(rec.Content)
	title := strings.TrimSpace(rec.Title)
	if content == "" && title == "" {
		return plugin.MemoryItem{}, false
	}
	if title == "" {
		title = truncateRunes(firstLine(content), 60)
	}
	confidence := rec.Confidence
	if confidence <= 0 {
		confidence = rec.Importance
	}
	if score > 0 && score <= 1 {
		confidence = score
	}
	source := "Nowledge Mem"
	if s := strings.TrimSpace(rec.Source); s != "" {
		source += " · " + s
	}
	return plugin.MemoryItem{
		ID:         firstNonEmpty(rec.ID, "memory:"+title),
		Title:      title,
		Summary:    truncateRunes(content, 240),
		Text:       truncateRunes(content, maxContentRunes),
		Source:     source,
		Confidence: confidence,
		UpdatedAt:  firstNonEmpty(rec.UpdatedAt, rec.CreatedAt, rec.Time),
	}, true
}

// ---- HTTP ----

func getJSON(ctx context.Context, cfg config, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.baseURL+path, nil)
	if err != nil {
		return fmt.Errorf("Nowledge Mem 地址无效（%s）：%w", cfg.baseURL, err)
	}
	applyAuth(req, cfg)
	return doJSON(req, cfg, out)
}

func postJSON(ctx context.Context, cfg config, path string, body any, out any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.baseURL+path, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("Nowledge Mem 地址无效（%s）：%w", cfg.baseURL, err)
	}
	req.Header.Set("Content-Type", "application/json")
	applyAuth(req, cfg)
	return doJSON(req, cfg, out)
}

func applyAuth(req *http.Request, cfg config) {
	req.Header.Set("Accept", "application/json")
	if cfg.apiKey == "" {
		return
	}
	req.Header.Set("Authorization", "Bearer "+cfg.apiKey)
	req.Header.Set("X-API-Key", cfg.apiKey)
}

func doJSON(req *http.Request, cfg config, out any) error {
	resp, err := httpClient.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return errors.New("Nowledge Mem 请求超时")
		}
		return fmt.Errorf("连不上 Nowledge Mem（%s）：请确认本机 Mem 已启动，或检查服务地址", cfg.baseURL)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("读取 Nowledge Mem 响应失败：%w", err)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("Nowledge Mem 拒绝访问（HTTP %d）：请检查 API Key", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail := strings.TrimSpace(string(body))
		if len([]rune(detail)) > 160 {
			detail = string([]rune(detail)[:160])
		}
		if detail != "" {
			return fmt.Errorf("Nowledge Mem 返回 HTTP %d：%s", resp.StatusCode, detail)
		}
		return fmt.Errorf("Nowledge Mem 返回 HTTP %d", resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("Nowledge Mem 响应不是合法 JSON：%w", err)
	}
	return nil
}

// ---- 测试连接动作 ----

type testAction struct{}

func (testAction) ID() string    { return "memory.test" }
func (testAction) Label() string { return "测试连接" }
func (testAction) Fields() []plugin.Field {
	return nil
}
func (testAction) Execute(ctx context.Context, _ plugin.ActionRequest) error {
	_, err := runTest(ctx)
	return err
}
func (testAction) Invoke(ctx context.Context, _ plugin.InvokeRequest) (plugin.InvokeResult, error) {
	msg, err := runTest(ctx)
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	return plugin.InvokeResult{Kind: "inline", Message: msg, Level: "success"}, nil
}

func runTest(ctx context.Context) (string, error) {
	cfg := loadConfig(ctx)
	var health healthResponse
	if err := getJSON(ctx, cfg, "/health", &health); err != nil {
		return "", err
	}
	wm, err := fetchWorkingMemory(ctx, cfg)
	if err != nil {
		return "", err
	}
	focus, briefing := 0, 0
	if wm.Exists {
		sections := splitWorkingMemory(wm.Content)
		focus = len(sections["focus areas"])
		briefing = len(sections["briefing"])
	}
	if !wm.Exists || (focus == 0 && briefing == 0) {
		return fmt.Sprintf("Nowledge Mem 已连接（%s），但当前还没有工作记忆", firstNonEmpty(health.Version, cfg.baseURL)), nil
	}
	return fmt.Sprintf("Nowledge Mem 已连接：Focus %d 条，Briefing %d 条", focus, briefing), nil
}

// ---- 小工具 ----

func truncateRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}

func firstLine(s string) string {
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		s = s[:idx]
	}
	return strings.TrimSpace(s)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func extractMemoryURL(line string) string {
	if idx := strings.Index(line, "nowledgemem://"); idx >= 0 {
		rest := line[idx:]
		if end := strings.IndexAny(rest, ")） \t"); end >= 0 {
			rest = rest[:end]
		}
		return strings.TrimSpace(rest)
	}
	return ""
}
