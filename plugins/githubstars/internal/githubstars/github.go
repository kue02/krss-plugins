// Package githubstars GitHub 星标收藏插件。
//
// 两个范围：星标仓库（/user/starred）与星标 Gist（/gists/starred）；出网经宿主
// 代抓（Host.Net），插件不直连。最新 release 经插件 KV（release_cache）增量缓存。
package githubstars

import (
	"encoding/json"
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/kue02/krss/sdk/model"
	"github.com/kue02/krss/sdk/plugin"
)

const (
	// apiBase GitHub REST 接口基址。
	apiBase = "https://api.github.com"
	// pageSize 每页仓库 / Gist 数（GitHub 单页上限 100）。
	pageSize = 100
	// releaseCacheCollection 最新 release 缓存的 KV collection。
	releaseCacheCollection = "release_cache"
	// releaseMaxPerRound 每轮同步最多补充查询最新 release 的仓库数（一页仓库一轮补齐）。
	releaseMaxPerRound = 100
	// releaseConcurrency release 补充查询并发度。
	releaseConcurrency = 12
)

// ghRepo GitHub 星标仓库对象（REST /user/starred 元素；star+json 下嵌套 repo）。
type ghRepo struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	FullName    string   `json:"full_name"`
	HTMLURL     string   `json:"html_url"`
	Description string   `json:"description"`
	Language    string   `json:"language"`
	Topics      []string `json:"topics"`
	Stars       int      `json:"stargazers_count"`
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

// starredEntry star+json 下的元素：starred_at + repo 嵌套。
type starredEntry struct {
	StarredAt string `json:"starred_at"`
	Repo      ghRepo `json:"repo"`
}

// ghGistFile Gist 单个文件。
type ghGistFile struct {
	Filename string `json:"filename"`
	Language string `json:"language"`
	Content  string `json:"content"`
}

// ghGist GitHub 星标 Gist 对象。
type ghGist struct {
	ID          string                `json:"id"`
	Description string                `json:"description"`
	HTMLURL     string                `json:"html_url"`
	UpdatedAt   string                `json:"updated_at"`
	Owner       ghRepoOwner           `json:"owner"`
	Files       map[string]ghGistFile `json:"files"`
}

// ghRepoOwner 仓库 / Gist 属主。
type ghRepoOwner struct {
	Login     string `json:"login"`
	HTMLURL   string `json:"html_url"`
	AvatarURL string `json:"avatar_url"`
}

// ghReleaseAsset release 资产（文件名 + MIME 用于平台识别）。
type ghReleaseAsset struct {
	Name        string `json:"name"`
	ContentType string `json:"content_type"`
}

// releaseCache 最新 release 的增量缓存值。
type releaseCache struct {
	PushedAt    string   `json:"pushedAt"`
	Tag         string   `json:"tag"`
	TagURL      string   `json:"tagUrl"`
	PublishedAt string   `json:"publishedAt"`
	Platforms   []string `json:"platforms,omitempty"`
}

// languageColor 插件内置常用语言色表（GitHub linguist 常用色，未收录不给色）。
var languageColor = map[string]string{
	"Go":          "#00ADD8",
	"JavaScript":  "#F1E05A",
	"TypeScript":  "#3178C6",
	"Python":      "#3572A5",
	"Rust":        "#DEA584",
	"Java":        "#B07219",
	"C":           "#555555",
	"C++":         "#F34B7D",
	"HTML":        "#E34C26",
	"CSS":         "#563D7C",
	"Shell":       "#89E051",
	"Swift":       "#F05138",
	"Objective-C": "#438EFF",
	"Kotlin":      "#A7B7E7",
	"Ruby":        "#701516",
	"PHP":         "#4F5D95",
	"SQL":         "#E38C00",
	"Vue":         "#41B883",
	"R Markdown":  "#4080C3",
	"Dart":        "#00B4AB",
	"Lua":         "#000080",
	"Zig":         "#EC9128",
	"Haskell":     "#5E5088",
	"Scala":       "#DC322F",
}

// licenseValid NOASSERTION / 空 不算有效协议标识。
func licenseValid(spdx, name string) string {
	v := strings.TrimSpace(spdx)
	if v == "" || strings.EqualFold(v, "NOASSERTION") {
		v = strings.TrimSpace(name)
		if v == "" || strings.EqualFold(v, "NOASSERTION") {
			return ""
		}
	}
	return v
}

