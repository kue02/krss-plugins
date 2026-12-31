package zhihufavorites

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/kue02/krss/sdk/model"
	"github.com/kue02/krss/sdk/plugin"
)

const (
	pluginID      = "zhihufavorites"
	pluginVersion = "0.0.1"
	sourceID      = "zhihu"
)

// HostClient 插件对宿主通道的最小依赖面（*sdk.Host 天然满足）。
type HostClient interface {
	Net(ctx context.Context, req plugin.NetRequest) (plugin.NetResponse, error)
	Credentials(ctx context.Context, site string) (map[string]string, error)
	CredentialsForAccount(ctx context.Context, site, accountID string) (map[string]string, error)
	RSSHubConfig(ctx context.Context) (plugin.RSSHubConfig, error)
}

// Plugin 知乎收藏插件。
type Plugin struct {
	host HostClient
}

// New 构造插件实例。
func New(host HostClient) *Plugin { return &Plugin{host: host} }

var (
	_ plugin.FavoriteSourceProvider         = (*Plugin)(nil)
	_ plugin.FavoriteScopeProvider          = (*Plugin)(nil)
	_ plugin.FavoritePublicAccountProvider  = (*Plugin)(nil)
	_ plugin.FavoriteContentProvider        = (*Plugin)(nil)
)

// Meta 插件元信息。
func (p *Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:              pluginID,
		Name:            "知乎收藏",
		Description:     "拉取知乎收藏夹、赞同与划线；支持取消收藏；可订阅公开用户的收藏夹。",
		Version:         pluginVersion,
		Transport:       plugin.TransportHTTP,
		CredentialSites: []string{zhihuSite},
		Permissions: []string{
			plugin.PermissionNetwork,
			plugin.PermissionSettings,
			plugin.PermissionCredentials,
			plugin.PermissionFavoritesSync,
			plugin.PermissionFavoritesWrite,
		},
		Network: &plugin.NetworkConfig{
			Hosts:          []string{"www.zhihu.com", "api.zhihu.com", "zhuanlan.zhihu.com", "pic1.zhimg.com", "pic.zhimg.com"},
			RequestHeaders: []string{"x-zse-93", "x-zse-96"},
		},
	}
}

// Actions 扫码登录 / 安全验证代理 / 续扫 / 清除 Cookie（见 login.go / login_actions.go / login_verify.go）。
func (p *Plugin) Actions() []plugin.Action {
	return []plugin.Action{loginStartAction{}, loginPollAction{}, loginVerifyAction{}, loginResumeAction{}, cookieClearAction{}}
}

// SettingsSections 无（settings schema 在 plugin.json）。
func (p *Plugin) SettingsSections() []plugin.SettingsSection { return nil }

// EntryProcessors 无。
func (p *Plugin) EntryProcessors() []plugin.EntryProcessor { return nil }

