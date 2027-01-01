package sdk

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

// hostData 通用宿主只读数据 API 客户端。
//
// 插件进程凭宿主注入的 KRSS_PLUGIN_API / KRSS_PLUGIN_TOKEN / KRSS_PLUGIN_ID 访问
// GET /api/plugins/<id>/host/{feeds,folders,filters,entries}；
// 对应权限门由宿主校验（feeds:read / filters:read / entries:read|full）。

func (h *Host) hostDataGET(ctx context.Context, path string, query url.Values, out any) error {
	if !h.Usable() {
		return fmt.Errorf("宿主通道不可用：宿主没有注入 KRSS_PLUGIN_API/TOKEN/ID")
	}
	target := h.api + "/api/plugins/" + url.PathEscape(h.pluginID) + "/host/" + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Krss-Plugin-Token", h.token)
	resp, err := h.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if resp.StatusCode >= 400 {
		var failure struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &failure)
		reason := strings.TrimSpace(failure.Error)
		if reason == "" {
			reason = strings.TrimSpace(string(raw))
		}
		return &HostError{Op: "host/" + path, Status: resp.StatusCode, Reason: reason}
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return err
		}
	}
	return nil
}

// HostFeeds 列出订阅的展示字段（需 feeds:read）。
func (h *Host) HostFeeds(ctx context.Context) ([]plugin.HostFeed, error) {
	var out plugin.HostFeedsResponse
	if err := h.hostDataGET(ctx, "feeds", nil, &out); err != nil {
		return nil, err
	}
	if out.Feeds == nil {
		out.Feeds = []plugin.HostFeed{}
	}
	return out.Feeds, nil
}

// HostFolders 列出文件夹（需 feeds:read）。
func (h *Host) HostFolders(ctx context.Context) ([]plugin.HostFolder, error) {
	var out plugin.HostFoldersResponse
	if err := h.hostDataGET(ctx, "folders", nil, &out); err != nil {
		return nil, err
	}
	if out.Folders == nil {
		out.Folders = []plugin.HostFolder{}
	}
	return out.Folders, nil
}

// HostFilters 列出过滤规则 / 智能文件夹（需 filters:read）。
func (h *Host) HostFilters(ctx context.Context) ([]plugin.HostFilter, error) {
	var out plugin.HostFiltersResponse
	if err := h.hostDataGET(ctx, "filters", nil, &out); err != nil {
		return nil, err
	}
	if out.Filters == nil {
		out.Filters = []plugin.HostFilter{}
	}
	return out.Filters, nil
}

// HostEntries 按目标查询条目（需 entries:read；Content 字段需 entries:full）。
func (h *Host) HostEntries(ctx context.Context, q plugin.HostEntriesQuery) ([]plugin.HostEntry, error) {
	res, err := h.HostEntriesPage(ctx, q)
	if err != nil {
		return nil, err
	}
	return res.Entries, nil
}

// HostEntriesPage 按目标查询条目并返回命中总数（需 entries:read；Content 字段需 entries:full）。
func (h *Host) HostEntriesPage(ctx context.Context, q plugin.HostEntriesQuery) (plugin.HostEntriesResponse, error) {
	query := url.Values{}
	if v := strings.TrimSpace(q.View); v != "" {
		query.Set("view", v)
	}
	if v := strings.TrimSpace(q.FolderID); v != "" {
		query.Set("folderId", v)
	}
	if v := strings.TrimSpace(q.FilterID); v != "" {
		query.Set("filterId", v)
	}
	if len(q.FeedIDs) > 0 {
		ids := make([]string, 0, len(q.FeedIDs))
		for _, id := range q.FeedIDs {
			if id = strings.TrimSpace(id); id != "" {
				ids = append(ids, id)
			}
		}
		if len(ids) > 0 {
			query.Set("feedIds", strings.Join(ids, ","))
		}
	}
	if q.All {
		query.Set("all", "true")
	}
	if len(q.EntryIDs) > 0 {
		ids := make([]string, 0, len(q.EntryIDs))
		for _, id := range q.EntryIDs {
			if id = strings.TrimSpace(id); id != "" {
				ids = append(ids, id)
			}
		}
		if len(ids) > 0 {
			query.Set("entryIds", strings.Join(ids, ","))
		}
	}
	if v := strings.TrimSpace(q.BeforeID); v != "" {
		query.Set("beforeId", v)
	}
	if v := strings.TrimSpace(q.AfterID); v != "" {
		query.Set("afterId", v)
	}
	if v := strings.TrimSpace(q.Sort); v != "" {
		query.Set("sort", v)
	}
	if q.FullContent {
		query.Set("fullContent", "true")
	}
	if q.UnreadOnly != nil {
		query.Set("unread", strconv.FormatBool(*q.UnreadOnly))
	}
	if q.StarredOnly {
		query.Set("starred", "true")
	}
	if v := strings.TrimSpace(q.Keyword); v != "" {
		query.Set("q", v)
	}
	if v := strings.TrimSpace(q.Before); v != "" {
		query.Set("before", v)
	}
	if v := strings.TrimSpace(q.After); v != "" {
		query.Set("after", v)
	}
	if q.Offset > 0 {
		query.Set("offset", strconv.Itoa(q.Offset))
	}
	if q.Limit > 0 {
		query.Set("limit", strconv.Itoa(q.Limit))
	}
	var out plugin.HostEntriesResponse
	if err := h.hostDataGET(ctx, "entries", query, &out); err != nil {
		return plugin.HostEntriesResponse{}, err
	}
	if out.Entries == nil {
		out.Entries = []plugin.HostEntry{}
	}
	return out, nil
}

