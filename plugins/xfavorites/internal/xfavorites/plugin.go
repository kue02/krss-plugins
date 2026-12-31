package xfavorites

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

const (
	pluginID       = "xfavorites"
	pluginVersion  = "0.0.1"
	credentialSite = "x"
)

// HostClient 插件对宿主通道的最小依赖面（*sdk.Host 天然满足）。
type HostClient interface {
	Net(ctx context.Context, req plugin.NetRequest) (plugin.NetResponse, error)
	Credentials(ctx context.Context, site string) (map[string]string, error)
	CredentialsForAccount(ctx context.Context, site, accountID string) (map[string]string, error)
}

// Plugin X 书签收藏插件。
type Plugin struct {
	host HostClient
}

// New 构造插件实例。host 由 main 注入 sdk.NewHost()。
func New(host HostClient) *Plugin { return &Plugin{host: host} }

var (
	_ plugin.FavoriteSourceProvider = (*Plugin)(nil)
)

// Meta 插件元信息。
func (p *Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:          pluginID,
		Name:        "X 收藏",
		Description: "拉取 X（Twitter）书签收藏，支持取消书签；登录态 Cookie 存宿主凭证库。",
		Version:     pluginVersion,
		Transport:   plugin.TransportHTTP,
		CredentialSites: []string{credentialSite},
		Permissions: []string{
			plugin.PermissionNetwork,
			plugin.PermissionSettings,
			plugin.PermissionCredentials,
			plugin.PermissionFavoritesSync,
			plugin.PermissionFavoritesWrite,
		},
		Network: &plugin.NetworkConfig{
			Hosts: []string{"x.com", "api.x.com", "pbs.twimg.com"},
			RequestHeaders: []string{
				"authorization", "x-csrf-token", "x-twitter-auth-type",
				"x-twitter-active-user", "x-twitter-client-language", "x-client-transaction-id",
			},
		},
	}
}

// Actions 无（X 无扫码登录）。
func (p *Plugin) Actions() []plugin.Action { return nil }

// SettingsSections 无（settings schema 在 plugin.json 声明）。
func (p *Plugin) SettingsSections() []plugin.SettingsSection { return nil }

// EntryProcessors 无。
func (p *Plugin) EntryProcessors() []plugin.EntryProcessor { return nil }

