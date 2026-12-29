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