// HostStats 读取未读 / 星标统计（需 entries:read）。
func (h *Host) HostStats(ctx context.Context) (plugin.HostStats, error) {
	var out plugin.HostStats
	if err := h.hostDataGET(ctx, "stats", nil, &out); err != nil {
		return plugin.HostStats{}, err
	}
	if out.FeedUnread == nil {
		out.FeedUnread = map[string]int{}
	}
	if out.FolderUnread == nil {
		out.FolderUnread = map[string]int{}
	}
	return out, nil
}

// HostEntryIDs 按已读 / 星标状态取条目 ID 列表（需 entries:read），按条目 ID 升序。
func (h *Host) HostEntryIDs(ctx context.Context, q plugin.HostEntryIDsQuery) ([]string, error) {
	query := url.Values{}
	if q.UnreadOnly != nil {
		query.Set("unread", strconv.FormatBool(*q.UnreadOnly))
	}
	if q.StarredOnly {
		query.Set("starred", "true")
	}
	var out struct {
		IDs []string `json:"ids"`
	}
	if err := h.hostDataGET(ctx, "entry-ids", query, &out); err != nil {
		return nil, err
	}
	if out.IDs == nil {
		out.IDs = []string{}
	}
	return out.IDs, nil
}

// HostSemanticSearch 语义搜索条目（需 entries:read）。
// 宿主未配置 / 不可用语义索引时自动回退关键词搜索，并通过 Fallback / FallbackReason 告知。
func (h *Host) HostSemanticSearch(ctx context.Context, q plugin.HostSemanticSearchQuery) (plugin.HostSemanticSearchResponse, error) {
	query := url.Values{}
	query.Set("q", q.Query)
	if q.Limit > 0 {
		query.Set("limit", strconv.Itoa(q.Limit))
	}
	if q.Offset > 0 {
		query.Set("offset", strconv.Itoa(q.Offset))
	}
	if v := strings.TrimSpace(q.FeedID); v != "" {
		query.Set("feedId", v)
	}
	if q.UnreadOnly {
		query.Set("unreadOnly", "true")
	}
	if q.StarredOnly {
		query.Set("starredOnly", "true")
	}
	var out plugin.HostSemanticSearchResponse
	if err := h.hostDataGET(ctx, "semantic-search", query, &out); err != nil {
		return plugin.HostSemanticSearchResponse{}, err
	}
	if out.Hits == nil {
		out.Hits = []plugin.HostSemanticHit{}
	}
	return out, nil
}

// HostEmbeddingStatus 读取宿主语义检索索引状态（需 entries:read；只读）。
func (h *Host) HostEmbeddingStatus(ctx context.Context) (plugin.HostEmbeddingStatus, error) {
	var out plugin.HostEmbeddingStatus
	if err := h.hostDataGET(ctx, "embedding-status", nil, &out); err != nil {
		return plugin.HostEmbeddingStatus{}, err
	}
	return out, nil
}