// FetchClassifiers 无。
func (p *Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// FavoriteSources 声明知乎收藏来源（范围分页 + 公开账号）。
func (p *Plugin) FavoriteSources() []plugin.FavoriteSourceDescriptor {
	return []plugin.FavoriteSourceDescriptor{{
		ID:                     sourceID,
		Label:                  "知乎",
		Order:                  20,
		CredentialSite:        zhihuSite,
		LoginSite:              zhihuSite,
		SupportsScopes:         true,
		SupportsPublicAccounts: true,
		CookieHint:             "需要知乎 Cookie（z_c0、d_c0）拉取自己的收藏；公开用户收藏夹可免登录订阅",
	}}
}

// credentials 解析登录 Cookie 与 d_c0（签名用）。
func (p *Plugin) credentials(ctx context.Context, accountID string) (cookie, dc0 string, err error) {
	if p.host != nil {
		values, vErr := p.host.CredentialsForAccount(ctx, zhihuSite, accountID)
		if vErr != nil {
			values = nil
		}
		cookie = strings.TrimSpace(values["cookie"])
		if cookie == "" {
			if fallback, fErr := p.host.Credentials(ctx, zhihuSite); fErr == nil {
				cookie = strings.TrimSpace(fallback["cookie"])
			}
		}
	}
	cookie = normalizeCookie(cookie)
	if cookie == "" {
		return "", "", plugin.NewFavoriteError(plugin.FavoriteErrorLoginRequired, authMessage, 0)
	}
	dc0 = extractCookie(cookie, "d_c0")
	if dc0 == "" {
		return "", "", plugin.NewFavoriteError(plugin.FavoriteErrorLoginRequired,
			"当前保存的 Cookie 缺少 d_c0，无法签名请求，请重新粘贴完整 Cookie 或扫码登录", 0)
	}
	return cookie, dc0, nil
}

// do 经宿主代抓一次知乎请求，带 x-zse-93/96 签名头。
func (p *Plugin) do(ctx context.Context, method, fullURL, cookie, dc0, body string) (plugin.NetResponse, error) {
	headers := map[string]string{
		"accept":     "application/json, text/plain, */*",
		"user-agent": userAgent,
		"referer":    "https://www.zhihu.com/",
		"origin":     "https://www.zhihu.com",
		"x-zse-93":  zhihuZSE93,
		"x-zse-96":  zhihuCreateZSE96(fullURL, dc0),
	}
	if cookie != "" {
		headers["cookie"] = cookie
	}
	if body != "" {
		headers["content-type"] = "application/json"
	}
	if p.host == nil {
		return plugin.NetResponse{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "宿主通道不可用", 0)
	}
	return p.host.Net(ctx, plugin.NetRequest{URL: fullURL, Method: method, Headers: headers, Body: body})
}

// me 读取当前登录账号的 urlToken / memberID。
func (p *Plugin) me(ctx context.Context, cookie, dc0 string) (zhihuMe, error) {
	resp, err := p.do(ctx, "GET", baseURL+"/api/v4/me", cookie, dc0, "")
	if err != nil {
		return zhihuMe{}, err
	}
	if fe := classify(resp.Status, resp.Body); fe != nil {
		return zhihuMe{}, fe
	}
	var me zhihuMe
	if json.Unmarshal([]byte(resp.Body), &me) != nil {
		return zhihuMe{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "解析知乎账号信息失败", 0)
	}
	if strings.TrimSpace(me.URLToken) == "" && me.ID == "" {
		var wrapped struct {
			Data zhihuMe `json:"data"`
		}
		if json.Unmarshal([]byte(resp.Body), &wrapped) == nil {
			me = wrapped.Data
		}
	}
	if strings.TrimSpace(me.URLToken) == "" && me.ID == "" {
		return zhihuMe{}, plugin.NewFavoriteError(plugin.FavoriteErrorLoginRequired, authMessage, 0)
	}
	if me.URLToken == "" {
		me.URLToken = me.ID.String()
	}
	return me, nil
}

// fetchCollections 拉一组收藏夹列表。
func (p *Plugin) fetchCollections(ctx context.Context, cookie, dc0, endpoint string) ([]zhihuCollection, error) {
	resp, err := p.do(ctx, "GET", endpoint, cookie, dc0, "")
	if err != nil {
		return nil, err
	}
	if fe := classify(resp.Status, resp.Body); fe != nil {
		return nil, fe
	}
	var payload struct {
		Data []zhihuCollection `json:"data"`
	}
	if json.Unmarshal([]byte(resp.Body), &payload) != nil {
		return nil, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "解析知乎收藏夹失败", 0)
	}
	return payload.Data, nil
}

