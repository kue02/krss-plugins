package githubstars

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kue02/krss/sdk"
	"github.com/kue02/krss/sdk/plugin"
)

const (
	pluginID       = "githubstars"
	pluginVersion  = "0.0.1"
	credentialSite = "github.com"
	sourceID       = "stars"

	scopeRepos = "repos"
	scopeGists = "gists"
)

// HostClient 插件对宿主通道的最小依赖面（*sdk.Host 天然满足）。
type HostClient interface {
	Net(ctx context.Context, req plugin.NetRequest) (plugin.NetResponse, error)
	Credentials(ctx context.Context, site string) (map[string]string, error)
	CredentialsForAccount(ctx context.Context, site, accountID string) (map[string]string, error)
}

// dataStore 插件 KV 存储接口（sdk.Data 满足；测试可注入 fake）。
type dataStore interface {
	Get(ctx context.Context, collection, key string) (string, bool, error)
	Put(ctx context.Context, collection, key, value string) error
}

// Plugin GitHub 星标收藏插件。
type Plugin struct {
	host HostClient
	data dataStore
}

// New 构造插件实例；data 缺宿主环境时为不可用，自动降级为无缓存。
func New(host HostClient) *Plugin {
	return &Plugin{host: host, data: sdk.NewData()}
}

var (
	_ plugin.FavoriteSourceProvider  = (*Plugin)(nil)
	_ plugin.FavoriteScopeProvider  = (*Plugin)(nil)
	_ plugin.FavoriteContentProvider = (*Plugin)(nil)
)

// Meta 插件元信息。
func (p *Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:              pluginID,
		Name:            "GitHub 星标",
		Description:     "拉取 GitHub 星标仓库与星标 Gist；支持取消星标。",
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
			Hosts: []string{"api.github.com", "github.com", "gist.github.com", "raw.githubusercontent.com"},
		},
	}
}

// Actions 注册「测试连接」动作。
func (p *Plugin) Actions() []plugin.Action {
	return []plugin.Action{&githubTestAction{host: p.host}}
}

// SettingsSections 无（settings schema 在 plugin.json）。
func (p *Plugin) SettingsSections() []plugin.SettingsSection { return nil }

// EntryProcessors 无。
func (p *Plugin) EntryProcessors() []plugin.EntryProcessor { return nil }

// FetchClassifiers 无。
func (p *Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// FavoriteSources 声明 GitHub 星标来源（范围分页，无公开主页账号）。
func (p *Plugin) FavoriteSources() []plugin.FavoriteSourceDescriptor {
	return []plugin.FavoriteSourceDescriptor{{
		ID:                     sourceID,
		Label:                  "GitHub 星标",
		Order:                  40,
		CredentialSite:         credentialSite,
		SupportsScopes:         true,
		SupportsPublicAccounts: false,
		CookieHint:             "添加 GitHub PAT 后可拉取自己的星标仓库与 Gist",
		CredentialInputs: []plugin.FavoriteCredentialInput{{
			Field:       "token",
			Label:       "GitHub Personal Access Token（PAT）",
			Placeholder: "ghp_... / github_pat_...",
			Help:        "在 GitHub Settings → Developer settings → Personal access tokens 创建，需 Starring 读 / Gists 读（只读）权限；Token 只保存到本机凭证库，仅随请求发往 api.github.com。",
			Secret:      true,
			Multiline:   false,
			Required:    false,
		}},
	}}
}

// token 读凭证里的 PAT；空串表示未配置。
func (p *Plugin) token(ctx context.Context, accountID string) (string, error) {
	if p.host == nil {
		return "", nil
	}
	values, err := p.host.CredentialsForAccount(ctx, credentialSite, accountID)
	if err != nil {
		values = nil
	}
	if v := strings.TrimSpace(values["token"]); v != "" {
		return v, nil
	}
	if fallback, err := p.host.Credentials(ctx, credentialSite); err == nil {
		if v := strings.TrimSpace(fallback["token"]); v != "" {
			return v, nil
		}
	}
	return "", nil
}

// do 经宿主代抓一次 GitHub REST 请求。
func (p *Plugin) do(ctx context.Context, method, endpoint, token, accept, body string) (plugin.NetResponse, error) {
	headers := map[string]string{
		"accept":     accept,
		"user-agent": "krss-githubstars",
	}
	if token != "" {
		headers["authorization"] = "Bearer " + token
	}
	if body != "" {
		headers["content-type"] = "application/json"
	}
	if p.host == nil {
		return plugin.NetResponse{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "宿主通道不可用", 0)
	}
	return p.host.Net(ctx, plugin.NetRequest{URL: apiBase + endpoint, Method: method, Headers: headers, Body: body})
}

// retryAfterSeconds 从 Retry-After / X-RateLimit-Reset 估算冷却秒数（拿不到返回 0）。
func retryAfterSeconds(resp plugin.NetResponse) int {
	if v := strings.TrimSpace(resp.Headers["retry-after"]); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	if v := strings.TrimSpace(resp.Headers["x-ratelimit-reset"]); v != "" {
		if reset, err := strconv.ParseInt(v, 10, 64); err == nil && reset > 0 {
			if wait := int(reset - nowUnix()); wait > 0 {
				return wait
			}
		}
	}
	return 0
}

// classify 按状态码归一化错误。
func classify(status int, msg string) *plugin.FavoriteError {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return plugin.NewFavoriteError(plugin.FavoriteErrorLoginRequired, msg, 0)
	case http.StatusNotFound:
		return plugin.NewFavoriteError(plugin.FavoriteErrorNotFound, msg, 0)
	case http.StatusTooManyRequests:
		return plugin.NewFavoriteError(plugin.FavoriteErrorRateLimited, "GitHub 请求被限流，请稍后再试", 0)
	default:
		if status < 200 || status >= 300 {
			return plugin.NewFavoriteError(plugin.FavoriteErrorOther, msg, 0)
		}
		return nil
	}
}

