package githubavatar

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/kue02/krss/sdk/plugin"
)

// repoMeta GitHub GET /repos/{owner}/{repo} 里本插件用到的字段。
type repoMeta struct {
	Owner struct {
		Type string `json:"type"`
	} `json:"owner"`
	DefaultBranch string `json:"default_branch"`
	Homepage      string `json:"homepage"`
	FullName      string `json:"full_name"`
}

// readmePayload GitHub GET /repos/{owner}/{repo}/readme（application/vnd.github+json）的返回。
type readmePayload struct {
	Content  string `json:"content"`
	Encoding string `json:"encoding"`
}

// hostClient 返回当前宿主通道（可能为 nil）。
func (p *Plugin) hostClient() Host {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.host
}

// projectAvatar 解析仓库的项目头像；宿主不可用 / 出错 / 找不到时返回空串（调用方回退作者头像）。
// 结果按 owner/repo 缓存（成功 24h；404 1h；限流 5m），避免图标回填 / 设置切换重复打 GitHub API。
func (p *Plugin) projectAvatar(ctx context.Context, feedID int64, owner, repo string) string {
	key := strings.ToLower(owner + "/" + repo)
	if avatar, ok := p.cachedProjectAvatar(key); ok {
		return avatar
	}
	h := p.hostClient()
	if h == nil || !h.Usable() {
		return ""
	}
	avatar, ttl, err := fetchProjectAvatar(ctx, h, feedID, owner, repo)
	if err != nil {
		return ""
	}
	p.storeProjectAvatar(key, avatar, ttl)
	return avatar
}

// fetchProjectAvatar 调 GitHub API 解析单个仓库的项目头像。
// 返回的 ttl 表示「不管是空还是有值」都缓存多久（0 = 不缓存，下次重试）。
func fetchProjectAvatar(ctx context.Context, h Host, feedID int64, owner, repo string) (string, time.Duration, error) {
	status, body, err := githubAPIGet(ctx, h, feedID, fmt.Sprintf("https://api.github.com/repos/%s/%s", url.PathEscape(owner), url.PathEscape(repo)))
	if err != nil {
		return "", 0, err
	}
	switch status {
	case http.StatusOK:
		// 继续解析
	case http.StatusNotFound, http.StatusGone:
		// 仓库可能已改名 / 删除：回退作者头像并缓存一段时间。
		return "", avatarNotFoundTTL, nil
	case http.StatusForbidden, http.StatusTooManyRequests:
		// 未认证 GitHub API 限流（60 次/小时/IP）或临时拒绝：短缓存，稍后自动重试。
		return "", avatarRateLimitTTL, nil
	default:
		return "", 0, fmt.Errorf("github repo api status %d", status)
	}
	var meta repoMeta
	if err := json.Unmarshal([]byte(body), &meta); err != nil {
		return "", 0, err
	}
	// 组织仓库：owner 头像本身就是组织/项目 Logo，直接作为项目头像（与作者头像相同 → 宿主不显示徽标）。
	if strings.EqualFold(strings.TrimSpace(meta.Owner.Type), "Organization") {
		return authorAvatarURL(owner), avatarSuccessTTL, nil
	}
	branch := strings.TrimSpace(meta.DefaultBranch)
	if branch == "" {
		branch = "main"
	}
	// 个人仓库：扫 README 找项目 Logo。
	if readme := fetchReadme(ctx, h, feedID, owner, repo); readme != "" {
		if logo := findProjectLogo(readme, owner, repo, branch); logo != "" {
			return logo, avatarSuccessTTL, nil
		}
	}
	// 没有 README Logo：退回仓库主页（homepage）的站点 favicon。
	if favicon := homepageFaviconURL(meta.Homepage); favicon != "" {
		return favicon, avatarSuccessTTL, nil
	}
	// 都没有：回退作者头像（返回空串由调用方处理）。
	return "", avatarSuccessTTL, nil
}

// githubAPIGet 经宿主代抓发一次 GitHub REST GET（Accept: application/vnd.github+json）。
func githubAPIGet(ctx context.Context, h Host, feedID int64, target string) (int, string, error) {
	resp, err := h.Net(ctx, plugin.NetRequest{
		URL:    target,
		Method: http.MethodGet,
		Headers: map[string]string{
			"Accept":     "application/vnd.github+json",
			"User-Agent": "krss-githubavatar",
		},
		FeedID: feedID,
	})
	if err != nil {
		return 0, "", err
	}
	return resp.Status, resp.Body, nil
}

// fetchReadme 读取仓库默认分支的 README 正文；失败 / 不存在返回空串。
func fetchReadme(ctx context.Context, h Host, feedID int64, owner, repo string) string {
	status, body, err := githubAPIGet(ctx, h, feedID, fmt.Sprintf("https://api.github.com/repos/%s/%s/readme", url.PathEscape(owner), url.PathEscape(repo)))
	if err != nil || status != http.StatusOK {
		return ""
	}
	var payload readmePayload
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		return ""
	}
	if !strings.EqualFold(payload.Encoding, "base64") && payload.Encoding != "" {
		return ""
	}
	cleaned := strings.NewReplacer("\n", "", "\r", "").Replace(payload.Content)
	raw, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		return ""
	}
	return string(raw)
}

// homepageFaviconURL 把仓库 homepage 转成 Google S2 favicon 地址；不是有效独立站点返回空串。
func homepageFaviconURL(homepage string) string {
	homepage = strings.TrimSpace(homepage)
	if homepage == "" {
		return ""
	}
	if !strings.Contains(homepage, "://") {
		homepage = "https://" + homepage
	}
	parsed, err := url.Parse(homepage)
	if err != nil {
		return ""
	}
	host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	if host == "" || host == "github.com" || host == "www.github.com" {
		return ""
	}
	return "https://www.google.com/s2/favicons?domain=" + url.QueryEscape(host) + "&sz=128"
}