// FavoriteScopes 列出自建收藏夹、关注的收藏夹、赞同与划线范围。
func (p *Plugin) FavoriteScopes(ctx context.Context, req plugin.FavoriteScopeRequest) (plugin.FavoriteScopeList, error) {
	cookie, dc0, err := p.credentials(ctx, req.AccountID)
	if err != nil {
		return plugin.FavoriteScopeList{}, err
	}
	me, err := p.me(ctx, cookie, dc0)
	if err != nil {
		return plugin.FavoriteScopeList{}, err
	}
	scopes := make([]plugin.FavoriteScopeDesc, 0, 16)

	owned, err := p.fetchCollections(ctx, cookie, dc0, baseURL+"/api/v4/collections?limit=20")
	if err != nil {
		return plugin.FavoriteScopeList{}, err
	}
	for _, col := range owned {
		meta, _ := json.Marshal(map[string]string{"kind": "collection", "collectionId": col.ID.String()})
		scopes = append(scopes, plugin.FavoriteScopeDesc{
			ScopeKey: col.ID.String(),
			Kind:     model.FavoriteScopeKindZhihuCollection,
			Title:    col.Title,
			Total:    col.ItemCount,
			HasMore:  true,
			Meta:     string(meta),
		})
	}

	followed, err := p.fetchCollections(ctx, cookie, dc0,
		fmt.Sprintf(baseURL+"/api/v4/members/%s/following-favlists?limit=20", url.PathEscape(me.URLToken)))
	if err == nil {
		for _, col := range followed {
			meta, _ := json.Marshal(map[string]string{"kind": "collection", "collectionId": col.ID.String(), "followed": "true"})
			scopes = append(scopes, plugin.FavoriteScopeDesc{
				ScopeKey: "followed:" + col.ID.String(),
				Kind:     model.FavoriteScopeKindZhihuCollection,
				Title:    col.Title,
				Total:    col.ItemCount,
				HasMore:  true,
				Meta:     string(meta),
			})
		}
	}

	// 赞同与划线是固定范围。
	scopes = append(scopes,
		plugin.FavoriteScopeDesc{
			ScopeKey: "voted", Kind: model.FavoriteScopeKindZhihuVoted, Title: "赞同",
			HasMore: true, Meta: `{"kind":"voted"}`,
		},
		plugin.FavoriteScopeDesc{
			ScopeKey: "segments", Kind: model.FavoriteScopeKindZhihuSegments, Title: "划线",
			HasMore: true, Meta: `{"kind":"segments"}`,
		},
	)

	return plugin.FavoriteScopeList{Scopes: scopes, Complete: true}, nil
}

// zhihuScopeMeta 范围元信息。
type zhihuScopeMeta struct {
	Kind         string `json:"kind"`
	CollectionID string `json:"collectionId"`
	Followed     bool   `json:"followed"`
}

// PullFavoriteScope 拉某个范围一页。
func (p *Plugin) PullFavoriteScope(ctx context.Context, req plugin.FavoriteScopePullRequest) (plugin.FavoriteScopePage, error) {
	cookie, dc0, err := p.credentials(ctx, req.AccountID)
	if err != nil {
		return plugin.FavoriteScopePage{}, err
	}
	var meta zhihuScopeMeta
	if strings.TrimSpace(req.Meta) != "" {
		_ = json.Unmarshal([]byte(req.Meta), &meta)
	}
	switch meta.Kind {
	case "voted":
		return p.fetchVotedPage(ctx, cookie, dc0, req.Cursor)
	case "segments":
		return p.fetchSegmentsPage(ctx, cookie, dc0, req.Cursor)
	default:
		return p.fetchCollectionPage(ctx, cookie, dc0, meta, req.Cursor)
	}
}

// zhihuCollectionItem 收藏夹里的单条。
type zhihuCollectionItem struct {
	ID          flexibleID    `json:"id"`
	Content     zhihuContent  `json:"content"`
	CreatedTime int64        `json:"created_time"`
}

func offsetFromCursor(cursor string) int {
	if n, err := strconv.Atoi(strings.TrimSpace(cursor)); err == nil && n >= 0 {
		return n
	}
	return 0
}

// fetchCollectionPage 拉某收藏夹一页。
func (p *Plugin) fetchCollectionPage(ctx context.Context, cookie, dc0 string, meta zhihuScopeMeta, cursor string) (plugin.FavoriteScopePage, error) {
	offset := offsetFromCursor(cursor)
	endpoint := fmt.Sprintf(baseURL+"/api/v4/collections/%s/items?limit=%d&offset=%s",
		url.PathEscape(meta.CollectionID), pageSize, strconv.Itoa(offset))
	resp, err := p.do(ctx, "GET", endpoint, cookie, dc0, "")
	if err != nil {
		return plugin.FavoriteScopePage{}, err
	}
	if fe := classify(resp.Status, resp.Body); fe != nil {
		return plugin.FavoriteScopePage{}, fe
	}
	var payload struct {
		Data   []zhihuCollectionItem `json:"data"`
		Paging zhihuPaging           `json:"paging"`
	}
	if json.Unmarshal([]byte(resp.Body), &payload) != nil {
		return plugin.FavoriteScopePage{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "解析收藏夹条目失败", 0)
	}
	items := make([]plugin.FavoriteItem, 0, len(payload.Data))
	for _, item := range payload.Data {
		items = append(items, contentToItem(item.Content, meta.CollectionID, "collection"))
	}
	out := plugin.FavoriteScopePage{Items: items, HasMore: !payload.Paging.IsEnd}
	if out.HasMore {
		out.NextCursor = strconv.Itoa(offset + len(items))
	}
	return out, nil
}