// classifyResponse 按响应归一化错误；429 / 403 限流时回填 RetryAfterSeconds。
// 403 且限流头表明额度耗尽（Remaining:0 或带 Reset）归为 rate_limited；其余 403 仍按登录失效处理。
func classifyResponse(resp plugin.NetResponse, msg string) *plugin.FavoriteError {
	retryAfter := retryAfterSeconds(resp)
	switch resp.Status {
	case http.StatusTooManyRequests:
		return plugin.NewFavoriteError(plugin.FavoriteErrorRateLimited, "GitHub 请求被限流，请稍后再试", retryAfter)
	case http.StatusForbidden:
		exhausted := strings.TrimSpace(resp.Headers["x-ratelimit-remaining"]) == "0" || retryAfter > 0
		if exhausted {
			return plugin.NewFavoriteError(plugin.FavoriteErrorRateLimited, msg, retryAfter)
		}
		return plugin.NewFavoriteError(plugin.FavoriteErrorLoginRequired, msg, 0)
	default:
		return classify(resp.Status, msg)
	}
}

// pageOfCursor 把游标解析成页码，空游标 = 第 1 页。
func pageOfCursor(cursor string) int {
	if n, err := strconv.Atoi(strings.TrimSpace(cursor)); err == nil && n > 0 {
		return n
	}
	return 1
}

// --- 范围分页 ---

// FavoriteScopes 返回星标仓库 / 星标 Gist 两个范围。
func (p *Plugin) FavoriteScopes(ctx context.Context, req plugin.FavoriteScopeRequest) (plugin.FavoriteScopeList, error) {
	token, err := p.token(ctx, req.AccountID)
	if err != nil {
		return plugin.FavoriteScopeList{}, err
	}
	if token == "" {
		return plugin.FavoriteScopeList{}, plugin.NewFavoriteError(plugin.FavoriteErrorLoginRequired,
			"需要 GitHub token 拉取自己的 Star 与 Gist", 0)
	}
	return plugin.FavoriteScopeList{
		Scopes: []plugin.FavoriteScopeDesc{
			{ScopeKey: scopeRepos, Kind: "github_repos", Title: "星标仓库", HasMore: true},
			{ScopeKey: scopeGists, Kind: "github_gists", Title: "星标 Gist", HasMore: true},
		},
		Complete: true,
	}, nil
}

