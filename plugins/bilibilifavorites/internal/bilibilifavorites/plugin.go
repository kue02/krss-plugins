package bilibilifavorites

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kue02/krss/sdk/model"
	"github.com/kue02/krss/sdk/plugin"
)

const (
	pluginID      = "bilibilifavorites"
	pluginVersion = "0.0.1"
	sourceID      = "bilibili"
)

// HostClient 插件对宿主通道的最小依赖面（*sdk.Host 天然满足）。
type HostClient interface {
	Net(ctx context.Context, req plugin.NetRequest) (plugin.NetResponse, error)
	Credentials(ctx context.Context, site string) (map[string]string, error)
	CredentialsForAccount(ctx context.Context, site, accountID string) (map[string]string, error)
	RSSHubConfig(ctx context.Context) (plugin.RSSHubConfig, error)
}

// Plugin B 站收藏插件。
type Plugin struct {
	host HostClient

	mu          sync.Mutex
	cachedKey   string
	keyExpires  time.Time
}

// New 构造插件实例。
func New(host HostClient) *Plugin { return &Plugin{host: host} }

var (
	_ plugin.FavoriteSourceProvider        = (*Plugin)(nil)
	_ plugin.FavoriteScopeProvider         = (*Plugin)(nil)
	_ plugin.FavoritePublicAccountProvider = (*Plugin)(nil)
)

// Meta 插件元信息。
func (p *Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:              pluginID,
		Name:            "B站收藏",
		Description:     "拉取 B 站收藏夹（自建 / 收藏的收藏夹 / 合集），支持取消收藏；可订阅公开 UP 主收藏夹。",
		Version:         pluginVersion,
		Transport:       plugin.TransportHTTP,
		CredentialSites: []string{credentialSite},
		Permissions: []string{
			plugin.PermissionNetwork,
			plugin.PermissionSettings,
			plugin.PermissionCredentials,
			plugin.PermissionFavoritesSync,
			plugin.PermissionFavoritesWrite,
		},
		Network: &plugin.NetworkConfig{
			Hosts: []string{"api.bilibili.com", "www.bilibili.com", "space.bilibili.com", "i0.hdslb.com"},
		},
	}
}

// Actions 扫码登录 / 清除 Cookie（见 login.go / login_actions.go）。
func (p *Plugin) Actions() []plugin.Action {
	return []plugin.Action{loginStartAction{}, loginPollAction{}, cookieClearAction{}}
}

// SettingsSections 无（settings schema 在 plugin.json）。
func (p *Plugin) SettingsSections() []plugin.SettingsSection { return nil }

// EntryProcessors 无。
func (p *Plugin) EntryProcessors() []plugin.EntryProcessor { return nil }