// FetchClassifiers 无。
func (p *Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// FavoriteSources 声明 X 书签来源。
func (p *Plugin) FavoriteSources() []plugin.FavoriteSourceDescriptor {
	return []plugin.FavoriteSourceDescriptor{{
		ID:             "x",
		Label:          "X",
		Order:          30,
		CredentialSite: credentialSite,
		CookieHint:     "需要浏览器 Cookie 里的 auth_token 与 ct0",
	}}
}

// credentials 解析 Cookie 并拆出 auth_token / ct0；accountID 为空回落默认账号。
func (p *Plugin) credentials(ctx context.Context, accountID string) (string, string, error) {
	cookie := ""
	if p.host != nil {
		creds, err := p.host.CredentialsForAccount(ctx, credentialSite, accountID)
		if err != nil {
			creds = nil
		}
		if v, ok := creds["cookie"]; ok {
			cookie = strings.TrimSpace(v)
		}
		if cookie == "" {
			if fallback, err := p.host.Credentials(ctx, credentialSite); err == nil {
				if v, ok := fallback["cookie"]; ok {
					cookie = strings.TrimSpace(v)
				}
			}
		}
	}
	if cookie == "" {
		return "", "", plugin.NewFavoriteError(plugin.FavoriteErrorLoginRequired, authMessage, 0)
	}
	cookie = normalizeCookie(cookie)
	authToken := extractCookie(cookie, "auth_token")
	ct0 := extractCookie(cookie, "ct0")
	if authToken == "" || ct0 == "" {
		return "", "", plugin.NewFavoriteError(plugin.FavoriteErrorLoginRequired,
			"X Cookie 需要同时包含 auth_token 和 ct0", 0)
	}
	return cookie, ct0, nil
}

// normalizeCookie 去掉 `cookie:` 前缀、换行折成分号、清理多余分号。
func normalizeCookie(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.ReplaceAll(s, "\r", ";")
	s = strings.ReplaceAll(s, "\n", ";")
	s = strings.ReplaceAll(s, "; ;", ";")
	return strings.Trim(s, " ;")
}

// extractCookie 从 Cookie 串里取某个键的原始值。
func extractCookie(cookie, name string) string {
	lower := strings.ToLower(name)
	for _, part := range strings.Split(cookie, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		eq := strings.Index(part, "=")
		if eq < 0 {
			continue
		}
		if strings.ToLower(strings.TrimSpace(part[:eq])) == lower {
			return strings.TrimSpace(part[eq+1:])
		}
	}
	return ""
}

// do 经宿主代抓一次 GraphQL 请求，返回响应体与状态。
func (p *Plugin) do(ctx context.Context, method, rawURL, cookie, ct0, body string) (plugin.NetResponse, error) {
	headers := map[string]string{
		"accept":                  "*/*",
		"accept-language":         "en-US,en;q=0.9",
		"authorization":           "Bearer " + xWebBearerToken,
		"x-csrf-token":            ct0,
		"x-twitter-auth-type":    "OAuth2Session",
		"x-twitter-active-user":  "yes",
		"x-twitter-client-language": "en",
		"x-client-transaction-id": xTransactionID(),
		"user-agent":             xUserAgent,
		"origin":                 "https://x.com",
		"referer":                "https://x.com/i/bookmarks",
		"cookie":                 cookie,
	}
	if body != "" {
		headers["content-type"] = "application/json"
	}
	if p.host == nil {
		return plugin.NetResponse{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "宿主通道不可用", 0)
	}
	return p.host.Net(ctx, plugin.NetRequest{URL: rawURL, Method: method, Headers: headers, Body: body})
}

// PullFavorites 拉取一页书签（游标分页）。
func (p *Plugin) PullFavorites(ctx context.Context, req plugin.FavoritePullRequest) (plugin.FavoriteList, error) {
	cookie, ct0, err := p.credentials(ctx, req.AccountID)
	if err != nil {
		return plugin.FavoriteList{}, err
	}
	collected := make([]xParsedTweet, 0, bookmarkPageSize*bookmarkPagesCap)
	seen := make(map[string]bool)
	cursor := strings.TrimSpace(req.Cursor)
	truncated := false
	// 单轮最多翻 bookmarkPagesCap 页（≈500 条），达到上限置 Truncated，下一轮续拉。
	for page := 0; page < bookmarkPagesCap; page++ {
		pageTweets, nextCursor, err := p.fetchBookmarkPage(ctx, cookie, ct0, cursor, seen)
		if err != nil {
			return plugin.FavoriteList{}, err
		}
		before := len(collected)
		collected = append(collected, pageTweets...)
		cursor = nextCursor
		if cursor == "" || len(collected) == before {
			break
		}
		if page == bookmarkPagesCap-1 {
			truncated = true
		}
	}
	return plugin.FavoriteList{
		Items:      mapXItems(collected),
		NextCursor: cursor,
		Done:       cursor == "",
		Truncated:  truncated,
	}, nil
}

// fetchBookmarkPage 拉取一页书签，返回本页条目与下一页游标。
func (p *Plugin) fetchBookmarkPage(ctx context.Context, cookie, ct0, cursor string, seen map[string]bool) ([]xParsedTweet, string, error) {
	featuresJSON, _ := json.Marshal(xBookmarksFeatures)
	variables := map[string]any{
		"count":                    bookmarkPageSize,
		"includePromotedContent":   false,
		"withDownvotePerspective":  false,
		"withReactionsMetadata":    false,
		"withReactionsPerspective": false,
	}
	if cursor != "" {
		variables["cursor"] = cursor
	}
	variablesJSON, _ := json.Marshal(variables)
	params := url.Values{}
	params.Set("variables", string(variablesJSON))
	params.Set("features", string(featuresJSON))

	var body plugin.NetResponse
	ok := false
	for _, queryID := range []string{xBookmarksQueryID, xBookmarksFallbackQueryID} {
		endpoint := fmt.Sprintf("https://x.com/i/api/graphql/%s/Bookmarks?%s", queryID, params.Encode())
		resp, err := p.do(ctx, "GET", endpoint, cookie, ct0, "")
		if err != nil {
			return nil, "", err
		}
		switch resp.Status {
		case httpNotFound:
			continue // 查询 ID 过期，换下一个
		case httpUnauthorized, httpForbidden:
			return nil, "", classifyXStatus(resp.Status, "X Cookie 未登录或已过期")
		case httpTooManyRequests:
			return nil, "", classifyXStatus(resp.Status, "X 书签请求被限流")
		}
		if resp.Status < 200 || resp.Status >= 300 {
			return nil, "", classifyXStatus(resp.Status,
				fmt.Sprintf("X 书签接口返回 HTTP %d", resp.Status))
		}
		body = resp
		ok = true
		break
	}
	if !ok {
		return nil, "", plugin.NewFavoriteError(plugin.FavoriteErrorOther,
			"X 书签接口版本可能已更新（Bookmarks queryId 失效）", 0)
	}

	var payload map[string]any
	if err := json.Unmarshal([]byte(body.Body), &payload); err != nil {
		return nil, "", plugin.NewFavoriteError(plugin.FavoriteErrorOther, "解析 X 书签失败: "+err.Error(), 0)
	}
	if errs, ok := payload["errors"].([]any); ok && len(errs) > 0 {
		msg, _ := json.Marshal(errs)
		return nil, "", plugin.NewFavoriteError(plugin.FavoriteErrorOther,
			"X 书签接口报错: "+truncateRunes(string(msg), 200), 0)
	}
	timeline := xMapMap(payload, "data")
	if timeline == nil {
		return nil, "", plugin.NewFavoriteError(plugin.FavoriteErrorOther, "X 书签响应缺少 data", 0)
	}
	timelineV2 := xMapMap(timeline, "bookmark_timeline_v2")
	if timelineV2 == nil {
		timelineV2 = xMapMap(timeline, "bookmark_timeline")
	}
	if timelineV2 == nil {
		return nil, "", nil
	}
	tl := xMapMap(timelineV2, "timeline")
	if tl == nil {
		return nil, "", nil
	}
	instructions := tl["instructions"]

	collected := make([]xParsedTweet, 0, bookmarkPageSize)
	collectXTweets(instructions, seen, &collected)
	return collected, findXBottomCursor(instructions), nil
}

// mapXItems 把解析出的推文映射成 FavoriteItem。
func mapXItems(collected []xParsedTweet) []plugin.FavoriteItem {
	items := make([]plugin.FavoriteItem, 0, len(collected))
	for _, tweet := range collected {
		rawURL := fmt.Sprintf("https://x.com/i/status/%s", tweet.ID)
		authorURL := ""
		if tweet.ScreenName != "" {
			rawURL = fmt.Sprintf("https://x.com/%s/status/%s", tweet.ScreenName, tweet.ID)
			authorURL = "https://x.com/" + tweet.ScreenName
		}
		author := tweet.AuthorName
		if author == "" {
			author = tweet.ScreenName
		}
		meta, _ := json.Marshal(map[string]string{"tweetId": tweet.ID})
		item := plugin.FavoriteItem{
			ID:        tweet.ID,
			Title:     xTweetTitle(tweet.Text),
			URL:       rawURL,
			Author:    author,
			AuthorURL: authorURL,
			ImageURL:  tweet.CoverURL,
			Summary:   truncateRunes(tweet.Text, 500),
			Meta:      string(meta),
		}
		if tweet.PublishedAt != nil {
			item.PublishedAt = tweet.PublishedAt.Format("2006-01-02T15:04:05Z")
		}
		items = append(items, item)
	}
	return items
}

// RemoveFavorite 取消书签。
func (p *Plugin) RemoveFavorite(ctx context.Context, sourceID string, ref plugin.FavoriteRef) error {
	cookie, ct0, err := p.credentials(ctx, ref.AccountID)
	if err != nil {
		return err
	}
	tweetID := strings.TrimSpace(ref.ItemID)
	if tweetID == "" {
		tweetID = metaTweetID(ref.Meta)
	}
	if tweetID == "" {
		tweetID = tweetIDFromURL(ref.URL)
	}
	if tweetID == "" {
		return plugin.NewFavoriteError(plugin.FavoriteErrorOther, "X 书签条目缺少 tweet id", 0)
	}
	payload := map[string]any{
		"variables": map[string]string{"tweet_id": tweetID},
		"queryId":   xDeleteBookmarkQueryID,
	}
	bodyJSON, _ := json.Marshal(payload)
	endpoint := fmt.Sprintf("https://x.com/i/api/graphql/%s/DeleteBookmark", xDeleteBookmarkQueryID)
	resp, err := p.do(ctx, "POST", endpoint, cookie, ct0, string(bodyJSON))
	if err != nil {
		return err
	}
	switch resp.Status {
	case httpUnauthorized, httpForbidden:
		return classifyXStatus(resp.Status, "X Cookie 未登录或已过期")
	case httpTooManyRequests:
		return classifyXStatus(resp.Status, "X 取消书签被限流")
	}
	if resp.Status < 200 || resp.Status >= 300 {
		return classifyXStatus(resp.Status, fmt.Sprintf("X 取消书签失败: HTTP %d", resp.Status))
	}
	var parsed map[string]any
	_ = json.Unmarshal([]byte(resp.Body), &parsed)
	if errs, ok := parsed["errors"].([]any); ok && len(errs) > 0 {
		msg, _ := json.Marshal(errs)
		return plugin.NewFavoriteError(plugin.FavoriteErrorOther,
			"X 取消书签失败: "+truncateRunes(string(msg), 160), 0)
	}
	return nil
}
