package githubstars

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

const (
	pluginID       = "githubstars"
	pluginVersion  = "0.0.1"
	credentialSite = "github"
	sourceID       = "github-stars"
)

// HostClient 插件对宿主通道的最小依赖面（*sdk.Host 天然满足）。
type HostClient interface {
	Net(ctx context.Context, req plugin.NetRequest) (plugin.NetResponse, error)
	Credentials(ctx context.Context, site string) (map[string]string, error)
	CredentialsForAccount(ctx context.Context, site, accountID string) (map[string]string, error)
}

// Plugin GitHub 星标收藏插件。
type Plugin struct {
	host HostClient
}

// New 构造插件实例。
func New(host HostClient) *Plugin { return &Plugin{host: host} }

var (
	_ plugin.FavoriteSourceProvider       = (*Plugin)(nil)
	_ plugin.FavoritePublicAccountProvider = (*Plugin)(nil)
)

// Meta 插件元信息。
func (p *Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:              pluginID,
		Name:            "GitHub 星标",
		Description:     "拉取 GitHub 星标仓库：登录账号自己的 Star，或订阅公开用户的 Star；支持取消星标。",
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
			Hosts: []string{"api.github.com", "github.com", "avatars.githubusercontent.com"},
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

// FavoriteSources 声明 GitHub 星标来源（支持公开主页账号）。
func (p *Plugin) FavoriteSources() []plugin.FavoriteSourceDescriptor {
	return []plugin.FavoriteSourceDescriptor{{
		ID:                     sourceID,
		Label:                  "GitHub 星标",
		Order:                  10,
		CredentialSite:         credentialSite,
		SupportsPublicAccounts: true,
		CookieHint:             "可选 GitHub PAT（public_repo 只读）；不带 token 可订阅公开用户的星标",
	}}
}

// token 读凭证里的 PAT；空串表示匿名（公开用户接口可用）。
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
func (p *Plugin) do(ctx context.Context, method, endpoint, token, body string) (plugin.NetResponse, error) {
	headers := map[string]string{
		"accept":     "application/vnd.github+json",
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
	return p.host.Net(ctx, plugin.NetRequest{
		URL:    apiBase + endpoint,
		Method: method,
		Headers: headers,
		Body:   body,
	})
}

// classify 按状态码归一化错误。
func classify(status int, msg string) *plugin.FavoriteError {
	switch status {
	case 401, 403:
		return plugin.NewFavoriteError(plugin.FavoriteErrorLoginRequired, msg, 0)
	case 404:
		return plugin.NewFavoriteError(plugin.FavoriteErrorNotFound, msg, 0)
	case 429:
		return plugin.NewFavoriteError(plugin.FavoriteErrorRateLimited, "GitHub 请求被限流，请稍后再试", 0)
	default:
		if status < 200 || status >= 300 {
			return plugin.NewFavoriteError(plugin.FavoriteErrorOther, msg, 0)
		}
		return nil
	}
}

// cursorPage 把游标解析成页码，空游标 = 第 1 页。
func cursorPage(cursor string) int {
	if n, err := strconv.Atoi(strings.TrimSpace(cursor)); err == nil && n > 0 {
		return n
	}
	return 1
}

// decodeStarred 解析星标仓库数组。
func decodeStarred(body string) ([]ghRepo, bool, string, error) {
	var repos []ghRepo
	if err := json.Unmarshal([]byte(body), &repos); err != nil {
		// 错误对象：{ "message": "..." }
		var errObj struct {
			Message string `json:"message"`
		}
		if json.Unmarshal([]byte(body), &errObj) == nil && errObj.Message != "" {
			return nil, false, "", fmt.Errorf("GitHub: %s", errObj.Message)
		}
		return nil, false, "", err
	}
	return repos, len(repos) < pageSize, "", nil
}

// starredToList 把仓库数组映射成 FavoriteList。
func starredToList(repos []ghRepo) (plugin.FavoriteList, error) {
	items := make([]plugin.FavoriteItem, 0, len(repos))
	for _, repo := range repos {
		item, err := repoToItem(repo)
		if err != nil {
			continue
		}
		items = append(items, item)
	}
	return plugin.FavoriteList{Items: items}, nil
}

// PullFavorites 拉取当前凭证账号自己的星标（游标分页）。
func (p *Plugin) PullFavorites(ctx context.Context, req plugin.FavoritePullRequest) (plugin.FavoriteList, error) {
	token, err := p.token(ctx, req.AccountID)
	if err != nil {
		return plugin.FavoriteList{}, err
	}
	if token == "" {
		return plugin.FavoriteList{}, plugin.NewFavoriteError(plugin.FavoriteErrorLoginRequired,
			"需要 GitHub token 拉取自己的 Star；可订阅公开用户的星标", 0)
	}
	page := cursorPage(req.Cursor)
	endpoint := fmt.Sprintf("/user/starred?per_page=%d&page=%d", pageSize, page)
	resp, err := p.do(ctx, "GET", endpoint, token, "")
	if err != nil {
		return plugin.FavoriteList{}, err
	}
	if fe := classify(resp.Status, fmt.Sprintf("GitHub 星标接口返回 HTTP %d", resp.Status)); fe != nil {
		return plugin.FavoriteList{}, fe
	}
	repos, done, _, err := decodeStarred(resp.Body)
	if err != nil {
		return plugin.FavoriteList{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, err.Error(), 0)
	}
	list, err := starredToList(repos)
	if err != nil {
		return plugin.FavoriteList{}, err
	}
	list.Done = done
	if !done {
		list.NextCursor = strconv.Itoa(page + 1)
	}
	return list, nil
}

// RemoveFavorite 取消星标。
func (p *Plugin) RemoveFavorite(ctx context.Context, _ string, ref plugin.FavoriteRef) error {
	token, err := p.token(ctx, ref.AccountID)
	if err != nil {
		return err
	}
	if token == "" {
		return plugin.NewFavoriteError(plugin.FavoriteErrorLoginRequired, "需要 GitHub token 才能取消星标", 0)
	}
	fullName := strings.TrimSpace(ref.ItemID)
	if fullName == "" {
		fullName = repoMeta(ref.Meta)
	}
	if fullName == "" {
		fullName = repoFromURL(ref.URL)
	}
	owner, repo := repoOwnerName(fullName)
	if owner == "" || repo == "" {
		return plugin.NewFavoriteError(plugin.FavoriteErrorOther, "GitHub 条目缺少仓库标识", 0)
	}
	endpoint := fmt.Sprintf("/user/starred/%s/%s", owner, repo)
	resp, err := p.do(ctx, "DELETE", endpoint, token, "")
	if err != nil {
		return err
	}
	if fe := classify(resp.Status, fmt.Sprintf("取消星标失败 HTTP %d", resp.Status)); fe != nil {
		return fe
	}
	return nil
}

// repoMeta 从 source_meta 里取 full_name。
func repoMeta(meta string) string {
	meta = strings.TrimSpace(meta)
	if meta == "" {
		return ""
	}
	var parsed struct {
		Repo string `json:"repo"`
	}
	if json.Unmarshal([]byte(meta), &parsed) != nil {
		return ""
	}
	return parsed.Repo
}

// repoFromURL 从仓库链接里解析 owner/repo。
func repoFromURL(rawURL string) string {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return ""
	}
	idx := strings.Index(rawURL, "github.com/")
	if idx >= 0 {
		rawURL = rawURL[idx+len("github.com/"):]
	}
	parts := strings.Split(strings.Trim(rawURL, "/"), "/")
	if len(parts) >= 2 {
		return parts[0] + "/" + parts[1]
	}
	return ""
}

// --- 公开主页账号 ---

// ParseFavoritePublicAccount 解析公开用户主页链接 / 用户名。
func (p *Plugin) ParseFavoritePublicAccount(_ context.Context, _ string, input, label string) (plugin.FavoritePublicAccountSpec, error) {
	login, err := parseLogin(input)
	if err != nil {
		return plugin.FavoritePublicAccountSpec{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, err.Error(), 0)
	}
	display := strings.TrimSpace(label)
	if display == "" {
		display = "@" + login
	}
	return plugin.FavoritePublicAccountSpec{
		ID:     "github:" + login,
		Source: sourceID,
		Input:  strings.TrimSpace(input),
		Label:  display,
		Name:   display,
		UID:    login,
		Routes: []string{"starred"},
	}, nil
}

// RefreshFavoritePublicAccount 拉取用户资料刷新昵称 / 头像。
func (p *Plugin) RefreshFavoritePublicAccount(ctx context.Context, _ string, account plugin.FavoritePublicAccountSpec) (plugin.FavoritePublicAccountSpec, error) {
	login := strings.TrimSpace(account.UID)
	if login == "" {
		var err error
		if login, err = parseLogin(account.Input); err != nil {
			return account, plugin.NewFavoriteError(plugin.FavoriteErrorOther, err.Error(), 0)
		}
	}
	token, _ := p.token(ctx, "")
	resp, err := p.do(ctx, "GET", "/users/"+login, token, "")
	if err != nil {
		return account, err
	}
	if fe := classify(resp.Status, fmt.Sprintf("GitHub 用户资料 HTTP %d", resp.Status)); fe != nil {
		return account, fe
	}
	var user ghUser
	if json.Unmarshal([]byte(resp.Body), &user) == nil {
		if strings.TrimSpace(user.Login) != "" {
			account.UID = user.Login
		}
		if name := strings.TrimSpace(user.Name); name != "" {
			account.Name = name
		} else if strings.TrimSpace(user.Login) != "" {
			account.Name = "@" + user.Login
		}
		account.Avatar = user.AvatarURL
	}
	return account, nil
}

// FetchFavoritePublicAccount 拉取公开用户的星标仓库。
func (p *Plugin) FetchFavoritePublicAccount(ctx context.Context, _ string, account plugin.FavoritePublicAccountSpec) (plugin.FavoriteList, error) {
	login := strings.TrimSpace(account.UID)
	if login == "" {
		var err error
		if login, err = parseLogin(account.Input); err != nil {
			return plugin.FavoriteList{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, err.Error(), 0)
		}
	}
	token, _ := p.token(ctx, "")
	page := 1
	endpoint := fmt.Sprintf("/users/%s/starred?per_page=%d&page=%d", login, pageSize, page)
	resp, err := p.do(ctx, "GET", endpoint, token, "")
	if err != nil {
		return plugin.FavoriteList{}, err
	}
	if fe := classify(resp.Status, fmt.Sprintf("GitHub 用户星标 HTTP %d", resp.Status)); fe != nil {
		return plugin.FavoriteList{}, fe
	}
	repos, done, _, err := decodeStarred(resp.Body)
	if err != nil {
		return plugin.FavoriteList{}, plugin.NewFavoriteError(plugin.FavoriteErrorOther, err.Error(), 0)
	}
	list, err := starredToList(repos)
	if err != nil {
		return plugin.FavoriteList{}, err
	}
	list.Done = done
	if !done {
		list.NextCursor = strconv.Itoa(page + 1)
	}
	return list, nil
}

// --- 测试连接动作 ---

type githubTestAction struct {
	host HostClient
}

func (a *githubTestAction) ID() string    { return "github.test" }
func (a *githubTestAction) Label() string { return "测试连接" }
func (a *githubTestAction) Fields() []plugin.Field { return nil }

func (a *githubTestAction) Execute(_ context.Context, _ plugin.ActionRequest) error { return nil }

func (a *githubTestAction) Invoke(ctx context.Context, _ plugin.InvokeRequest) (plugin.InvokeResult, error) {
	p := &Plugin{host: a.host}
	token, err := p.token(ctx, "")
	if err != nil {
		return plugin.InvokeResult{Kind: plugin.ResultKindToast, Level: "error", Message: err.Error()}, nil
	}
	if token == "" {
		return plugin.InvokeResult{Kind: plugin.ResultKindToast, Level: "info", Message: "未配置 token：可匿名订阅公开用户星标"}, nil
	}
	resp, err := p.do(ctx, "GET", "/user", token, "")
	if err != nil {
		return plugin.InvokeResult{Kind: plugin.ResultKindToast, Level: "error", Message: err.Error()}, nil
	}
	if fe := classify(resp.Status, ""); fe != nil {
		return plugin.InvokeResult{Kind: plugin.ResultKindToast, Level: "error", Message: fe.Message}, nil
	}
	var user ghUser
	if json.Unmarshal([]byte(resp.Body), &user) == nil && strings.TrimSpace(user.Login) != "" {
		return plugin.InvokeResult{Kind: plugin.ResultKindToast, Level: "success", Message: "已连接：" + user.Login}, nil
	}
	return plugin.InvokeResult{Kind: plugin.ResultKindToast, Level: "success", Message: "连接成功"}, nil
}