// PullFavoriteScope 按游标（页码）拉某个范围一页。
func (p *Plugin) PullFavoriteScope(ctx context.Context, req plugin.FavoriteScopePullRequest) (plugin.FavoriteScopePage, error) {
	token, err := p.token(ctx, req.AccountID)
	if err != nil {
		return plugin.FavoriteScopePage{}, err
	}
	if token == "" {
		return plugin.FavoriteScopePage{}, plugin.NewFavoriteError(plugin.FavoriteErrorLoginRequired,
			"需要 GitHub token 拉取自己的 Star 与 Gist", 0)
	}
	page := pageOfCursor(req.Cursor)
	switch req.ScopeKey {
	case scopeRepos:
		return p.pullRepos(ctx, token, page)
	case scopeGists:
		return p.pullGists(ctx, token, page)
	default:
		return plugin.FavoriteScopePage{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "未知 GitHub 星标范围", 0)
	}
}

// pullRepos 拉星标仓库一页（star+json 取 starred_at）。
func (p *Plugin) pullRepos(ctx context.Context, token string, page int) (plugin.FavoriteScopePage, error) {
	endpoint := fmt.Sprintf("/user/starred?per_page=%d&page=%d&sort=created", pageSize, page)
	resp, err := p.do(ctx, "GET", endpoint, token, "application/vnd.github.star+json", "")
	if err != nil {
		return plugin.FavoriteScopePage{}, err
	}
	if fe := classifyResponse(resp, fmt.Sprintf("GitHub 星标仓库接口返回 HTTP %d", resp.Status)); fe != nil {
		return plugin.FavoriteScopePage{}, fe
	}
	var entries []starredEntry
	if json.Unmarshal([]byte(resp.Body), &entries) != nil {
		// 旧格式：元素本身就是仓库对象。
		var repos []ghRepo
		if json.Unmarshal([]byte(resp.Body), &repos) != nil {
			return plugin.FavoriteScopePage{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "解析 GitHub 星标仓库失败", 0)
		}
		entries = make([]starredEntry, len(repos))
		for i, r := range repos {
			entries[i].Repo = r
		}
	}
	items := make([]plugin.FavoriteItem, 0, len(entries))
	repos := make([]ghRepo, 0, len(entries))
	for _, e := range entries {
		item := repoToItem(e.Repo)
		if strings.TrimSpace(e.StarredAt) != "" {
			item.PublishedAt = e.StarredAt
			item.SavedAt = e.StarredAt
		}
		items = append(items, item)
		repos = append(repos, e.Repo)
	}
	p.fillReleases(ctx, items, repos)

	out := plugin.FavoriteScopePage{Items: items}
	if len(entries) == pageSize {
		out.HasMore = true
		out.NextCursor = strconv.Itoa(page + 1)
	}
	return out, nil
}

// pullGists 拉星标 Gist 一页。
func (p *Plugin) pullGists(ctx context.Context, token string, page int) (plugin.FavoriteScopePage, error) {
	endpoint := fmt.Sprintf("/gists/starred?per_page=%d&page=%d", pageSize, page)
	resp, err := p.do(ctx, "GET", endpoint, token, "application/vnd.github+json", "")
	if err != nil {
		return plugin.FavoriteScopePage{}, err
	}
	if fe := classifyResponse(resp, fmt.Sprintf("GitHub 星标 Gist 接口返回 HTTP %d", resp.Status)); fe != nil {
		return plugin.FavoriteScopePage{}, fe
	}
	var gists []ghGist
	if json.Unmarshal([]byte(resp.Body), &gists) != nil {
		return plugin.FavoriteScopePage{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "解析 GitHub 星标 Gist 失败", 0)
	}
	items := make([]plugin.FavoriteItem, 0, len(gists))
	for _, g := range gists {
		items = append(items, gistToItem(g))
	}
	out := plugin.FavoriteScopePage{Items: items}
	if len(gists) == pageSize {
		out.HasMore = true
		out.NextCursor = strconv.Itoa(page + 1)
	}
	return out, nil
}

// PullFavorites 平铺兜底：返回仓库第一页（宿主对 SupportsScopes 来源走 scope 路径）。
func (p *Plugin) PullFavorites(ctx context.Context, req plugin.FavoritePullRequest) (plugin.FavoriteList, error) {
	token, err := p.token(ctx, req.AccountID)
	if err != nil {
		return plugin.FavoriteList{}, err
	}
	if token == "" {
		return plugin.FavoriteList{}, plugin.NewFavoriteError(plugin.FavoriteErrorLoginRequired,
			"需要 GitHub token 拉取自己的 Star 与 Gist", 0)
	}
	page, err := p.pullRepos(ctx, token, 1)
	if err != nil {
		return plugin.FavoriteList{}, err
	}
	return plugin.FavoriteList{Items: page.Items, NextCursor: page.NextCursor, Done: !page.HasMore}, nil
}