// FetchClassifiers 无。
func (p *Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// FavoriteSources 声明 B 站收藏来源（支持范围分页与公开账号）。
func (p *Plugin) FavoriteSources() []plugin.FavoriteSourceDescriptor {
	return []plugin.FavoriteSourceDescriptor{{
		ID:                     sourceID,
		Label:                  "B站收藏",
		Order:                  10,
		CredentialSite:         credentialSite,
		SupportsScopes:         true,
		SupportsPublicAccounts: true,
		CookieHint:             "需要 B 站 Cookie（SESSDATA）拉取自己的收藏夹；公开 UP 主收藏夹可免登录订阅",
	}}
}

// cookie 解析登录 Cookie；允许空串（公开账号匿名拉取用）。
func (p *Plugin) cookie(ctx context.Context, accountID string) (string, error) {
	if p.host == nil {
		return "", nil
	}
	values, err := p.host.CredentialsForAccount(ctx, credentialSite, accountID)
	if err != nil {
		values = nil
	}
	cookie := strings.TrimSpace(values["cookie"])
	if cookie == "" {
		if fallback, err := p.host.Credentials(ctx, credentialSite); err == nil {
			cookie = strings.TrimSpace(fallback["cookie"])
		}
	}
	return normalizeCookie(cookie), nil
}

// requireCookie 要求登录态。
func (p *Plugin) requireCookie(ctx context.Context, accountID string) (string, error) {
	cookie, err := p.cookie(ctx, accountID)
	if err != nil {
		return "", err
	}
	if extractCookie(cookie, "SESSDATA") == "" {
		return "", plugin.NewFavoriteError(plugin.FavoriteErrorLoginRequired,
			"需要 B 站 Cookie（含 SESSDATA）拉取自己的收藏夹", 0)
	}
	return cookie, nil
}

// do 经宿主代抓一次 B 站请求。
func (p *Plugin) do(ctx context.Context, method, endpoint, cookie, body string) (plugin.NetResponse, error) {
	headers := map[string]string{
		"accept":     "application/json, text/plain, */*",
		"user-agent": userAgent,
		"referer":    "https://www.bilibili.com/",
	}
	if cookie != "" {
		headers["cookie"] = cookie
	}
	if body != "" {
		headers["content-type"] = "application/x-www-form-urlencoded"
	}
	if p.host == nil {
		return plugin.NetResponse{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "宿主通道不可用", 0)
	}
	return p.host.Net(ctx, plugin.NetRequest{URL: apiBase + endpoint, Method: method, Headers: headers, Body: body})
}

// wbiKey 取（并缓存）WBI mixinKey，从 /x/web-interface/nav 下发。
func (p *Plugin) wbiKey(ctx context.Context, cookie string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cachedKey != "" && time.Now().Before(p.keyExpires) {
		return p.cachedKey, nil
	}
	resp, err := p.do(ctx, "GET", "/x/web-interface/nav", cookie, "")
	if err != nil {
		return "", err
	}
	var nav struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			WbiImg struct {
				ImgURL string `json:"img_url"`
				SubURL string `json:"sub_url"`
			} `json:"wbi_img"`
		} `json:"data"`
	}
	if json.Unmarshal([]byte(resp.Body), &nav) == nil && nav.Code == 0 {
		p.cachedKey = mixinKey(nav.Data.WbiImg.ImgURL, nav.Data.WbiImg.SubURL)
		p.keyExpires = time.Now().Add(time.Hour)
		return p.cachedKey, nil
	}
	// nav 取不到时退回空 key（部分匿名接口不带签名也能访问）。
	return "", nil
}

// decode 解包 B 站响应并做 code 归类。
func decode(resp plugin.NetResponse) (json.RawMessage, *plugin.FavoriteError) {
	if fe := bilibiliStatusError(resp.Status); fe != nil {
		return nil, fe
	}
	var env biliEnvelope
	if err := json.Unmarshal([]byte(resp.Body), &env); err != nil {
		return nil, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "解析 B 站响应失败: "+err.Error(), 0)
	}
	if fe := biliError(env.Code, env.Message); fe != nil {
		return nil, fe
	}
	return env.Data, nil
}

// --- 收藏夹列表（Scope） ---

// biliScopeMeta 收藏夹范围元信息。
type biliScopeMeta struct {
	Kind        string `json:"kind"`
	FolderID    int64  `json:"folderId"`
	SeasonID    int64  `json:"seasonId"`
	Mid         int64  `json:"mid"`
	FolderTitle string `json:"folderTitle"`
}

