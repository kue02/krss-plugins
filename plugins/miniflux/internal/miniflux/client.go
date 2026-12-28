// Package miniflux Miniflux 官方同步源插件：拉取订阅与条目、回写已读/未读与星标状态。
//
// 出网一律走宿主代抓（netClient 抽象到 *sdk.Host.Net），插件进程不直连 Miniflux；
// 测试时注入 fake doer（httptest fake Miniflux）。API Token 只放进请求头，不进日志、不进错误串。
package miniflux

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

// netClient 出网抽象：生产实现是 *sdk.Host（宿主代抓），测试注入可控的 fake。
type netClient interface {
	Net(ctx context.Context, req plugin.NetRequest) (plugin.NetResponse, error)
}

// Client 一个 Miniflux 实例的 API 客户端。
type Client struct {
	baseURL string
	token   string
	doer    netClient
}

// NewClient 造客户端。baseURL 去尾斜杠；token 为空由调用方在配置校验阶段拦下。
func NewClient(doer netClient, baseURL, token string) *Client {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	return &Client{baseURL: baseURL, token: strings.TrimSpace(token), doer: doer}
}

// APIError 上游 Miniflux 返回的非 2xx 错误。Status 是 HTTP 码，Message 取 error_message。
type APIError struct {
	Status       int
	Message      string
	TokenInvalid bool
}

func (e *APIError) Error() string {
	reason := e.Message
	if reason == "" {
		reason = "无响应正文"
	}
	return fmt.Sprintf("Miniflux HTTP %d: %s", e.Status, reason)
}

// parseAPIError 解析 Miniflux 错误体 {"error_message": "..."}；正文为空时回落成纯文本。
func parseAPIError(status int, body string) error {
	var parsed struct {
		ErrorMessage string `json:"error_message"`
	}
	_ = json.Unmarshal([]byte(body), &parsed)
	msg := strings.TrimSpace(parsed.ErrorMessage)
	if msg == "" {
		msg = strings.TrimSpace(body)
	}
	return &APIError{
		Status:       status,
		Message:      msg,
		TokenInvalid: status == http.StatusUnauthorized,
	}
}

// do 发一次请求。body 为 nil 时不带 Content-Type。返回解析前的响应体与状态码。
func (c *Client) do(ctx context.Context, method, path string, q url.Values, body any) ([]byte, int, error) {
	target := c.baseURL + path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	headers := map[string]string{
		"Accept":       "application/json",
		"X-Auth-Token": c.token,
	}
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
		headers["Content-Type"] = "application/json"
	}
	resp, err := c.doer.Net(ctx, plugin.NetRequest{
		URL:     target,
		Method:  method,
		Headers: headers,
		Body:    string(raw),
	})
	if err != nil {
		return nil, 0, err
	}
	if resp.Status < 200 || resp.Status >= 300 {
		return nil, resp.Status, parseAPIError(resp.Status, resp.Body)
	}
	return []byte(resp.Body), resp.Status, nil
}

// ---- 上游对象（只保留插件用到的字段）----

type meUser struct {
	Username string `json:"username"`
	IsAdmin  bool   `json:"is_admin"`
	Language string `json:"language"`
}

type category struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

type feed struct {
	ID                    int64     `json:"id"`
	FeedURL               string    `json:"feed_url"`
	SiteURL               string    `json:"site_url"`
	Title                 string    `json:"title"`
	Description           string    `json:"description"`
	Category              *category `json:"category"`
	Icon                  *feedIcon `json:"icon"`
	ScraperRules          string    `json:"scraper_rules"`
	KeeplistRules         string    `json:"keeplist_rules"`
	BlocklistRules        string    `json:"blocklist_rules"`
	RewriteRules          string    `json:"rewrite_rules"`
	BlockFilterEntryRules string    `json:"block_filter_entry_rules"`
	KeepFilterEntryRules  string    `json:"keep_filter_entry_rules"`
	URLRewriteRules       string    `json:"urlrewrite_rules"`
}

// feedRuleFields 插件声明的七项额外规则字段 id，顺序与 manifest feedFields 一致。
// Miniflux 2.3 的 REST API JSON 字段名是 urlrewrite_rules（数据库列名 url_rewrite_rules），这里以 API 为准。
var feedRuleFields = []string{
	"scraper_rules", "blocklist_rules", "keeplist_rules", "rewrite_rules",
	"block_filter_entry_rules", "keep_filter_entry_rules", "urlrewrite_rules",
}

