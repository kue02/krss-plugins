package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/kue02/krss/sdk/model"
)

// ---------------------------------------------------------------------------
// 收藏来源 / MCP 工具 / 搜索扩展点的外部轨实现：清单来自 /meta，调用体走既有能力派发
// （/capabilities/<permission>），与内置轨同形。载荷里的 op 区分动作（SDK 侧自动派发见
// favorite_capability.go）：
//   favorites.sync  → {op:"pull"|"scopes"|"scope_page"|"content"|"refresh_public_account"|"fetch_public_account", ...}
//   favorites.write → {op:"remove"|"parse_public_account", ...}
//   mcp.tool         → {op:"call", toolId, args}         → {content, error}
//   search.provider  → {op:"search", query}              → {hits}
// 收藏类失败写 payload.error（*FavoriteError），这里还原成 *FavoriteError 返回给宿主。
// ---------------------------------------------------------------------------

// FavoriteSources 实现 FavoriteSourceProvider：清单来自 /meta.favoriteSources。
func (p *remotePlugin) FavoriteSources() []FavoriteSourceDescriptor {
	return p.meta.FavoriteSources
}

// callFavoriteCapability 走能力派发调用收藏类 op：解包 {payload}，把 payload.error 还原为 *FavoriteError。
func (p *remotePlugin) callFavoriteCapability(ctx context.Context, key string, payload any, out any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	var env struct {
		Payload json.RawMessage `json:"payload"`
		Error   string          `json:"error"`
	}
	// 收藏拉取 / 范围分页会批量访问上游（例如 GitHub 一页 100 个仓库逐个补最新 release），
	// 与 sync.source 同一档 5 分钟长预算；仍受 ctx 与宿主 HTTP 请求预算约束，不是无超时。
	if err := p.client.doWith(ctx, p.client.longBudgetClient(), http.MethodPost, CapabilityPath(key), CapabilityRequest{Key: key, Payload: raw}, &env); err != nil {
		if isNotFound(err) {
			return fmt.Errorf("%w: %s", ErrCapabilityUnknown, key)
		}
		return err
	}
	if env.Error != "" {
		return &FavoriteError{Code: FavoriteErrorOther, Message: env.Error}
	}
	if len(env.Payload) == 0 {
		return nil
	}
	var failure struct {
		Error *FavoriteError `json:"error"`
	}
	if err := json.Unmarshal(env.Payload, &failure); err != nil {
		return err
	}
	if failure.Error != nil {
		return failure.Error
	}
	if out != nil {
		if err := json.Unmarshal(env.Payload, out); err != nil {
			return err
		}
	}
	return nil
}

// favoriteListPayload 远端返回的列表出参。
type favoriteListWire struct {
	Items      []FavoriteItem `json:"items"`
	NextCursor string         `json:"nextCursor"`
	Done       bool           `json:"done"`
	Truncated  bool           `json:"truncated"`
	Warnings   []string       `json:"warnings"`
}

func (w favoriteListWire) toList() FavoriteList {
	items := w.Items
	if items == nil {
		items = []FavoriteItem{}
	}
	return FavoriteList{Items: items, NextCursor: w.NextCursor, Done: w.Done, Truncated: w.Truncated, Warnings: w.Warnings}
}

// PullFavorites 经 favorites.sync 能力分页拉取收藏。
func (p *remotePlugin) PullFavorites(ctx context.Context, req FavoritePullRequest) (FavoriteList, error) {
	var out favoriteListWire
	err := p.callFavoriteCapability(ctx, PermissionFavoritesSync, map[string]any{
		"op": "pull", "sourceId": req.SourceID, "accountId": req.AccountID, "cursor": req.Cursor,
	}, &out)
	if err != nil {
		return FavoriteList{}, err
	}
	return out.toList(), nil
}

// RemoveFavorite 经 favorites.write 能力取消收藏。
func (p *remotePlugin) RemoveFavorite(ctx context.Context, sourceID string, ref FavoriteRef) error {
	if ref.SourceID == "" {
		ref.SourceID = sourceID
	}
	return p.callFavoriteCapability(ctx, PermissionFavoritesWrite, map[string]any{
		"op": "remove", "sourceId": sourceID, "ref": ref,
	}, nil)
}

// FavoriteScopes 经 favorites.sync（op=scopes）列来源范围。
func (p *remotePlugin) FavoriteScopes(ctx context.Context, req FavoriteScopeRequest) (FavoriteScopeList, error) {
	var out FavoriteScopeList
	err := p.callFavoriteCapability(ctx, PermissionFavoritesSync, map[string]any{
		"op": "scopes", "sourceId": req.SourceID, "accountId": req.AccountID,
	}, &out)
	if err != nil {
		return FavoriteScopeList{}, err
	}
	if out.Scopes == nil {
		out.Scopes = []FavoriteScopeDesc{}
	}
	return out, nil
}

