package miniflux

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

// syncError 组装一条结构化失败；UpstreamStatus 透传上游 HTTP 码。
func syncError(code, message string, upstreamStatus int, retryable bool) *plugin.SyncError {
	return &plugin.SyncError{
		Code:           code,
		Message:        message,
		UpstreamStatus: upstreamStatus,
		Retryable:      retryable,
	}
}

// mapUpstreamError 把上游错误归一为 SyncError：缺配置 / APIError 按状态码映射 / 网络错误可重试。
func mapUpstreamError(err error) *plugin.SyncError {
	if err == nil {
		return nil
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		switch {
		case apiErr.Status == http.StatusBadRequest || apiErr.Status == http.StatusUnprocessableEntity:
			return syncError(plugin.SyncErrorCodeInvalid, "Miniflux 拒绝请求："+apiErr.Message, apiErr.Status, false)
		case apiErr.Status == http.StatusUnauthorized || apiErr.Status == http.StatusForbidden:
			return syncError(plugin.SyncErrorCodeUnauthorized, "Miniflux 鉴权失败："+apiErr.Message, apiErr.Status, false)
		case apiErr.Status == http.StatusNotFound:
			return syncError(plugin.SyncErrorCodeNotFound, "Miniflux 订阅不存在："+apiErr.Message, apiErr.Status, false)
		case apiErr.Status == http.StatusConflict:
			return syncError(plugin.SyncErrorCodeConflict, "Miniflux 拒绝请求："+apiErr.Message, apiErr.Status, false)
		case apiErr.Status == http.StatusTooManyRequests || apiErr.Status >= 500:
			return syncError(plugin.SyncErrorCodeUpstream, apiErr.Error(), apiErr.Status, true)
		default:
			return syncError(plugin.SyncErrorCodeInvalid, apiErr.Error(), apiErr.Status, false)
		}
	}
	return syncError(plugin.SyncErrorCodeUpstream, "调用 Miniflux 失败："+err.Error(), 0, true)
}

// validFeedURL 要求 http/https 且带主机名。
func validFeedURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}

// validateRuleFields 校验 Fields 里的字段 id；未知 id 一律按 invalid 拒绝。
// 返回的 map 只保留已知规则字段（出现空串也保留，用于清空远端规则）。
func validateRuleFields(fields map[string]string) (map[string]string, *plugin.SyncError) {
	known := make(map[string]string, len(feedRuleFields))
	for id, v := range fields {
		isKnown := false
		for _, k := range feedRuleFields {
			if id == k {
				isKnown = true
				break
			}
		}
		if !isKnown {
			return nil, syncError(plugin.SyncErrorCodeInvalid, "未知订阅字段："+id, 0, false)
		}
		known[id] = v
	}
	return known, nil
}

// mapFeedToSync 把远端 feed 映射成 SyncFeed；Fields 四项规则始终带空串。
func mapFeedToSync(f feed) plugin.SyncFeed {
	folder := ""
	if f.Category != nil {
		folder = f.Category.Title
	}
	return plugin.SyncFeed{
		Key:         strconv.FormatInt(f.ID, 10),
		URL:         f.FeedURL,
		SiteURL:     f.SiteURL,
		Title:       f.Title,
		Description: f.Description,
		Folder:      folder,
		Fields:      ruleFieldsMap(f),
	}
}

// resolveFeedKey 解析远端订阅 id；非法按 invalid 拒绝。
func resolveFeedKey(key string) (int64, *plugin.SyncError) {
	id, err := strconv.ParseInt(strings.TrimSpace(key), 10, 64)
	if err != nil || id <= 0 {
		return 0, syncError(plugin.SyncErrorCodeInvalid, "订阅 ID 非法："+key, 0, false)
	}
	return id, nil
}

// ensureTargetCategory 按文件夹名解析远端分类；空名返回 nil（交给 Miniflux 默认分类）。
func (p *Plugin) ensureTargetCategory(ctx context.Context, client *Client, folder *string) (*category, *plugin.SyncError) {
	if folder == nil || strings.TrimSpace(*folder) == "" {
		return nil, nil
	}
	cat, err := client.EnsureCategory(ctx, strings.TrimSpace(*folder))
	if err != nil {
		return nil, mapUpstreamError(err)
	}
	return cat, nil
}