// repoToItem 把仓库对象映射为宿主收藏条目；release 缓存结果由调用方回填 Stats。
func repoToItem(repo ghRepo) plugin.FavoriteItem {
	fullName := strings.TrimSpace(repo.FullName)
	if fullName == "" {
		fullName = strings.TrimSpace(repo.Owner.Login) + "/" + strings.TrimSpace(repo.Name)
	}
	license := licenseValid(repo.License.SPDXID, repo.License.Name)
	updated := strings.TrimSpace(repo.PushedAt)
	if updated == "" {
		updated = strings.TrimSpace(repo.UpdatedAt)
	}
	meta, _ := json.Marshal(map[string]string{
		"type":  "repo",
		"repo":  fullName,
		"owner": repo.Owner.Login,
	})
	item := plugin.FavoriteItem{
		ID:        fullName,
		Title:     fullName,
		URL:       repo.HTMLURL,
		Author:    repo.Owner.Login,
		AuthorURL: repo.Owner.HTMLURL,
		Summary:   strings.TrimSpace(repo.Description),
		ImageURL:  repo.Owner.AvatarURL,
		// GitHub 仓库 / Gist 均作为文章条目展示（不依赖宿主按链接自动分类）。
		Kind: model.FavoriteKindArticle,
		Meta: string(meta),
		Stats: &plugin.FavoriteStats{
			Language:      repo.Language,
			LanguageColor: languageColor[strings.TrimSpace(repo.Language)],
			HasStars:      true,
			Stars:         repo.Stars,
			License:       license,
			UpdatedAt:     updated,
		},
	}
	return item
}

// gistFiles 取出 Gist 文件名列表与首个文件语言。
func gistFiles(g ghGist) ([]ghGistFile, string) {
	files := make([]ghGistFile, 0, len(g.Files))
	for _, f := range g.Files {
		files = append(files, f)
	}
	firstLang := ""
	if len(files) > 0 {
		firstLang = strings.TrimSpace(files[0].Language)
	}
	return files, firstLang
}

// gistToItem 把 Gist 对象映射为宿主收藏条目。
func gistToItem(g ghGist) plugin.FavoriteItem {
	files, firstLang := gistFiles(g)
	names := make([]string, 0, len(files))
	for _, f := range files {
		if n := strings.TrimSpace(f.Filename); n != "" {
			names = append(names, n)
		}
	}
	title := strings.TrimSpace(g.Description)
	if title == "" && len(names) > 0 {
		title = names[0]
	}
	summary := strings.Join(names, ", ")
	meta, _ := json.Marshal(map[string]string{
		"type": "gist",
		"gist": g.ID,
	})
	return plugin.FavoriteItem{
		ID:        g.ID,
		Title:     title,
		URL:       g.HTMLURL,
		Author:    g.Owner.Login,
		AuthorURL: g.Owner.HTMLURL,
		ImageURL:  g.Owner.AvatarURL,
		Summary:   summary,
		Kind:      model.FavoriteKindArticle,
		Meta:      string(meta),
		Stats: &plugin.FavoriteStats{
			Language:      firstLang,
			LanguageColor: languageColor[firstLang],
			UpdatedAt:     strings.TrimSpace(g.UpdatedAt),
		},
	}
}

// repoOwnerName 从 full_name（owner/repo）拆出 owner 与 repo。
func repoOwnerName(fullName string) (owner, repo string) {
	owner, repo, _ = strings.Cut(strings.TrimSpace(fullName), "/")
	return owner, repo
}

// requireNonEmpty 统一缺字段错误。
func requireNonEmpty(v, what string) error {
	if strings.TrimSpace(v) == "" {
		return fmt.Errorf("github 条目缺少 %s", what)
	}
	return nil
}

// gistFilesHTML 把 Gist 各文件按文件名分节拼成可读 HTML（代码块转义）。
func gistFilesHTML(g ghGist) string {
	var b strings.Builder
	for _, f := range gistFilesOrdered(g) {
		name := strings.TrimSpace(f.Filename)
		if name == "" {
			name = f.Language
		}
		b.WriteString("<section><h3>")
		b.WriteString(html.EscapeString(name))
		b.WriteString("</h3><pre><code>")
		b.WriteString(html.EscapeString(f.Content))
		b.WriteString("</code></pre></section>")
	}
	return b.String()
}

// gistFilesOrdered 稳定输出文件顺序。
func gistFilesOrdered(g ghGist) []ghGistFile {
	files := make([]ghGistFile, 0, len(g.Files))
	for _, f := range g.Files {
		files = append(files, f)
	}
	return files
}

// nowUnix 当前 epoch 秒（便于测试替换）。
func nowUnix() int64 { return time.Now().Unix() }