// PullFavoriteScope 经 favorites.sync（op=scope_page）拉某范围一页。
func (p *remotePlugin) PullFavoriteScope(ctx context.Context, req FavoriteScopePullRequest) (FavoriteScopePage, error) {
	var out FavoriteScopePage
	err := p.callFavoriteCapability(ctx, PermissionFavoritesSync, map[string]any{
		"op": "scope_page", "sourceId": req.SourceID, "accountId": req.AccountID,
		"scopeKey": req.ScopeKey, "cursor": req.Cursor, "meta": req.Meta,
	}, &out)
	if err != nil {
		return FavoriteScopePage{}, err
	}
	if out.Items == nil {
		out.Items = []FavoriteItem{}
	}
	return out, nil
}

// ResolveFavoriteContent 经 favorites.sync（op=content）解析正文 / 音频。
func (p *remotePlugin) ResolveFavoriteContent(ctx context.Context, req FavoriteContentRequest) (FavoriteContent, error) {
	var out FavoriteContent
	err := p.callFavoriteCapability(ctx, PermissionFavoritesSync, map[string]any{
		"op": "content", "sourceId": req.SourceID, "accountId": req.AccountID, "itemId": req.ItemID, "url": req.URL,
	}, &out)
	if err != nil {
		return FavoriteContent{}, err
	}
	return out, nil
}

// ParseFavoritePublicAccount 经 favorites.write（op=parse_public_account）解析公开主页账号。
func (p *remotePlugin) ParseFavoritePublicAccount(ctx context.Context, sourceID, input, label string) (FavoritePublicAccountSpec, error) {
	var out struct {
		Account FavoritePublicAccountSpec `json:"account"`
	}
	err := p.callFavoriteCapability(ctx, PermissionFavoritesWrite, map[string]any{
		"op": "parse_public_account", "sourceId": sourceID, "input": input, "label": label,
	}, &out)
	if err != nil {
		return FavoritePublicAccountSpec{}, err
	}
	return out.Account, nil
}

// RefreshFavoritePublicAccount 经 favorites.sync（op=refresh_public_account）刷新公开主页资料。
func (p *remotePlugin) RefreshFavoritePublicAccount(ctx context.Context, sourceID string, account FavoritePublicAccountSpec) (FavoritePublicAccountSpec, error) {
	var out struct {
		Account FavoritePublicAccountSpec `json:"account"`
	}
	err := p.callFavoriteCapability(ctx, PermissionFavoritesSync, map[string]any{
		"op": "refresh_public_account", "sourceId": sourceID, "account": account,
	}, &out)
	if err != nil {
		return FavoritePublicAccountSpec{}, err
	}
	return out.Account, nil
}

// FetchFavoritePublicAccount 经 favorites.sync（op=fetch_public_account）拉取公开主页条目。
func (p *remotePlugin) FetchFavoritePublicAccount(ctx context.Context, sourceID string, account FavoritePublicAccountSpec) (FavoriteList, error) {
	var out favoriteListWire
	err := p.callFavoriteCapability(ctx, PermissionFavoritesSync, map[string]any{
		"op": "fetch_public_account", "sourceId": sourceID, "account": account,
	}, &out)
	if err != nil {
		return FavoriteList{}, err
	}
	return out.toList(), nil
}

// MCPTools 实现 MCPToolProvider：清单来自 /meta.mcpTools。
func (p *remotePlugin) MCPTools() []MCPToolDescriptor {
	return p.meta.MCPTools
}

// CallMCPTool 经 mcp.tool 能力调用插件工具。
func (p *remotePlugin) CallMCPTool(ctx context.Context, toolID string, args map[string]any) (MCPToolResult, error) {
	raw, _ := json.Marshal(map[string]any{"op": "call", "toolId": toolID, "args": args})
	res, err := p.client.capability(ctx, PermissionMCPTool, CapabilityRequest{Payload: raw})
	if err != nil {
		return MCPToolResult{}, err
	}
	var out MCPToolResult
	if len(res.Payload) > 0 {
		if err := json.Unmarshal(res.Payload, &out); err != nil {
			return MCPToolResult{}, err
		}
	}
	return out, nil
}

// SearchProviders 实现 SearchProvider：清单来自 /meta.searchProviders。
func (p *remotePlugin) SearchProviders() []SearchProviderInfo {
	return p.meta.SearchProviders
}

// Search 经 search.provider 能力补充搜索结果。
func (p *remotePlugin) Search(ctx context.Context, query string) ([]SearchHit, error) {
	raw, _ := json.Marshal(map[string]any{"op": "search", "query": query})
	res, err := p.client.capability(ctx, PermissionSearchProvider, CapabilityRequest{Payload: raw})
	if err != nil {
		return nil, err
	}
	var out struct {
		Hits []SearchHit `json:"hits"`
	}
	if len(res.Payload) > 0 {
		if err := json.Unmarshal(res.Payload, &out); err != nil {
			return nil, err
		}
	}
	return out.Hits, nil
}