// handleFeedCreate 远端新建订阅：folder 空走默认分类；Fields 四项规则原样提交。
func (p *Plugin) handleFeedCreate(ctx context.Context, in *plugin.SyncRequest, resp *plugin.SyncResponse) {
	client, err := p.client(ctx)
	if err != nil {
		resp.Error = syncError(plugin.SyncErrorCodeNotConfigured, err.Error(), 0, false)
		return
	}
	req := in.FeedCreate
	if req == nil {
		resp.Error = syncError(plugin.SyncErrorCodeInvalid, "缺少新建订阅载荷", 0, false)
		return
	}
	if !validFeedURL(req.URL) {
		resp.Error = syncError(plugin.SyncErrorCodeInvalid, "订阅地址不是合法的 http/https 链接", 0, false)
		return
	}
	rules, syncErr := validateRuleFields(req.Fields)
	if syncErr != nil {
		resp.Error = syncErr
		return
	}
	cat, syncErr := p.ensureTargetCategory(ctx, client, req.Folder)
	if syncErr != nil {
		resp.Error = syncErr
		return
	}

	payload := map[string]any{"feed_url": strings.TrimSpace(req.URL)}
	if title := strings.TrimSpace(req.Title); title != "" {
		payload["title"] = title
	}
	if cat != nil {
		payload["category_id"] = cat.ID
	}
	for _, id := range feedRuleFields {
		if v, ok := rules[id]; ok {
			payload[id] = v
		}
	}

	created, err := client.CreateFeed(ctx, payload)
	if err != nil {
		resp.Error = mapUpstreamError(err)
		return
	}
	resp.FeedCreate = &plugin.SyncFeedCreateResult{Feed: ptrFeed(mapFeedToSync(*created))}
}

// handleFeedUpdate 按 feedKey 局部更新：只提交请求中出现的字段；Folder 空串=根目录，拒绝。
func (p *Plugin) handleFeedUpdate(ctx context.Context, in *plugin.SyncRequest, resp *plugin.SyncResponse) {
	client, err := p.client(ctx)
	if err != nil {
		resp.Error = syncError(plugin.SyncErrorCodeNotConfigured, err.Error(), 0, false)
		return
	}
	req := in.FeedUpdate
	if req == nil {
		resp.Error = syncError(plugin.SyncErrorCodeInvalid, "缺少更新订阅载荷", 0, false)
		return
	}
	id, syncErr := resolveFeedKey(req.FeedKey)
	if syncErr != nil {
		resp.Error = syncErr
		return
	}
	if req.Title != nil && strings.TrimSpace(*req.Title) == "" {
		resp.Error = syncError(plugin.SyncErrorCodeInvalid, "标题不能为空", 0, false)
		return
	}
	if req.URL != nil && !validFeedURL(*req.URL) {
		resp.Error = syncError(plugin.SyncErrorCodeInvalid, "订阅地址不是合法的 http/https 链接", 0, false)
		return
	}
	if req.Folder != nil && strings.TrimSpace(*req.Folder) == "" {
		resp.Error = syncError(plugin.SyncErrorCodeInvalid, "Miniflux 不支持无分类订阅，请选择顶层文件夹", 0, false)
		return
	}
	rules, syncErr := validateRuleFields(req.Fields)
	if syncErr != nil {
		resp.Error = syncErr
		return
	}
	cat, syncErr := p.ensureTargetCategory(ctx, client, req.Folder)
	if syncErr != nil {
		resp.Error = syncErr
		return
	}

	payload := map[string]any{}
	if req.Title != nil {
		payload["title"] = strings.TrimSpace(*req.Title)
	}
	if req.URL != nil {
		payload["feed_url"] = strings.TrimSpace(*req.URL)
	}
	if req.Folder != nil {
		if cat != nil {
			payload["category_id"] = cat.ID
		}
	}
	for _, id := range feedRuleFields {
		if v, ok := rules[id]; ok {
			payload[id] = v
		}
	}

	updated, err := client.UpdateFeed(ctx, id, payload)
	if err != nil {
		resp.Error = mapUpstreamError(err)
		return
	}
	resp.FeedUpdate = &plugin.SyncFeedUpdateResult{Feed: ptrFeed(mapFeedToSync(*updated))}
}

// handleFeedDelete 远端删除订阅：204 成功；404 视为远端已不存在（AlreadyGone）。
func (p *Plugin) handleFeedDelete(ctx context.Context, in *plugin.SyncRequest, resp *plugin.SyncResponse) {
	client, err := p.client(ctx)
	if err != nil {
		resp.Error = syncError(plugin.SyncErrorCodeNotConfigured, err.Error(), 0, false)
		return
	}
	req := in.FeedDelete
	if req == nil {
		resp.Error = syncError(plugin.SyncErrorCodeInvalid, "缺少删除订阅载荷", 0, false)
		return
	}
	id, syncErr := resolveFeedKey(req.FeedKey)
	if syncErr != nil {
		resp.Error = syncErr
		return
	}
	if err := client.DeleteFeed(ctx, id); err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound {
			resp.FeedDelete = &plugin.SyncFeedDeleteResult{AlreadyGone: true}
			return
		}
		resp.Error = mapUpstreamError(err)
		return
	}
	resp.FeedDelete = &plugin.SyncFeedDeleteResult{Deleted: true}
}

// ptrFeed 返回 SyncFeed 指针（结果契约要求 Feed 为指针）。
func ptrFeed(f plugin.SyncFeed) *plugin.SyncFeed { return &f }
