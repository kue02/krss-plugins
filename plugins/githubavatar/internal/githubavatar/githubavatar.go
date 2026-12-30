// Package githubavatar 官方外部插件：让 GitHub 订阅源显示账号 / 项目头像。
//
// GitHub 官方 RSS/Atom 不含头像，订阅列表只能用通用 favicon。本插件实现
// plugin.FeedIconProvider 与可选的 plugin.FeedIconWithBadgeProvider：
//   - 作者头像：avatars.githubusercontent.com/{owner}?s=120；
//   - 项目头像：组织仓库 = 组织 avatar（即项目 logo）；个人仓库经宿主代抓调用
//     GitHub API 读取仓库信息与 README，从 README 顶部的 Logo / 项目中筛选，
//     没有则退回仓库 homepage 的站点 favicon，再没有则退回作者头像；
//   - 设置 primary（project 默认 / author）决定哪一个当订阅大图标，另一个缩成
//     订阅图标右下角的小徽标。
package githubavatar

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/kue02/krss/sdk/model"
	"github.com/kue02/krss/sdk/plugin"
)

const (
	pluginID           = "githubavatar"
	pluginVersion      = "0.1.1"
	settingKeyPrimary  = "primary"
	primaryProject     = "project"
	primaryAuthor      = "author"
	avatarSuccessTTL   = 24 * time.Hour
	avatarNotFoundTTL  = time.Hour
	avatarRateLimitTTL = 5 * time.Minute
)

// githubUserPattern GitHub 账号名：字母、数字、连字符。
var githubUserPattern = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

// githubRepoPattern GitHub 仓库名：字母、数字、点、下划线、连字符。
var githubRepoPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// reservedPaths 不是账号名的保留一级路径（github.com 的功能页）。
var reservedPaths = map[string]struct{}{
	"features": {}, "topics": {}, "collections": {}, "events": {}, "explore": {},
	"marketplace": {}, "pricing": {}, "settings": {}, "organizations": {}, "sponsors": {},
	"about": {}, "login": {}, "join": {}, "notifications": {}, "new": {}, "search": {},
	"trending": {}, "apps": {}, "codespaces": {}, "security": {}, "enterprise": {},
	"team": {}, "contact": {},
}

// Host 插件用到的宿主通道能力（生产环境是 *sdk.Host；测试注入 fake）。
type Host interface {
	Usable() bool
	Net(ctx context.Context, req plugin.NetRequest) (plugin.NetResponse, error)
}

// avatarCacheEntry 单个 owner/repo 的项目头像解析结果缓存。
type avatarCacheEntry struct {
	avatar    string
	expiresAt time.Time
}

// Plugin githubavatar 插件实例。持有宿主通道、设置存储与 repo 解析缓存。
type Plugin struct {
	mu       sync.Mutex
	host     Host
	settings plugin.SettingsStore
	cache    map[string]avatarCacheEntry
}

// New 创建插件实例；host 传 nil 或宿主通道不可用时只返回作者头像。
func New(host Host) *Plugin {
	return &Plugin{host: host, cache: make(map[string]avatarCacheEntry)}
}

// 编译期断言：同时实现 FeedIconProvider 与可选的 FeedIconWithBadgeProvider。
var (
	_ plugin.FeedIconProvider          = (*Plugin)(nil)
	_ plugin.FeedIconWithBadgeProvider = (*Plugin)(nil)
	_ plugin.SettingsReceiver          = (*Plugin)(nil)
)

// ConfigureSettings 注入 SDK 管理的设置存储（外部插件 settings.json）。
func (p *Plugin) ConfigureSettings(store plugin.SettingsStore) {
	p.mu.Lock()
	p.settings = store
	p.mu.Unlock()
}

// Meta 插件元信息。
func (p *Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:          pluginID,
		Name:        "GitHub 头像",
		Description: "显示 GitHub 作者头像与仓库项目头像，可选哪个为主头像、另一个作订阅角标",
		Version:     pluginVersion,
		Builtin:     false,
		Transport:   plugin.TransportHTTP,
		// DefaultEnabled 留 nil = 默认启用。
	}
}

// ID 插件 id。
func (p *Plugin) ID() string { return pluginID }

// Actions 无。
func (p *Plugin) Actions() []plugin.Action { return nil }

// SettingsSections 无（设置在 manifest settings.schema 里声明）。
func (p *Plugin) SettingsSections() []plugin.SettingsSection { return nil }

// EntryProcessors 无。
func (p *Plugin) EntryProcessors() []plugin.EntryProcessor { return nil }