// --- 最新 release 增量缓存 ---

// dataUsable 插件 KV 通道是否可用。
func (p *Plugin) dataUsable() bool { return p.data != nil }

// readReleaseCache 读某仓库的 release 缓存；不可用 / 不存在返回空。
func (p *Plugin) readReleaseCache(ctx context.Context, fullName string) (releaseCache, bool) {
	if !p.dataUsable() {
		return releaseCache{}, false
	}
	raw, ok, err := p.data.Get(ctx, releaseCacheCollection, fullName)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return releaseCache{}, false
	}
	var cached releaseCache
	if json.Unmarshal([]byte(raw), &cached) != nil {
		return releaseCache{}, false
	}
	return cached, true
}

// writeReleaseCache 写 release 缓存；不可用静默忽略。
func (p *Plugin) writeReleaseCache(ctx context.Context, fullName string, cached releaseCache) {
	if !p.dataUsable() {
		return
	}
	if raw, err := json.Marshal(cached); err == nil {
		_ = p.data.Put(ctx, releaseCacheCollection, fullName, string(raw))
	}
}

// fillReleases 用缓存回填仓库 Stats；对缓存缺失 / pushed_at 变化的仓库增量补最新 release，
// 每轮最多 releaseMaxPerRound、并发 releaseConcurrency；限流耗尽即停止本轮补充。
func (p *Plugin) fillReleases(ctx context.Context, items []plugin.FavoriteItem, repos []ghRepo) {
	candidates := make([]int, 0, len(repos))
	for i, repo := range repos {
		fullName := strings.TrimSpace(repo.FullName)
		if cached, ok := p.readReleaseCache(ctx, fullName); ok {
			if cached.PushedAt == strings.TrimSpace(repo.PushedAt) {
				applyReleaseCache(items[i], repo, cached)
				continue
			}
		}
		candidates = append(candidates, i)
	}
	if len(candidates) == 0 {
		return
	}
	if len(candidates) > releaseMaxPerRound {
		candidates = candidates[:releaseMaxPerRound]
	}

	var mu sync.Mutex
	var stop bool
	sem := make(chan struct{}, releaseConcurrency)
	var wg sync.WaitGroup
	for _, i := range candidates {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			mu.Lock()
			if stop {
				mu.Unlock()
				return
			}
			mu.Unlock()

			repo := repos[i]
			fullName := strings.TrimSpace(repo.FullName)
			tag, tagURL, publishedAt, platforms, exhausted, err := p.fetchLatestRelease(ctx, fullName)
			if err == nil {
				p.writeReleaseCache(ctx, fullName, releaseCache{
					PushedAt:    strings.TrimSpace(repo.PushedAt),
					Tag:         tag,
					TagURL:      tagURL,
					PublishedAt: publishedAt,
					Platforms:   platforms,
				})
				mu.Lock()
				applyReleaseCache(items[i], repo, releaseCache{
					Tag: tag, TagURL: tagURL, PublishedAt: publishedAt, Platforms: platforms,
				})
				mu.Unlock()
			} else if exhausted {
				mu.Lock()
				stop = true
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
}

// applyReleaseCache 把缓存的 release 信息与识别出的平台回填到 Stats（空 tag 不占位）。
func applyReleaseCache(item plugin.FavoriteItem, repo ghRepo, cached releaseCache) {
	if item.Stats == nil {
		return
	}
	if cached.Tag != "" {
		item.Stats.LatestRelease = cached.Tag
		item.Stats.LatestReleaseURL = cached.TagURL
		item.Stats.LatestReleaseAt = cached.PublishedAt
	}
	item.Stats.Platforms = resolvePlatforms(repo.Topics, repo.Description, repo.Language, cached.Platforms)
}

// fetchLatestRelease 查仓库最新 release；exhausted=true 表示限流耗尽（本轮不再补充）。
func (p *Plugin) fetchLatestRelease(ctx context.Context, fullName string) (tag, tagURL, publishedAt string, platforms []string, exhausted bool, err error) {
	owner, repo := repoOwnerName(fullName)
	if owner == "" || repo == "" {
		return "", "", "", nil, false, requireNonEmpty(fullName, "full_name")
	}
	token, _ := p.token(ctx, "")
	endpoint := fmt.Sprintf("/repos/%s/%s/releases/latest", owner, repo)
	// 高并发下上游偶发 EOF / 连接重置；重试一次（非限流错误不进缓存，下一次同步也会补）。
	resp, doErr := p.do(ctx, "GET", endpoint, token, "application/vnd.github+json", "")
	for attempt := 0; doErr != nil && attempt == 0 && ctx.Err() == nil; attempt++ {
		select {
		case <-ctx.Done():
			return "", "", "", nil, false, doErr
		case <-time.After(300 * time.Millisecond):
		}
		resp, doErr = p.do(ctx, "GET", endpoint, token, "application/vnd.github+json", "")
	}
	if doErr != nil {
		return "", "", "", nil, false, doErr
	}
	switch resp.Status {
	case http.StatusNotFound:
		// 404 = 没有 release：空 tag 入缓存，避免未变仓库重复查询。
		return "", "", "", nil, false, nil
	case http.StatusForbidden, http.StatusTooManyRequests:
		remaining := strings.TrimSpace(resp.Headers["x-ratelimit-remaining"])
		exhausted = remaining == "0" || retryAfterSeconds(resp) > 0
		return "", "", "", nil, exhausted, classifyResponse(resp, "GitHub release 接口被限流")
	default:
		if fe := classifyResponse(resp, fmt.Sprintf("GitHub release 接口返回 HTTP %d", resp.Status)); fe != nil {
			return "", "", "", nil, false, fe
		}
	}
	var release struct {
		TagName     string          `json:"tag_name"`
		HTMLURL     string          `json:"html_url"`
		PublishedAt string          `json:"published_at"`
		Assets      []ghReleaseAsset `json:"assets"`
	}
	if json.Unmarshal([]byte(resp.Body), &release) != nil {
		return "", "", "", nil, false, nil
	}
	return strings.TrimSpace(release.TagName), strings.TrimSpace(release.HTMLURL), strings.TrimSpace(release.PublishedAt),
		releaseAssetPlatforms(release.Assets), false, nil
}

// --- 取消收藏 ---

// RemoveFavorite 取消星标仓库或星标 Gist。
func (p *Plugin) RemoveFavorite(ctx context.Context, _ string, ref plugin.FavoriteRef) error {
	token, err := p.token(ctx, ref.AccountID)
	if err != nil {
		return err
	}
	if token == "" {
		return plugin.NewFavoriteError(plugin.FavoriteErrorLoginRequired, "需要 GitHub token 才能取消星标", 0)
	}
	typ, id := refTypeAndID(ref)
	switch typ {
	case "gist":
		if id == "" {
			return plugin.NewFavoriteError(plugin.FavoriteErrorOther, "GitHub Gist 缺少标识", 0)
		}
		resp, err := p.do(ctx, "DELETE", "/gists/"+id+"/star", token, "application/vnd.github+json", "")
		if err != nil {
			return err
		}
		if fe := classifyResponse(resp, fmt.Sprintf("取消 Gist 星标失败 HTTP %d", resp.Status)); fe != nil {
			return fe
		}
		return nil
	default:
		if id == "" {
			return plugin.NewFavoriteError(plugin.FavoriteErrorOther, "GitHub 条目缺少仓库标识", 0)
		}
		owner, repo := repoOwnerName(id)
		if owner == "" || repo == "" {
			return plugin.NewFavoriteError(plugin.FavoriteErrorOther, "GitHub 仓库标识格式不正确", 0)
		}
		resp, err := p.do(ctx, "DELETE", fmt.Sprintf("/user/starred/%s/%s", owner, repo), token, "application/vnd.github+json", "")
		if err != nil {
			return err
		}
		if fe := classifyResponse(resp, fmt.Sprintf("取消星标失败 HTTP %d", resp.Status)); fe != nil {
			return fe
		}
		return nil
	}
}

// refTypeAndID 从 ItemID / Meta 解析条目类型与定位 ID。
func refTypeAndID(ref plugin.FavoriteRef) (typ, id string) {
	typ = "repo"
	id = strings.TrimSpace(ref.ItemID)
	meta := strings.TrimSpace(ref.Meta)
	if meta != "" {
		var parsed struct {
			Type string `json:"type"`
			Repo string `json:"repo"`
			Gist string `json:"gist"`
		}
		if json.Unmarshal([]byte(meta), &parsed) == nil {
			if parsed.Type == "gist" {
				typ = "gist"
				if id == "" {
					id = parsed.Gist
				}
			} else if id == "" {
				id = parsed.Repo
			}
		}
	}
	return typ, id
}

// --- 正文解析（ContentProvider） ---

// ResolveFavoriteContent 仓库取 README HTML；Gist 按文件分节拼 HTML。
func (p *Plugin) ResolveFavoriteContent(ctx context.Context, req plugin.FavoriteContentRequest) (plugin.FavoriteContent, error) {
	typ, id := refTypeAndID(plugin.FavoriteRef{ItemID: req.ItemID, Meta: metaFromURL(req)})
	if typ == "gist" {
		return p.resolveGistContent(ctx, id)
	}
	return p.resolveRepoReadme(ctx, id)
}

// metaFromURL 正文解析时用 URL 兜底（meta 可能缺失）。
func metaFromURL(req plugin.FavoriteContentRequest) string {
	if strings.TrimSpace(req.URL) == "" {
		return ""
	}
	if strings.Contains(req.URL, "gist.github.com") || strings.Contains(req.URL, "/gist/") {
		b, _ := json.Marshal(map[string]string{"type": "gist"})
		return string(b)
	}
	return ""
}

// resolveRepoReadme 拉仓库 README（Accept html+json，Body 为渲染 HTML）。
func (p *Plugin) resolveRepoReadme(ctx context.Context, fullName string) (plugin.FavoriteContent, error) {
	owner, repo := repoOwnerName(fullName)
	if owner == "" || repo == "" {
		return plugin.FavoriteContent{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "GitHub 条目缺少仓库标识", 0)
	}
	token, _ := p.token(ctx, "")
	resp, err := p.do(ctx, "GET", fmt.Sprintf("/repos/%s/%s/readme", owner, repo), token, "application/vnd.github.html+json", "")
	if err != nil {
		return plugin.FavoriteContent{}, err
	}
	if resp.Status == http.StatusNotFound {
		return plugin.FavoriteContent{}, nil // 无 README：空正文不报错
	}
	if fe := classifyResponse(resp, fmt.Sprintf("GitHub README 接口返回 HTTP %d", resp.Status)); fe != nil {
		return plugin.FavoriteContent{}, fe
	}
	// html+json 部分实现会把 HTML 放在 content 字段；兼容纯 HTML 与 JSON 两种形态。
	content := strings.TrimSpace(resp.Body)
	var wrapped struct {
		Content string `json:"content"`
	}
	if json.Unmarshal([]byte(resp.Body), &wrapped) == nil && strings.TrimSpace(wrapped.Content) != "" {
		content = strings.TrimSpace(wrapped.Content)
	}
	return plugin.FavoriteContent{Content: content}, nil
}

// resolveGistContent 拉 Gist 详情，按文件名分节拼成可读 HTML（代码块转义）。
func (p *Plugin) resolveGistContent(ctx context.Context, id string) (plugin.FavoriteContent, error) {
	if id == "" {
		return plugin.FavoriteContent{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "GitHub Gist 缺少标识", 0)
	}
	token, _ := p.token(ctx, "")
	resp, err := p.do(ctx, "GET", "/gists/"+id, token, "application/vnd.github+json", "")
	if err != nil {
		return plugin.FavoriteContent{}, err
	}
	if fe := classifyResponse(resp, fmt.Sprintf("GitHub Gist 接口返回 HTTP %d", resp.Status)); fe != nil {
		return plugin.FavoriteContent{}, fe
	}
	var gist ghGist
	if json.Unmarshal([]byte(resp.Body), &gist) != nil {
		return plugin.FavoriteContent{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "解析 GitHub Gist 失败", 0)
	}
	return plugin.FavoriteContent{Content: gistFilesHTML(gist)}, nil
}