// FavoriteScopes 列出自建收藏夹、收藏的收藏夹与订阅合集。
func (p *Plugin) FavoriteScopes(ctx context.Context, req plugin.FavoriteScopeRequest) (plugin.FavoriteScopeList, error) {
	cookie, err := p.requireCookie(ctx, req.AccountID)
	if err != nil {
		return plugin.FavoriteScopeList{}, err
	}
	key, _ := p.wbiKey(ctx, cookie)
	scopes := make([]plugin.FavoriteScopeDesc, 0, 16)

	// 自建收藏夹。
	created, cerr := p.fetchOwnedFolders(ctx, cookie, key)
	if cerr != nil {
		return plugin.FavoriteScopeList{}, cerr
	}
	for _, folder := range created {
		meta, _ := json.Marshal(biliScopeMeta{Kind: "owned", FolderID: folder.ID, FolderTitle: folder.Title})
		scopes = append(scopes, plugin.FavoriteScopeDesc{
			ScopeKey: strconv.FormatInt(folder.ID, 10),
			Kind:     model.FavoriteScopeKindBilibiliFolder,
			Folder:   folder.Title,
			Title:    folder.Title,
			Total:    folder.MediaCount,
			HasMore:  true,
			Meta:     string(meta),
		})
	}

	// 收藏的收藏夹 / 合集。
	collected, cErr := p.fetchCollected(ctx, cookie, key)
	if cErr != nil {
		return plugin.FavoriteScopeList{}, cErr
	}
	for _, entry := range collected {
		if entry.Type == 21 {
			meta, _ := json.Marshal(biliScopeMeta{Kind: "season", SeasonID: entry.ID, Mid: entry.Mid, FolderTitle: entry.Title})
			scopes = append(scopes, plugin.FavoriteScopeDesc{
				ScopeKey: "season:" + strconv.FormatInt(entry.ID, 10),
				Kind:     model.FavoriteScopeKindBilibiliSeason,
				Folder:   entry.Upper.Name,
				Title:    entry.Title,
				Total:    entry.MediaCount,
				HasMore:  true,
				Meta:     string(meta),
			})
			continue
		}
		meta, _ := json.Marshal(biliScopeMeta{Kind: "collected_folder", FolderID: entry.ID, FolderTitle: entry.Title})
		scopes = append(scopes, plugin.FavoriteScopeDesc{
			ScopeKey: "collected:" + strconv.FormatInt(entry.ID, 10),
			Kind:     model.FavoriteScopeKindBilibiliFolder,
			Folder:   entry.Upper.Name,
			Title:    entry.Title,
			Total:    entry.MediaCount,
			HasMore:  true,
			Meta:     string(meta),
		})
	}

	return plugin.FavoriteScopeList{Scopes: scopes, Complete: true}, nil
}

func (p *Plugin) fetchOwnedFolders(ctx context.Context, cookie, key string) ([]biliFolder, error) {
	params := map[string]string{"up_mid": "0", "platform": "web"}
	endpoint := "/x/v3/fav/folder/created/list-all?" + signQuery(params, key)
	resp, err := p.do(ctx, "GET", endpoint, cookie, "")
	if err != nil {
		return nil, err
	}
	data, fe := decode(resp)
	if fe != nil {
		return nil, fe
	}
	var payload struct {
		List []biliFolder `json:"list"`
	}
	if json.Unmarshal(data, &payload) != nil {
		return nil, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "解析自建收藏夹失败", 0)
	}
	return payload.List, nil
}

func (p *Plugin) fetchCollected(ctx context.Context, cookie, key string) ([]biliCollected, error) {
	params := map[string]string{"platform": "web", "pn": "1", "ps": "20"}
	endpoint := "/x/v3/fav/folder/collected/list?" + signQuery(params, key)
	resp, err := p.do(ctx, "GET", endpoint, cookie, "")
	if err != nil {
		return nil, err
	}
	data, fe := decode(resp)
	if fe != nil {
		return nil, fe
	}
	var payload struct {
		List []biliCollected `json:"list"`
	}
	if json.Unmarshal(data, &payload) != nil {
		return nil, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "解析收藏的收藏夹失败", 0)
	}
	return payload.List, nil
}

// PullFavoriteScope 拉某个收藏夹 / 合集的一页。
func (p *Plugin) PullFavoriteScope(ctx context.Context, req plugin.FavoriteScopePullRequest) (plugin.FavoriteScopePage, error) {
	cookie, err := p.requireCookie(ctx, req.AccountID)
	if err != nil {
		return plugin.FavoriteScopePage{}, err
	}
	var meta biliScopeMeta
	if strings.TrimSpace(req.Meta) != "" {
		_ = json.Unmarshal([]byte(req.Meta), &meta)
	}
	page := 1
	if n, perr := strconv.Atoi(strings.TrimSpace(req.Cursor)); perr == nil && n > 0 {
		page = n
	}
	if meta.Kind == "season" || strings.HasPrefix(req.ScopeKey, "season:") {
		return p.fetchSeasonPage(ctx, cookie, meta, page)
	}
	return p.fetchFolderPage(ctx, cookie, meta, page)
}