// feedIcon 订阅在 Miniflux 库里绑定的图标引用；icon_id>0 表示远端有图标。
type feedIcon struct {
	FeedID         int64  `json:"feed_id"`
	IconID         int64  `json:"icon_id"`
	ExternalIconID string `json:"external_icon_id"`
}

// feedIconResponse GET /v1/feeds/<id>/icon 的返回体；data 可能带 "<mime>;base64," 前缀。
type feedIconResponse struct {
	ID       int64  `json:"id"`
	MimeType string `json:"mime_type"`
	Data     string `json:"data"`
}

type enclosure struct {
	URL      string `json:"url"`
	MimeType string `json:"mime_type"`
}

type entry struct {
	ID          int64       `json:"id"`
	FeedID      int64       `json:"feed_id"`
	Status      string      `json:"status"`
	Title       string      `json:"title"`
	URL         string      `json:"url"`
	Author      string      `json:"author"`
	Content     string      `json:"content"`
	PublishedAt string      `json:"published_at"`
	Starred     bool        `json:"starred"`
	Enclosures  []enclosure `json:"enclosures"`
}

type entriesResponse struct {
	Total   int     `json:"total"`
	Entries []entry `json:"entries"`
}

type versionInfo struct {
	Version string `json:"version"`
}

// Version GET /v1/version：实例版本；端点不可用时返回 error，由调用方决定是否容忍。
func (c *Client) Version(ctx context.Context) (*versionInfo, error) {
	raw, _, err := c.do(ctx, http.MethodGet, "/v1/version", nil, nil)
	if err != nil {
		return nil, err
	}
	var v versionInfo
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, fmt.Errorf("解析 Miniflux 版本信息失败: %w", err)
	}
	return &v, nil
}

// Me GET /v1/me：测试连接用。
func (c *Client) Me(ctx context.Context) (*meUser, error) {
	raw, _, err := c.do(ctx, http.MethodGet, "/v1/me", nil, nil)
	if err != nil {
		return nil, err
	}
	var me meUser
	if err := json.Unmarshal(raw, &me); err != nil {
		return nil, fmt.Errorf("解析 Miniflux 用户信息失败: %w", err)
	}
	return &me, nil
}

// Categories GET /v1/categories。
func (c *Client) Categories(ctx context.Context) ([]category, error) {
	raw, _, err := c.do(ctx, http.MethodGet, "/v1/categories", nil, nil)
	if err != nil {
		return nil, err
	}
	var out []category
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("解析 Miniflux 分类失败: %w", err)
	}
	return out, nil
}

// CreateCategory POST /v1/categories {title}；返回新建分类。
func (c *Client) CreateCategory(ctx context.Context, title string) (*category, error) {
	payload := map[string]any{"title": title}
	raw, _, err := c.do(ctx, http.MethodPost, "/v1/categories", nil, payload)
	if err != nil {
		return nil, err
	}
	var out category
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("解析 Miniflux 分类失败: %w", err)
	}
	return &out, nil
}

// EnsureCategory 按标题精确匹配（trim 后忽略大小写）已有分类；无则创建，撞 409 再取一次匹配。
func (c *Client) EnsureCategory(ctx context.Context, title string) (*category, error) {
	want := strings.TrimSpace(title)
	cats, err := c.Categories(ctx)
	if err != nil {
		return nil, err
	}
	for _, cat := range cats {
		if strings.EqualFold(strings.TrimSpace(cat.Title), want) {
			return &cat, nil
		}
	}
	created, err := c.CreateCategory(ctx, want)
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.Status == http.StatusConflict {
			cats, reErr := c.Categories(ctx)
			if reErr != nil {
				return nil, reErr
			}
			for _, cat := range cats {
				if strings.EqualFold(strings.TrimSpace(cat.Title), want) {
					return &cat, nil
				}
			}
		}
		return nil, err
	}
	return created, nil
}

// Feeds GET /v1/feeds。
func (c *Client) Feeds(ctx context.Context) ([]feed, error) {
	raw, _, err := c.do(ctx, http.MethodGet, "/v1/feeds", nil, nil)
	if err != nil {
		return nil, err
	}
	var out []feed
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("解析 Miniflux 订阅列表失败: %w", err)
	}
	return out, nil
}

// GetFeed GET /v1/feeds/<id>。
func (c *Client) GetFeed(ctx context.Context, id int64) (*feed, error) {
	raw, _, err := c.do(ctx, http.MethodGet, fmt.Sprintf("/v1/feeds/%d", id), nil, nil)
	if err != nil {
		return nil, err
	}
	var out feed
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("解析 Miniflux 订阅失败: %w", err)
	}
	return &out, nil
}