// FetchClassifiers 无。
func (p *Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// FeedIcon 兼容旧扩展点：只返回当前主头像 URL。
func (p *Plugin) FeedIcon(ctx context.Context, feed model.Feed) (string, error) {
	res, err := p.resolveFeedIcon(ctx, feed)
	if err != nil {
		return "", err
	}
	return res.Icon, nil
}

// FeedIconWithBadge 返回主头像与可选小徽标 URL：
//   - primary=project（默认）：项目头像为主，作者头像作小徽标；
//   - primary=author：作者头像为主，项目头像作小徽标；
//   - 项目头像不可用（组织仓库 / 扫描不到）或两者相同：只返回作者大头像，无徽标。
func (p *Plugin) FeedIconWithBadge(ctx context.Context, feed model.Feed) (plugin.FeedIconResult, error) {
	return p.resolveFeedIcon(ctx, feed)
}

func (p *Plugin) resolveFeedIcon(ctx context.Context, feed model.Feed) (plugin.FeedIconResult, error) {
	target, ok := githubTargetFromFeed(feed)
	if !ok {
		return plugin.FeedIconResult{}, nil
	}
	author := authorAvatarURL(target.Owner)
	if target.Repo == "" {
		// 用户级 Atom：只有作者头像，没有仓库项目图。
		return plugin.FeedIconResult{Icon: author}, nil
	}
	project := p.projectAvatar(ctx, feed.ID, target.Owner, target.Repo)
	if project == "" || project == author {
		return plugin.FeedIconResult{Icon: author}, nil
	}
	if p.primaryAvatar(ctx) == primaryAuthor {
		return plugin.FeedIconResult{Icon: author, BadgeIcon: project}, nil
	}
	return plugin.FeedIconResult{Icon: project, BadgeIcon: author}, nil
}

// primaryAvatar 读取 primary 设置，缺省 / 非法值按 project。
func (p *Plugin) primaryAvatar(ctx context.Context) string {
	p.mu.Lock()
	store := p.settings
	p.mu.Unlock()
	v := strings.ToLower(strings.TrimSpace(plugin.Settings{PluginID: pluginID, Store: store}.Get(ctx, settingKeyPrimary)))
	if v == primaryAuthor {
		return primaryAuthor
	}
	return primaryProject
}

// authorAvatarURL GitHub 作者/组织头像地址（统一 120px）。
func authorAvatarURL(owner string) string {
	return "https://avatars.githubusercontent.com/" + url.PathEscape(owner) + "?s=120"
}

// githubTarget 从订阅 URL 解析出的 GitHub 目标。
type githubTarget struct {
	Owner string
	Repo  string // 空 = 用户级 Atom；非空 = 仓库级 Atom
}

// githubTargetFromFeed 依次尝试 feed.URL 与 feed.SiteURL。
func githubTargetFromFeed(feed model.Feed) (githubTarget, bool) {
	candidates := []string{feed.URL}
	if feed.SiteURL != nil {
		candidates = append(candidates, *feed.SiteURL)
	}
	for _, raw := range candidates {
		if target, ok := parseGitHubTarget(raw); ok {
			return target, true
		}
	}
	return githubTarget{}, false
}

// parseGitHubTarget 解析 github.com 的 Atom 订阅路径；不匹配返回 false。
//
// 支持的形态：
//   - /{user}.atom → Owner=user, Repo=""（仅作者头像）；
//   - /{user}/{repo}/releases.atom、/{user}/{repo}/commits/{branch}.atom、
//     /{user}/{repo}/tags.atom、/{user}/{repo}/discussions.atom 等 → Owner=user, Repo=repo；
//   - /{user}/{repo}.atom → 同样识别为仓库（若仓库不存在会自动回退作者头像）。
func parseGitHubTarget(raw string) (githubTarget, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return githubTarget{}, false
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return githubTarget{}, false
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return githubTarget{}, false
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "github.com" && host != "www.github.com" {
		return githubTarget{}, false
	}
	path := strings.Trim(parsed.Path, "/")
	if !strings.HasSuffix(path, ".atom") {
		return githubTarget{}, false
	}
	parts := strings.Split(path, "/")
	if len(parts) == 0 {
		return githubTarget{}, false
	}
	owner := parts[0]
	if len(parts) == 1 {
		// /{user}.atom
		owner = strings.TrimSuffix(owner, ".atom")
		if !validOwner(owner) {
			return githubTarget{}, false
		}
		return githubTarget{Owner: owner}, true
	}
	if !validOwner(owner) {
		return githubTarget{}, false
	}
	repo := strings.TrimSuffix(parts[1], ".atom")
	if repo == "" || repo == "." || repo == ".." || !githubRepoPattern.MatchString(repo) {
		return githubTarget{}, false
	}
	return githubTarget{Owner: owner, Repo: repo}, true
}

func validOwner(owner string) bool {
	if owner == "" || !githubUserPattern.MatchString(owner) {
		return false
	}
	_, reserved := reservedPaths[strings.ToLower(owner)]
	return !reserved
}

// cachedProjectAvatar 取 repo 缓存（未过期才算命中）。
func (p *Plugin) cachedProjectAvatar(key string) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	entry, ok := p.cache[key]
	if !ok || time.Now().After(entry.expiresAt) {
		return "", false
	}
	return entry.avatar, true
}

func (p *Plugin) storeProjectAvatar(key, avatar string, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cache == nil {
		p.cache = make(map[string]avatarCacheEntry)
	}
	p.cache[key] = avatarCacheEntry{avatar: avatar, expiresAt: time.Now().Add(ttl)}
}