// fetchFolderPage 拉自建 / 收藏收藏夹一页媒体。
func (p *Plugin) fetchFolderPage(ctx context.Context, cookie string, meta biliScopeMeta, page int) (plugin.FavoriteScopePage, error) {
	key, _ := p.wbiKey(ctx, cookie)
	params := map[string]string{
		"media_id": strconv.FormatInt(meta.FolderID, 10),
		"pn":       strconv.Itoa(page),
		"ps":       strconv.Itoa(pageSize),
		"platform": "web",
		"order":    "mtime",
		"type":     "0",
		"tid":      "0",
	}
	endpoint := "/x/v3/fav/resource/list?" + signQuery(params, key)
	resp, err := p.do(ctx, "GET", endpoint, cookie, "")
	if err != nil {
		return plugin.FavoriteScopePage{}, err
	}
	data, fe := decode(resp)
	if fe != nil {
		return plugin.FavoriteScopePage{}, fe
	}
	var payload struct {
		Info struct {
			Title string `json:"title"`
		} `json:"info"`
		Medias  []biliMedia `json:"medias"`
		HasMore bool        `json:"has_more"`
		Count   int         `json:"count"`
	}
	if json.Unmarshal(data, &payload) != nil {
		return plugin.FavoriteScopePage{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "解析收藏夹条目失败", 0)
	}
	kind := meta.Kind
	if kind == "" {
		kind = "owned"
	}
	items := make([]plugin.FavoriteItem, 0, len(payload.Medias))
	for _, media := range payload.Medias {
		if media.Type == 21 {
			continue // 合集条目作为独立范围，不在收藏夹页展开（SDK 无 Children 通道）
		}
		items = append(items, mediaToItem(meta.FolderID, payload.Info.Title, kind, media))
	}
	out := plugin.FavoriteScopePage{
		Items:   items,
		HasMore: payload.HasMore && len(payload.Medias) > 0,
		Total:   payload.Count,
		Folder:  payload.Info.Title,
		Title:   payload.Info.Title,
	}
	if out.HasMore {
		out.NextCursor = strconv.Itoa(page + 1)
	}
	return out, nil
}

// fetchSeasonPage 拉订阅合集一页视频（seasons_archives_list）。
func (p *Plugin) fetchSeasonPage(ctx context.Context, cookie string, meta biliScopeMeta, page int) (plugin.FavoriteScopePage, error) {
	key, _ := p.wbiKey(ctx, cookie)
	params := map[string]string{
		"mid":          strconv.FormatInt(meta.Mid, 10),
		"season_id":   strconv.FormatInt(meta.SeasonID, 10),
		"sort_reverse": "false",
		"page_num":    strconv.Itoa(page),
		"page_size":   "30",
	}
	endpoint := "/x/polymer/web-space/seasons_archives_list?" + signQuery(params, key)
	resp, err := p.do(ctx, "GET", endpoint, cookie, "")
	if err != nil {
		return plugin.FavoriteScopePage{}, err
	}
	data, fe := decode(resp)
	if fe != nil {
		return plugin.FavoriteScopePage{}, fe
	}
	var payload struct {
		Archives []biliMedia `json:"archives"`
		HasMore  bool        `json:"has_more"`
	}
	if json.Unmarshal(data, &payload) != nil {
		return plugin.FavoriteScopePage{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "解析合集条目失败", 0)
	}
	items := make([]plugin.FavoriteItem, 0, len(payload.Archives))
	for _, media := range payload.Archives {
		items = append(items, mediaToItem(meta.SeasonID, meta.FolderTitle, "season", media))
	}
	out := plugin.FavoriteScopePage{Items: items, HasMore: payload.HasMore, Folder: meta.FolderTitle, Title: meta.FolderTitle}
	if payload.HasMore {
		out.NextCursor = strconv.Itoa(page + 1)
	}
	return out, nil
}