// zhihuActivityResponse 赞同动态响应。
type zhihuActivityResponse struct {
	Data    []zhihuActivity `json:"data"`
	Paging  zhihuPaging     `json:"paging"`
}

// fetchVotedPage 拉赞同动态一页（游标为下一页完整 URL）。
func (p *Plugin) fetchVotedPage(ctx context.Context, cookie, dc0, cursor string) (plugin.FavoriteScopePage, error) {
	me, err := p.me(ctx, cookie, dc0)
	if err != nil {
		return plugin.FavoriteScopePage{}, err
	}
	endpoint := strings.TrimSpace(cursor)
	if endpoint == "" {
		endpoint = fmt.Sprintf(baseURL+"/api/v3/moments/%s/activities?limit=%d&desktop=true",
			url.PathEscape(me.URLToken), pageSize)
	}
	resp, err := p.do(ctx, "GET", endpoint, cookie, dc0, "")
	if err != nil {
		return plugin.FavoriteScopePage{}, err
	}
	if fe := classify(resp.Status, resp.Body); fe != nil {
		return plugin.FavoriteScopePage{}, fe
	}
	var payload zhihuActivityResponse
	if json.Unmarshal([]byte(resp.Body), &payload) != nil {
		return plugin.FavoriteScopePage{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "解析赞同动态失败", 0)
	}
	items := make([]plugin.FavoriteItem, 0, len(payload.Data))
	for _, act := range payload.Data {
		content, ok := zhihuVoteUpContent(act)
		if !ok {
			continue
		}
		item := contentToItem(content, votedFolder(content.Type), "vote")
		if act.CreatedTime > 0 {
			item.PublishedAt = time.Unix(act.CreatedTime, 0).UTC().Format("2006-01-02T15:04:05Z")
		}
		items = append(items, item)
	}
	out := plugin.FavoriteScopePage{Items: items, HasMore: !payload.Paging.IsEnd && len(payload.Data) > 0}
	if out.HasMore {
		out.NextCursor = zhihuNextScopeCursor(baseURL, endpoint, payload.Paging.Next, pageSize)
	}
	return out, nil
}

// fetchSegmentsPage 拉划线一页。
func (p *Plugin) fetchSegmentsPage(ctx context.Context, cookie, dc0, cursor string) (plugin.FavoriteScopePage, error) {
	me, err := p.me(ctx, cookie, dc0)
	if err != nil {
		return plugin.FavoriteScopePage{}, err
	}
	offset := offsetFromCursor(cursor)
	endpoint := fmt.Sprintf(baseURL+"/api/v4/members/%s/segments?limit=%d&offset=%s",
		url.PathEscape(me.URLToken), pageSize, strconv.Itoa(offset))
	resp, err := p.do(ctx, "GET", endpoint, cookie, dc0, "")
	if err != nil {
		return plugin.FavoriteScopePage{}, err
	}
	if fe := classify(resp.Status, resp.Body); fe != nil {
		return plugin.FavoriteScopePage{}, fe
	}
	var payload struct {
		Data []zhihuSegment `json:"data"`
	}
	if json.Unmarshal([]byte(resp.Body), &payload) != nil {
		return plugin.FavoriteScopePage{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "解析划线失败", 0)
	}
	items := make([]plugin.FavoriteItem, 0, len(payload.Data))
	for _, seg := range payload.Data {
		excerpt := stripZhihuExcerpt(seg.Content)
		item := plugin.FavoriteItem{
			ID:      seg.ID.String(),
			Title:   excerpt,
			URL:     "https://www.zhihu.com/",
			Summary: excerpt,
			FeedTitle: "划线",
		}
		items = append(items, item)
	}
	out := plugin.FavoriteScopePage{Items: items, HasMore: len(items) == pageSize}
	if out.HasMore {
		out.NextCursor = strconv.Itoa(offset + len(items))
	}
	return out, nil
}

// PullFavorites 平铺兜底：拉第一个自建收藏夹第一页。
func (p *Plugin) PullFavorites(ctx context.Context, req plugin.FavoritePullRequest) (plugin.FavoriteList, error) {
	cookie, dc0, err := p.credentials(ctx, req.AccountID)
	if err != nil {
		return plugin.FavoriteList{}, err
	}
	owned, err := p.fetchCollections(ctx, cookie, dc0, baseURL+"/api/v4/collections?limit=20")
	if err != nil {
		return plugin.FavoriteList{}, err
	}
	if len(owned) == 0 {
		return plugin.FavoriteList{Items: []plugin.FavoriteItem{}, Done: true}, nil
	}
	page, err := p.fetchCollectionPage(ctx, cookie, dc0, zhihuScopeMeta{Kind: "collection", CollectionID: owned[0].ID.String()}, "")
	if err != nil {
		return plugin.FavoriteList{}, err
	}
	return plugin.FavoriteList{Items: page.Items, NextCursor: page.NextCursor, Done: !page.HasMore}, nil
}