// CommentProviders 实现 CommentProvider：清单来自 /meta.commentProviders。
func (p *remotePlugin) CommentProviders() []CommentProviderInfo {
	return p.meta.CommentProviders
}

// ListComments 经 comments.provider 能力拉取顶层评论。
func (p *remotePlugin) ListComments(ctx context.Context, req CommentListRequest) (CommentPage, error) {
	raw, _ := json.Marshal(map[string]any{"op": "list", "list": req})
	return p.callCommentPage(ctx, raw)
}

// ListCommentReplies 经 comments.provider 能力拉取楼中楼回复。
func (p *remotePlugin) ListCommentReplies(ctx context.Context, req CommentRepliesRequest) (CommentPage, error) {
	raw, _ := json.Marshal(map[string]any{"op": "replies", "replies": req})
	return p.callCommentPage(ctx, raw)
}

// callCommentPage 通用评论派发：解析 {page, error}；payload.error 非空返回 *CommentError；
// 网络 / 协议失败按错误类型归类为 network / unsupported / unknown。
//
// 不走 client.capability()：通用能力响应结构把顶层 error 当成字符串；这里自带响应结构
// 直接 do，并按 SDK 真实封包（{"payload": ...}）解包后再读 payload 里的 page / error 对象。
func (p *remotePlugin) callCommentPage(ctx context.Context, raw json.RawMessage) (CommentPage, error) {
	var env struct {
		Payload json.RawMessage `json:"payload"`
		Error   string          `json:"error"`
	}
	req := CapabilityRequest{Key: PermissionCommentsProvider, Payload: raw}
	if err := p.client.do(ctx, http.MethodPost, CapabilityPath(PermissionCommentsProvider), req, &env); err != nil {
		return CommentPage{}, classifyCommentTransportError(err)
	}
	if env.Error != "" {
		return CommentPage{}, NewCommentError(CommentErrorUnknown, env.Error, false)
	}
	var out struct {
		Page  *CommentPage  `json:"page"`
		Error *CommentError `json:"error"`
	}
	if len(env.Payload) > 0 {
		if err := json.Unmarshal(env.Payload, &out); err != nil {
			return CommentPage{}, NewCommentError(CommentErrorUnknown, "comments.provider 响应解析失败: "+err.Error(), false)
		}
	}
	if out.Error != nil {
		return CommentPage{}, out.Error
	}
	page := CommentPage{Items: []CommentItem{}}
	if out.Page != nil {
		page = *out.Page
	}
	normalizeCommentPage(&page)
	return page, nil
}

// classifyCommentTransportError 把 RPC 层错误归一成评论错误：
// 传输 / 网络故障 → network；能力未注册（404）→ unsupported；其余 → unknown。
func classifyCommentTransportError(err error) error {
	var sc statusCoder
	if errors.As(err, &sc) && sc.StatusCode() == http.StatusNotFound {
		return NewCommentError(CommentErrorUnsupported, err.Error(), false)
	}
	switch {
	case errors.Is(err, ErrTransport):
		return NewCommentError(CommentErrorNetwork, err.Error(), true)
	default:
		return NewCommentError(CommentErrorUnknown, err.Error(), false)
	}
}

// 外部插件适配器的 P4-3 / P4-4 / P4-5 扩展点实现：与内置轨同一组可选接口，
// 方法体走 Unix socket RPC。宿主注册表分不清对面是内置还是外部。

// Providers 实现 ProviderProvider：清单来自 /meta.providers。
func (p *remotePlugin) Providers() []ProviderDescriptor {
	return NormalizeProviderDescriptors(p.meta.ID, p.meta.Providers)
}

// TaskHandlers 实现 TaskProvider：处理器清单来自 /meta.taskHandlers，本体是 RPC 包装。
func (p *remotePlugin) TaskHandlers() []TaskHandler {
	out := make([]TaskHandler, 0, len(p.meta.TaskHandlers))
	for _, t := range p.meta.TaskHandlers {
		if t.ID != "" {
			out = append(out, &remoteTaskHandler{client: p.client, id: t.ID, schedule: t.Schedule})
		}
	}
	return out
}

// PipelineStages 实现 PipelineProvider：阶段清单来自 /meta.pipelineStages，本体是 RPC 包装。
func (p *remotePlugin) PipelineStages() []PipelineStage {
	out := make([]PipelineStage, 0, len(p.meta.PipelineStages))
	for _, st := range p.meta.PipelineStages {
		if ValidPipelineStage(st.Name) {
			out = append(out, &remotePipelineStage{client: p.client, stage: st.Name})
		}
	}
	return out
}

