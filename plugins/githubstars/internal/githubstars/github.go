// Package githubstars GitHub 星标收藏插件。
//
// 两种订阅形态：登录账号自己的 Star（凭证 token），或公开用户的 Star（公开主页账号）。
// 出网经宿主代抓（Host.Net），插件不直连。
package githubstars

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

const (
	// apiBase GitHub REST 接口基址。
	apiBase = "https://api.github.com"
	// pageSize 每页仓库数（GitHub 单页上限 100）。
	pageSize = 100
)

// ghRepo GitHub 星标仓库对象（REST /users/:user/starred 元素）。
type ghRepo struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	FullName    string `json:"full_name"`
	HTMLURL     string `json:"html_url"`
	Description string `json:"description"`
	Language    string `json:"language"`
	Stars       int    `json:"stargazers_count"`
	License     struct {
		SPDXID string `json:"spdx_id"`
		Name   string `json:"name"`
	} `json:"license"`
	Owner struct {
		Login     string `json:"login"`
		HTMLURL   string `json:"html_url"`
		AvatarURL string `json:"avatar_url"`
	} `json:"owner"`
	UpdatedAt string `json:"updated_at"`
	PushedAt  string `json:"pushed_at"`
}

// ghUser GitHub 用户对象（/users/:login）。
type ghUser struct {
	Login     string `json:"login"`
	Name      string `json:"name"`
	HTMLURL   string `json:"html_url"`
	AvatarURL string `json:"avatar_url"`
	ID        int64  `json:"id"`
}

// repoToItem 把仓库对象映射为宿主收藏条目。
func repoToItem(repo ghRepo) (plugin.FavoriteItem, error) {
	fullName := strings.TrimSpace(repo.FullName)
	if fullName == "" {
		fullName = strings.TrimSpace(repo.Owner.Login) + "/" + strings.TrimSpace(repo.Name)
	}
	if strings.TrimSpace(fullName) == "" {
		return plugin.FavoriteItem{}, fmt.Errorf("github repo 缺少 full_name")
	}
	license := strings.TrimSpace(repo.License.SPDXID)
	if license == "" {
		license = strings.TrimSpace(repo.License.Name)
	}
	meta, _ := json.Marshal(map[string]string{
		"repo":  fullName,
		"owner": repo.Owner.Login,
	})
	updated := strings.TrimSpace(repo.PushedAt)
	if updated == "" {
		updated = strings.TrimSpace(repo.UpdatedAt)
	}
	return plugin.FavoriteItem{
		ID:        fullName,
		Title:     fullName,
		URL:       repo.HTMLURL,
		Author:    repo.Owner.Login,
		AuthorURL: repo.Owner.HTMLURL,
		Summary:   strings.TrimSpace(repo.Description),
		ImageURL:  repo.Owner.AvatarURL,
		Meta:      string(meta),
		Stats: &plugin.FavoriteStats{
			Language:  repo.Language,
			HasStars:  true,
			Stars:     repo.Stars,
			License:   license,
			UpdatedAt: updated,
		},
	}, nil
}

var (
	// loginPattern GitHub 用户名：字母数字开头，可含连字符，最长 39。
	loginPattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)
	// githubURLPattern 从主页链接里提取用户名。
	githubURLPattern = regexp.MustCompile(`github\.com/([A-Za-z0-9](?:[A-Za-z0-9-]{0,38}))`)
)

// parseLogin 解析用户输入（主页链接 / @login / 裸 login）为 GitHub 用户名。
func parseLogin(input string) (string, error) {
	raw := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(input), "@"))
	if raw == "" {
		return "", fmt.Errorf("请输入 GitHub 用户名或主页链接")
	}
	if m := githubURLPattern.FindStringSubmatch(raw); len(m) == 2 {
		return strings.TrimSpace(m[1]), nil
	}
	if i := strings.Index(raw, "/"); i > 0 {
		raw = raw[:i]
	}
	if !loginPattern.MatchString(raw) {
		return "", fmt.Errorf("不是合法的 GitHub 用户名：%s", input)
	}
	return raw, nil
}

// repoOwnerName 从 full_name（owner/repo）拆出 owner 与 repo。
func repoOwnerName(fullName string) (owner, repo string) {
	owner, repo, _ = strings.Cut(strings.TrimSpace(fullName), "/")
	return owner, repo
}