// removeMeta 入库 source_meta。
type removeMeta struct {
	Origin       string `json:"origin"`
	ContentType  string `json:"contentType"`
	ContentID    string `json:"contentId"`
	CollectionID string `json:"collectionId"`
	Followed     bool   `json:"followed"`
}

// RemoveFavorite 取消收藏 / 取消赞同。
func (p *Plugin) RemoveFavorite(ctx context.Context, _ string, ref plugin.FavoriteRef) error {
	cookie, dc0, err := p.credentials(ctx, ref.AccountID)
	if err != nil {
		return err
	}
	var meta removeMeta
	if strings.TrimSpace(ref.Meta) != "" {
		_ = json.Unmarshal([]byte(ref.Meta), &meta)
	}
	if meta.ContentID == "" {
		return plugin.NewFavoriteError(plugin.FavoriteErrorOther, "知乎收藏条目缺少内容信息，无法取消收藏", 0)
	}
	switch meta.Origin {
	case "vote":
		return p.removeVoted(ctx, cookie, dc0, meta)
	case "segment":
		return plugin.NewFavoriteError(plugin.FavoriteErrorOther, "知乎划线暂不支持在 Krss 取消，请前往知乎操作", 0)
	case "collection":
		if meta.Followed {
			return plugin.NewFavoriteError(plugin.FavoriteErrorOther, "关注的收藏夹内容暂不支持在 Krss 取消，请前往知乎操作", 0)
		}
		if meta.CollectionID == "" {
			return plugin.NewFavoriteError(plugin.FavoriteErrorOther, "知乎收藏条目缺少收藏夹信息，无法取消收藏", 0)
		}
		endpoint := fmt.Sprintf(baseURL+"/api/v4/collections/%s/items/%s",
			url.PathEscape(meta.CollectionID), url.PathEscape(meta.ContentID))
		resp, err := p.do(ctx, "DELETE", endpoint, cookie, dc0, "")
		if err != nil {
			return err
		}
		if resp.Status == 404 {
			return nil // 平台侧已不存在，视为成功
		}
		if fe := classify(resp.Status, resp.Body); fe != nil {
			return fe
		}
		return nil
	default:
		return plugin.NewFavoriteError(plugin.FavoriteErrorOther, "不支持取消该知乎条目的收藏", 0)
	}
}

// removeVoted 取消赞同。
func (p *Plugin) removeVoted(ctx context.Context, cookie, dc0 string, meta removeMeta) error {
	var resource string
	switch strings.ToLower(meta.ContentType) {
	case "answer":
		resource = "answers"
	case "article":
		resource = "articles"
	case "pin":
		resource = "pins"
	case "zvideo":
		resource = "zvideos"
	default:
		return plugin.NewFavoriteError(plugin.FavoriteErrorOther, "不支持取消该知乎赞同内容的收藏", 0)
	}
	endpoint := fmt.Sprintf(baseURL+"/api/v4/%s/%s/voters", resource, url.PathEscape(meta.ContentID))
	resp, err := p.do(ctx, "POST", endpoint, cookie, dc0, `{"vote":0}`)
	if err != nil {
		return err
	}
	if resp.Status == 404 {
		return nil
	}
	if fe := classify(resp.Status, resp.Body); fe != nil {
		return fe
	}
	return nil
}

// --- 公开用户 / 收藏夹（RSSHub 路由 + 直连） ---

const (
	zhihuRouteActivities = "/zhihu/people/activities/"
	zhihuRouteCollection = "/zhihu/collection/"
)

var memberTokenPattern = regexp.MustCompile(`people/([A-Za-z0-9_-]+)`)
var collectionPattern = regexp.MustCompile(`collection/([0-9]+)`)