// CreateFeed POST /v1/feeds：先解析 {feed_id}，再 GET 完整订阅；GET 失败时回落带已知字段的最小对象。
func (c *Client) CreateFeed(ctx context.Context, payload map[string]any) (*feed, error) {
	raw, _, err := c.do(ctx, http.MethodPost, "/v1/feeds", nil, payload)
	if err != nil {
		return nil, err
	}
	var created struct {
		FeedID int64 `json:"feed_id"`
	}
	_ = json.Unmarshal(raw, &created)
	if created.FeedID > 0 {
		if full, err := c.GetFeed(ctx, created.FeedID); err == nil {
			return full, nil
		}
	}
	fallback := &feed{}
	if v, ok := payload["title"].(string); ok {
		fallback.Title = v
	}
	if v, ok := payload["feed_url"].(string); ok {
		fallback.FeedURL = v
	}
	if created.FeedID > 0 {
		fallback.ID = created.FeedID
	}
	return fallback, nil
}

// UpdateFeed PUT /v1/feeds/<id>，返回更新后的完整订阅。
func (c *Client) UpdateFeed(ctx context.Context, id int64, payload map[string]any) (*feed, error) {
	raw, _, err := c.do(ctx, http.MethodPut, fmt.Sprintf("/v1/feeds/%d", id), nil, payload)
	if err != nil {
		return nil, err
	}
	var out feed
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("解析 Miniflux 订阅失败: %w", err)
	}
	return &out, nil
}

// DeleteFeed DELETE /v1/feeds/<id>；204 成功；404 由调用方按 AlreadyGone 归类。
func (c *Client) DeleteFeed(ctx context.Context, id int64) error {
	_, _, err := c.do(ctx, http.MethodDelete, fmt.Sprintf("/v1/feeds/%d", id), nil, nil)
	return err
}

// FeedIcon GET /v1/feeds/<id>/icon：拉取该订阅的图标字节（JSON 封装）。
func (c *Client) FeedIcon(ctx context.Context, id int64) (*feedIconResponse, error) {
	raw, _, err := c.do(ctx, http.MethodGet, fmt.Sprintf("/v1/feeds/%d/icon", id), nil, nil)
	if err != nil {
		return nil, err
	}
	var out feedIconResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("解析 Miniflux 图标失败: %w", err)
	}
	return &out, nil
}

// Entries GET /v1/entries，查询条件由 q 给定。
func (c *Client) Entries(ctx context.Context, q url.Values) (*entriesResponse, error) {
	raw, _, err := c.do(ctx, http.MethodGet, "/v1/entries", q, nil)
	if err != nil {
		return nil, err
	}
	var out entriesResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("解析 Miniflux 条目失败: %w", err)
	}
	return &out, nil
}

// UpdateEntriesStatus 批量改已读/未读：PUT /v1/entries {entry_ids, status}。
func (c *Client) UpdateEntriesStatus(ctx context.Context, ids []int64, status string) error {
	payload := map[string]any{"entry_ids": ids, "status": status}
	_, _, err := c.do(ctx, http.MethodPut, "/v1/entries", nil, payload)
	return err
}

// UpdateEntriesStarred 批量改星标：PUT /v1/entries {entry_ids, starred}。
func (c *Client) UpdateEntriesStarred(ctx context.Context, ids []int64, starred bool) error {
	payload := map[string]any{"entry_ids": ids, "starred": starred}
	_, _, err := c.do(ctx, http.MethodPut, "/v1/entries", nil, payload)
	return err
}

// Entry GET /v1/entries/<id>；404 由调用方按「远端已删除」归类。
func (c *Client) Entry(ctx context.Context, id int64) (*entry, error) {
	raw, _, err := c.do(ctx, http.MethodGet, fmt.Sprintf("/v1/entries/%d", id), nil, nil)
	if err != nil {
		return nil, err
	}
	var out entry
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("解析 Miniflux 条目失败: %w", err)
	}
	return &out, nil
}

// Bookmark PUT /v1/entries/<id>/bookmark：切换星标（toggle）。
func (c *Client) Bookmark(ctx context.Context, id int64) error {
	_, _, err := c.do(ctx, http.MethodPut, fmt.Sprintf("/v1/entries/%d/bookmark", id), nil, nil)
	return err
}