// HostSimilarEntries 找与某条相似的条目（需 entries:read）。
func (h *Host) HostSimilarEntries(ctx context.Context, q plugin.HostSimilarQuery) (plugin.HostSimilarResponse, error) {
	query := url.Values{}
	if q.Limit > 0 {
		query.Set("limit", strconv.Itoa(q.Limit))
	}
	var out plugin.HostSimilarResponse
	if err := h.hostDataGET(ctx, "entries/"+url.PathEscape(strings.TrimSpace(q.EntryID))+"/similar", query, &out); err != nil {
		return plugin.HostSimilarResponse{}, err
	}
	if out.Hits == nil {
		out.Hits = []plugin.HostSemanticHit{}
	}
	return out, nil
}

func (h *Host) hostDataPOST(ctx context.Context, path string, body any, out any) error {
	if !h.Usable() {
		return fmt.Errorf("宿主通道不可用：宿主没有注入 KRSS_PLUGIN_API/TOKEN/ID")
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = strings.NewReader(string(raw))
	}
	target := h.api + "/api/plugins/" + url.PathEscape(h.pluginID) + "/host/" + path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, reader)
	if err != nil {
		return err
	}
	req.Header.Set("X-Krss-Plugin-Token", h.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 400 {
		var failure struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &failure)
		reason := strings.TrimSpace(failure.Error)
		if reason == "" {
			reason = strings.TrimSpace(string(raw))
		}
		return &HostError{Op: "host/" + path, Status: resp.StatusCode, Reason: reason}
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return err
		}
	}
	return nil
}

// HostTags 列出 Jev 受控标签库（需 entries:read）；includeCandidates=true 连候选标签一起。
func (h *Host) HostTags(ctx context.Context, includeCandidates bool) ([]plugin.HostTag, error) {
	query := url.Values{}
	if includeCandidates {
		query.Set("includeCandidates", "true")
	}
	var out struct {
		Tags []plugin.HostTag `json:"tags"`
	}
	if err := h.hostDataGET(ctx, "tags", query, &out); err != nil {
		return nil, err
	}
	if out.Tags == nil {
		out.Tags = []plugin.HostTag{}
	}
	return out.Tags, nil
}

// HostEntryTags 读取某条目的标签（需 entries:read）。
func (h *Host) HostEntryTags(ctx context.Context, entryID string) ([]plugin.HostEntryTag, error) {
	var out struct {
		Tags []plugin.HostEntryTag `json:"tags"`
	}
	if err := h.hostDataGET(ctx, "entries/"+url.PathEscape(strings.TrimSpace(entryID))+"/tags", nil, &out); err != nil {
		return nil, err
	}
	if out.Tags == nil {
		out.Tags = []plugin.HostEntryTag{}
	}
	return out.Tags, nil
}

// HostRecommendPreferences 读取推荐设置（需 entries:read；只读）。
func (h *Host) HostRecommendPreferences(ctx context.Context) (plugin.HostRecommendPreferences, error) {
	var out plugin.HostRecommendPreferences
	if err := h.hostDataGET(ctx, "recommend-preferences", nil, &out); err != nil {
		return plugin.HostRecommendPreferences{}, err
	}
	if out.TopicLevels == nil {
		out.TopicLevels = map[string]string{}
	}
	if out.FeedLevels == nil {
		out.FeedLevels = map[string]string{}
	}
	return out, nil
}

// HostRecordImpressions 上报推荐列表曝光（需 entries:write；单次最多 200 条，超出截断）；返回实际记录的条数。
func (h *Host) HostRecordImpressions(ctx context.Context, entryIDs []string) (int, error) {
	var out struct {
		Recorded int `json:"recorded"`
	}
	if err := h.hostDataPOST(ctx, "entries/impressions", map[string]any{"entryIds": entryIDs}, &out); err != nil {
		return 0, err
	}
	return out.Recorded, nil
}

// HostRecordDwell 上报条目停留时长（毫秒，需 entries:write；后端上限 10 分钟）。
func (h *Host) HostRecordDwell(ctx context.Context, entryID string, dwellMs int64) error {
	return h.hostDataPOST(ctx, "entries/"+url.PathEscape(strings.TrimSpace(entryID))+"/dwell", map[string]any{"dwellMs": dwellMs}, nil)
}