// PullFavorites 平铺兜底：拉自建收藏夹第一页（宿主未启用范围分页时调用）。
func (p *Plugin) PullFavorites(ctx context.Context, req plugin.FavoritePullRequest) (plugin.FavoriteList, error) {
	cookie, err := p.requireCookie(ctx, req.AccountID)
	if err != nil {
		return plugin.FavoriteList{}, err
	}
	folders, err := p.fetchOwnedFolders(ctx, cookie, "")
	if err != nil {
		return plugin.FavoriteList{}, err
	}
	if len(folders) == 0 {
		return plugin.FavoriteList{Items: []plugin.FavoriteItem{}, Done: true}, nil
	}
	page, err := p.fetchFolderPage(ctx, cookie, biliScopeMeta{Kind: "owned", FolderID: folders[0].ID, FolderTitle: folders[0].Title}, 1)
	if err != nil {
		return plugin.FavoriteList{}, err
	}
	return plugin.FavoriteList{Items: page.Items, NextCursor: page.NextCursor, Done: !page.HasMore}, nil
}

// RemoveFavorite 取消收藏（自建收藏夹里的视频）。
func (p *Plugin) RemoveFavorite(ctx context.Context, _ string, ref plugin.FavoriteRef) error {
	cookie, err := p.requireCookie(ctx, ref.AccountID)
	if err != nil {
		return err
	}
	var meta biliResourceMeta
	if strings.TrimSpace(ref.Meta) != "" {
		_ = json.Unmarshal([]byte(ref.Meta), &meta)
	}
	switch meta.Kind {
	case "collected_folder", "season", "season_in_folder":
		return plugin.NewFavoriteError(plugin.FavoriteErrorOther, "暂不支持在 Krss 取消 B 站收藏的收藏夹 / 合集，请前往 B 站操作", 0)
	}
	if meta.FolderID == 0 || meta.Aid == 0 {
		return plugin.NewFavoriteError(plugin.FavoriteErrorOther, "B 站收藏条目缺少收藏夹信息，无法取消收藏", 0)
	}
	typ := meta.Type
	if typ == 0 {
		typ = 2
	}
	csrf := extractCookie(cookie, "bili_jct")
	form := url.Values{}
	form.Set("media_id", strconv.FormatInt(meta.FolderID, 10))
	form.Set("resources", fmt.Sprintf("%d:%d", meta.Aid, typ))
	if csrf != "" {
		form.Set("csrf", csrf)
	}
	resp, err := p.do(ctx, "POST", "/x/v3/fav/resource/batch-del", cookie, form.Encode())
	if err != nil {
		return err
	}
	if fe := bilibiliStatusError(resp.Status); fe != nil {
		return fe
	}
	var result biliEnvelope
	if json.Unmarshal([]byte(resp.Body), &result) != nil {
		return plugin.NewFavoriteError(plugin.FavoriteErrorOther, "解析取消收藏结果失败", 0)
	}
	if fe := biliError(result.Code, result.Message); fe != nil {
		return fe
	}
	return nil
}

// --- 公开 UP 主收藏夹 ---

// ParseFavoritePublicAccount 解析 space 链接或数字 UID。
func (p *Plugin) ParseFavoritePublicAccount(_ context.Context, _ string, input, label string) (plugin.FavoritePublicAccountSpec, error) {
	raw := strings.TrimSpace(input)
	uid := extractBiliUID(raw)
	if uid == "" {
		return plugin.FavoritePublicAccountSpec{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "不是合法的 B 站主页链接 / UID", 0)
	}
	display := strings.TrimSpace(label)
	if display == "" {
		display = "UID " + uid
	}
	return plugin.FavoritePublicAccountSpec{
		ID:     "bilibili:" + uid,
		Source: sourceID,
		Input:  raw,
		Label:  display,
		Name:   display,
		UID:    uid,
		Routes: []string{"fav"},
	}, nil
}

// RefreshFavoritePublicAccount 拉取 UP 主昵称 / 头像。
func (p *Plugin) RefreshFavoritePublicAccount(ctx context.Context, _ string, account plugin.FavoritePublicAccountSpec) (plugin.FavoritePublicAccountSpec, error) {
	uid := strings.TrimSpace(account.UID)
	if uid == "" {
		uid = extractBiliUID(account.Input)
	}
	resp, err := p.do(ctx, "GET", "/x/web-interface/card?mid="+url.QueryEscape(uid), "", "")
	if err != nil {
		return account, err
	}
	var payload struct {
		Code int `json:"code"`
		Card struct {
			Name string `json:"name"`
			Face string `json:"face"`
		} `json:"card"`
	}
	if json.Unmarshal([]byte(resp.Body), &payload) == nil && payload.Code == 0 {
		if name := strings.TrimSpace(payload.Card.Name); name != "" {
			account.Name = name
		}
		account.Avatar = normalizeCover(payload.Card.Face)
	}
	return account, nil
}