// parseZhihuPublicInput 解析主页链接 / 收藏夹链接 / RSSHub 路由 / 裸标识，返回身份与路由。
func parseZhihuPublicInput(raw string) (identity, route string, ok bool) {
	raw = strings.TrimSpace(raw)
	switch {
	case strings.HasPrefix(raw, zhihuRouteActivities):
		identity = strings.Trim(strings.TrimPrefix(raw, zhihuRouteActivities), "/")
		return identity, zhihuRouteActivities + identity, identity != ""
	case strings.HasPrefix(raw, zhihuRouteCollection):
		identity = strings.Trim(strings.TrimPrefix(raw, zhihuRouteCollection), "/")
		return identity, zhihuRouteCollection + identity, identity != ""
	}
	if m := collectionPattern.FindStringSubmatch(raw); len(m) == 2 {
		return m[1], zhihuRouteCollection + m[1], true
	}
	if m := memberTokenPattern.FindStringSubmatch(raw); len(m) == 2 {
		return m[1], zhihuRouteActivities + m[1], true
	}
	raw = strings.Trim(raw, "/")
	if raw == "" {
		return "", "", false
	}
	if isDigits(raw) {
		return raw, zhihuRouteCollection + raw, true
	}
	return raw, zhihuRouteActivities + raw, true
}

// ParseFavoritePublicAccount 解析知乎主页 / 收藏夹链接或标识。
func (p *Plugin) ParseFavoritePublicAccount(_ context.Context, _ string, input, label string) (plugin.FavoritePublicAccountSpec, error) {
	identity, route, ok := parseZhihuPublicInput(input)
	if !ok {
		return plugin.FavoritePublicAccountSpec{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "不是合法的知乎主页链接 / 收藏夹标识", 0)
	}
	display := strings.TrimSpace(label)
	if display == "" {
		display = "@" + identity
	}
	return plugin.FavoritePublicAccountSpec{
		ID:     "zhihu:" + identity,
		Source: sourceID,
		Input:  strings.TrimSpace(input),
		Label:  display,
		Name:   display,
		UID:    identity,
		Routes: []string{route},
	}, nil
}

// RefreshFavoritePublicAccount 拉取公开用户昵称 / 头像（活动流路由可用 members 接口）。
func (p *Plugin) RefreshFavoritePublicAccount(ctx context.Context, _ string, account plugin.FavoritePublicAccountSpec) (plugin.FavoritePublicAccountSpec, error) {
	token := strings.TrimSpace(account.UID)
	if token == "" {
		token = strings.Trim(account.Input, "/")
	}
	if !strings.HasPrefix(account.Routes[0], zhihuRouteActivities) {
		return account, nil // 收藏夹路由无对应用户资料接口
	}
	endpoint := baseURL + "/api/v4/members/" + url.PathEscape(token)
	resp, err := p.do(ctx, "GET", endpoint, "", "", "")
	if err != nil {
		return account, nil // 资料刷新失败不阻塞
	}
	if fe := classify(resp.Status, resp.Body); fe != nil {
		return account, nil
	}
	var payload struct {
		Name      string `json:"name"`
		AvatarURL string `json:"avatar_url"`
	}
	if json.Unmarshal([]byte(resp.Body), &payload) == nil {
		if name := strings.TrimSpace(payload.Name); name != "" {
			account.Name = name
		}
		account.Avatar = payload.AvatarURL
	}
	return account, nil
}

// FetchFavoritePublicAccount 按路由拉取：收藏夹直连合并后回退 RSSHub；活动流走 RSSHub feed。
func (p *Plugin) FetchFavoritePublicAccount(ctx context.Context, _ string, account plugin.FavoritePublicAccountSpec) (plugin.FavoriteList, error) {
	identity := strings.TrimSpace(account.UID)
	if identity == "" {
		identity = strings.Trim(account.Input, "/")
	}
	route := account.Routes[0]
	if strings.HasPrefix(route, zhihuRouteCollection) {
		if items, directErr := p.fetchPublicCollections(ctx, identity); directErr == nil {
			return items, nil
		}
	}
	// 活动流 / 收藏夹直连失败：回退 RSSHub feed。
	return p.fetchPublicRSSHub(ctx, account, route)
}