// HandleEvent 实现 EventHandler：把宿主事件经 RPC 推给插件进程（外部轨与内置轨同形）。
func (p *remotePlugin) HandleEvent(ctx context.Context, ev Event) error {
	return p.client.deliverEvent(ctx, ev)
}

// HandleLifecycle 实现 LifecycleHandler：把生命周期钩子经 RPC 推给插件进程的 /lifecycle。
// 插件未实现 LifecycleHandler 时 SDK 端点回空对象（no-op），这里等同成功。
func (p *remotePlugin) HandleLifecycle(ctx context.Context, ev LifecycleEvent) error {
	return p.client.deliverLifecycle(ctx, ev)
}

// deliverLifecycle 把一次生命周期事件 POST 给插件进程的 /lifecycle。
func (c *RemoteClient) deliverLifecycle(ctx context.Context, ev LifecycleEvent) error {
	var out struct {
		Error string `json:"error"`
	}
	if err := c.do(ctx, http.MethodPost, RouteLifecycle, ev, &out); err != nil {
		// 旧版 SDK 没有 /lifecycle 端点（404）：视为插件未实现钩子，不当作错误刷日志。
		if isNotFound(err) {
			return nil
		}
		return err
	}
	if out.Error != "" {
		return errors.New(out.Error)
	}
	return nil
}

// deliverEvent 把一次宿主事件 POST 给插件进程的 /events。
func (c *RemoteClient) deliverEvent(ctx context.Context, ev Event) error {
	var out struct {
		Error string `json:"error"`
	}
	if err := c.do(ctx, http.MethodPost, RouteEvents, ev, &out); err != nil {
		return err
	}
	if out.Error != "" {
		return errors.New(out.Error)
	}
	return nil
}

// remoteTaskHandler 把一个外部插件任务处理器包成进程内 TaskHandler。
type remoteTaskHandler struct {
	client   *RemoteClient
	id       string
	schedule *TaskSchedule
}

func (h *remoteTaskHandler) HandlerID() string { return h.id }

// TaskSchedule 实现 ScheduledTaskHandler：周期声明来自 /meta.taskHandlers 条目。
func (h *remoteTaskHandler) TaskSchedule() *TaskSchedule { return h.schedule }

func (h *remoteTaskHandler) Run(ctx context.Context, req TaskRequest) (TaskResult, error) {
	return h.client.runTask(ctx, h.id, req)
}

// runTask 把一次任务执行 POST 给插件进程的 /tasks/<handler>。
func (c *RemoteClient) runTask(ctx context.Context, handlerID string, req TaskRequest) (TaskResult, error) {
	var out struct {
		Output   json.RawMessage `json:"output"`
		Progress int             `json:"progress"`
		Error    string          `json:"error"`
	}
	if err := c.do(ctx, http.MethodPost, TaskPath(handlerID), req, &out); err != nil {
		return TaskResult{}, err
	}
	if out.Error != "" {
		return TaskResult{}, errors.New(out.Error)
	}
	return TaskResult{Output: out.Output, Progress: out.Progress}, nil
}

// remotePipelineStage 把一个外部插件流水线阶段包成进程内 PipelineStage。
// 走通用能力派发入口 /capabilities/pipeline.<stage>；请求载荷是 PipelineContext，
// 响应 payload 回写 entry / feed。
type remotePipelineStage struct {
	client *RemoteClient
	stage  string
}

func (s *remotePipelineStage) StageName() string { return s.stage }

func (s *remotePipelineStage) Process(ctx context.Context, req PipelineContext) (PipelineContext, error) {
	raw, err := json.Marshal(req)
	if err != nil {
		return req, err
	}
	res, err := s.client.capability(ctx, "pipeline."+s.stage, CapabilityRequest{Payload: raw})
	if err != nil {
		return req, err
	}
	var back struct {
		Entry         *model.Entry           `json:"entry"`
		Feed          *model.Feed            `json:"feed"`
		FetchRequest  *FetchRequestOverride  `json:"fetchRequest"`
		FetchResponse *FetchResponseDecision `json:"fetchResponse"`
		RankWeight    *float64               `json:"rankWeight"`
	}
	if len(res.Payload) > 0 {
		if err := json.Unmarshal(res.Payload, &back); err != nil {
			return req, err
		}
	}
	if back.Entry != nil {
		req.Entry = *back.Entry
	}
	if back.Feed != nil {
		req.Feed = *back.Feed
	}
	if back.FetchRequest != nil {
		req.FetchRequest = back.FetchRequest
	}
	if back.FetchResponse != nil {
		req.FetchResponse = back.FetchResponse
	}
	if back.RankWeight != nil {
		req.RankWeight = back.RankWeight
	}
	return req, nil
}