// FetchFavoritePublicAccount 拉取公开 UP 主收藏；优先直连公开 API，失败回退 RSSHub 路由。
func (p *Plugin) FetchFavoritePublicAccount(ctx context.Context, _ string, account plugin.FavoritePublicAccountSpec) (plugin.FavoriteList, error) {
	uid := strings.TrimSpace(account.UID)
	if uid == "" {
		uid = extractBiliUID(account.Input)
	}
	if items, directErr := p.fetchPublicDirect(ctx, uid); directErr == nil {
		return items, nil
	}
	return p.fetchPublicRSSHub(ctx, account, uid)
}

// fetchPublicDirect 直连公开 API 拉取 UP 主全部收藏夹第一页条目。
func (p *Plugin) fetchPublicDirect(ctx context.Context, uid string) (plugin.FavoriteList, error) {
	resp, err := p.do(ctx, "GET", "/x/v3/fav/folder/created/list-all?up_mid="+url.QueryEscape(uid)+"&type=0", "", "")
	if err != nil {
		return plugin.FavoriteList{}, err
	}
	data, fe := decode(resp)
	if fe != nil {
		return plugin.FavoriteList{}, fe
	}
	var payload struct {
		List []biliFolder `json:"list"`
	}
	if json.Unmarshal(data, &payload) != nil {
		return plugin.FavoriteList{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "解析公开收藏夹失败", 0)
	}
	items := make([]plugin.FavoriteItem, 0, pageSize)
	for _, folder := range payload.List {
		scoped, ferr := p.fetchFolderPage(ctx, "", biliScopeMeta{Kind: "owned", FolderID: folder.ID, FolderTitle: folder.Title}, 1)
		if ferr != nil {
			continue
		}
		items = append(items, scoped.Items...)
		if len(items) >= pageSize {
			break
		}
	}
	return plugin.FavoriteList{Items: items, Done: true}, nil
}

// fetchPublicRSSHub 直连失败时回退 RSSHub 路由 /bilibili/user/fav/:uid。
func (p *Plugin) fetchPublicRSSHub(ctx context.Context, account plugin.FavoritePublicAccountSpec, uid string) (plugin.FavoriteList, error) {
	if uid == "" {
		return plugin.FavoriteList{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "无法识别 B 站 UID", 0)
	}
	cfg, err := p.host.RSSHubConfig(ctx)
	if err != nil {
		return plugin.FavoriteList{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "读取 RSSHub 配置失败: "+err.Error(), 0)
	}
	route := "/bilibili/user/fav/" + uid
	feed, err := fetchRSSHubFeed(ctx, p.host, cfg.BaseURL, cfg.AccessKey, route)
	if err != nil {
		return plugin.FavoriteList{}, err
	}
	items := make([]plugin.FavoriteItem, 0, len(feed.Items))
	for _, entry := range feed.Items {
		if item, ok := rssEntryToItem(sourceID, route, entry); ok {
			item.FeedTitle = strings.TrimSpace(feed.Title)
			items = append(items, item)
		}
	}
	if len(items) == 0 {
		return plugin.FavoriteList{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "RSSHub 未返回可用的 B 站收藏内容", 0)
	}
	return plugin.FavoriteList{Items: items, Done: true, Warnings: []string{"直连公开接口失败，已回退 RSSHub 路由 " + route}}, nil
}

// extractBiliUID 从 space 链接或裸数字解析 UID。
func extractBiliUID(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if idx := strings.Index(raw, "space.bilibili.com/"); idx >= 0 {
		raw = raw[idx+len("space.bilibili.com/"):]
	}
	if idx := strings.Index(raw, "/"); idx > 0 {
		raw = raw[:idx]
	}
	raw = strings.Trim(raw, "/")
	for _, ch := range raw {
		if ch < '0' || ch > '9' {
			return ""
		}
	}
	return raw
}