// fetchPublicCollections 直连拉取公开用户收藏夹并合并条目。
func (p *Plugin) fetchPublicCollections(ctx context.Context, identity string) (plugin.FavoriteList, error) {
	endpoint := baseURL + "/api/v4/people/" + url.PathEscape(identity) + "/collections?limit=20"
	resp, err := p.do(ctx, "GET", endpoint, "", "", "")
	if err != nil {
		return plugin.FavoriteList{}, err
	}
	if fe := classify(resp.Status, resp.Body); fe != nil {
		return plugin.FavoriteList{}, fe
	}
	var payload struct {
		Data []zhihuCollection `json:"data"`
	}
	if json.Unmarshal([]byte(resp.Body), &payload) != nil {
		return plugin.FavoriteList{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "解析公开收藏夹失败", 0)
	}
	items := make([]plugin.FavoriteItem, 0, pageSize)
	for _, col := range payload.Data {
		page, err := p.fetchCollectionPage(ctx, "", "", zhihuScopeMeta{Kind: "collection", CollectionID: col.ID.String()}, "")
		if err != nil {
			continue
		}
		items = append(items, page.Items...)
		if len(items) >= pageSize {
			break
		}
	}
	return plugin.FavoriteList{Items: items, Done: true}, nil
}

// fetchPublicRSSHub 回退 RSSHub 路由解析 feed。
func (p *Plugin) fetchPublicRSSHub(ctx context.Context, account plugin.FavoritePublicAccountSpec, route string) (plugin.FavoriteList, error) {
	cfg, err := p.host.RSSHubConfig(ctx)
	if err != nil {
		return plugin.FavoriteList{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "读取 RSSHub 配置失败: "+err.Error(), 0)
	}
	feed, err := fetchRSSHubFeed(ctx, p.host, cfg.BaseURL, cfg.AccessKey, route)
	if err != nil {
		return plugin.FavoriteList{}, err
	}
	activities := strings.HasPrefix(route, zhihuRouteActivities)
	items := make([]plugin.FavoriteItem, 0, len(feed.Items))
	for _, entry := range feed.Items {
		item, ok := rssEntryToItem(sourceID, route, entry)
		if !ok {
			continue
		}
		if activities {
			actor, action, activityTitle, parsed := parseZhihuActivityTitle(entry.Title)
			if !parsed {
				continue
			}
			folder, supported := zhihuActivityFolder(action)
			if !supported {
				continue
			}
			// 动态流里的问题/专栏等没有可收藏正文，跳过。
			if zhihuContentAPIPath(item.URL) == "" {
				continue
			}
			item.Title = activityTitle
			if strings.TrimSpace(item.Author) == "" {
				item.Author = actor
			}
			item.FeedTitle = folder
		} else {
			item.FeedTitle = "公开收藏夹"
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		return plugin.FavoriteList{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "RSSHub 未返回可用的知乎内容", 0)
	}
	return plugin.FavoriteList{Items: items, Done: true, Warnings: []string{"直连公开接口失败，已回退 RSSHub 路由 " + route}}, nil
}

// ResolveFavoriteContent 正文解析：条目自带 Content 之外，兜底按 v4 内容接口拉取 HTML。
func (p *Plugin) ResolveFavoriteContent(ctx context.Context, req plugin.FavoriteContentRequest) (plugin.FavoriteContent, error) {
	apiPath := zhihuContentAPIPath(req.URL)
	if apiPath == "" {
		return plugin.FavoriteContent{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther,
			"这条知乎内容暂不支持自动加载正文，请稍后重试或前往原站查看", 0)
	}
	cookie, dc0, err := p.credentials(ctx, req.AccountID)
	if err != nil {
		return plugin.FavoriteContent{}, err
	}
	endpoint := baseURL + apiPath + "?include=content,content_html,excerpt"
	resp, err := p.do(ctx, "GET", endpoint, cookie, dc0, "")
	if err != nil {
		return plugin.FavoriteContent{}, err
	}
	if fe := classify(resp.Status, resp.Body); fe != nil {
		return plugin.FavoriteContent{}, fe
	}
	var body struct {
		Content     string `json:"content"`
		ContentHTML string `json:"content_html"`
	}
	if json.Unmarshal([]byte(resp.Body), &body) != nil {
		return plugin.FavoriteContent{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "知乎正文接口返回格式无法解析", 0)
	}
	content := strings.TrimSpace(body.Content)
	if content == "" {
		content = strings.TrimSpace(body.ContentHTML)
	}
	if content == "" || looksLikeStructuredJSONContent(content) {
		return plugin.FavoriteContent{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "知乎接口未返回正文，请检查登录状态或稍后重试", 0)
	}
	return plugin.FavoriteContent{Content: content}, nil
}
