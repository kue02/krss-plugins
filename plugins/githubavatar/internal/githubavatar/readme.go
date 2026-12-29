package githubavatar

import (
	"html"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// readmeScanLimit README 只扫前 256KB：Logo 都在顶部，大仓库 README 后半段多是文档截图。
const readmeScanLimit = 256 << 10

var (
	// Markdown 行内图片：![alt](url "title")；alt 允许嵌套一层的方括号（如 [![alt](img)](link) 的内层）。
	mdInlineImageRe = regexp.MustCompile(`!\[([^\]]*)\]\(\s*<?([^)\s>]+)>?\s*("[^"]*"|'[^']*')?\s*\)`)
	// Markdown 引用式图片：![alt][id]
	mdRefImageRe = regexp.MustCompile(`!\[([^\]]*)\]\[([^\]]*)\]`)
	// Markdown 引用定义：[id]: url "title"
	mdRefDefRe = regexp.MustCompile(`(?m)^\s{0,3}\[([^\]]+)\]:\s*<?([^\s>]+)>?`)
	// HTML <img ...>
	htmlImgTagRe = regexp.MustCompile(`(?is)<img\b[^>]*>`)
	htmlAttrRe   = regexp.MustCompile(`(?is)([a-zA-Z_:][-a-zA-Z0-9_:.]*)\s*=\s*("([^"]*)"|'([^']*)'|([^\s"'=<>]+))`)
)

type readmeImage struct {
	url    string
	alt    string
	width  int
	height int
	pos    int
	index  int
}

// findProjectLogo 从 README 原文里找最像「项目 Logo / 图标」的图片并返回可直接下载的 URL。
// 过滤徽章、截图、banner；按 alt/文件名关键字、svg、靠前位置打分，要求有正向信号且分数 >= 4。
func findProjectLogo(raw, owner, repo, branch string) string {
	if len(raw) > readmeScanLimit {
		raw = raw[:readmeScanLimit]
	}
	images := extractReadmeImages(raw)
	bestScore := 0
	bestURL := ""
	for _, img := range images {
		resolved, ok := resolveReadmeImageURL(img.url, owner, repo, branch)
		if !ok {
			continue
		}
		score, ok := scoreReadmeImage(img, resolved)
		if !ok || score < 4 {
			continue
		}
		if score > bestScore {
			bestScore = score
			bestURL = resolved
		}
	}
	return bestURL
}

// extractReadmeImages 提取 Markdown / HTML 图片及引用式图片，按在 README 中出现的先后排序。
func extractReadmeImages(raw string) []readmeImage {
	var out []readmeImage
	seen := make(map[string]bool)
	add := func(pos int, alt, u string, width, height int) {
		u = strings.TrimSpace(u)
		if u == "" {
			return
		}
		key := strconv.Itoa(pos) + "\x00" + u
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, readmeImage{url: u, alt: alt, width: width, height: height, pos: pos})
	}

	for _, m := range mdInlineImageRe.FindAllStringSubmatchIndex(raw, -1) {
		alt := raw[m[2]:m[3]]
		u := raw[m[4]:m[5]]
		add(m[0], alt, u, 0, 0)
	}

	// 引用式：先收集定义，再按使用位置加入。
	refs := make(map[string]string)
	for _, m := range mdRefDefRe.FindAllStringSubmatch(raw, -1) {
		id := strings.ToLower(strings.TrimSpace(m[1]))
		if _, exists := refs[id]; !exists {
			refs[id] = strings.TrimSpace(m[2])
		}
	}
	if len(refs) > 0 {
		for _, m := range mdRefImageRe.FindAllStringSubmatchIndex(raw, -1) {
			alt := raw[m[2]:m[3]]
			id := raw[m[4]:m[5]]
			if strings.TrimSpace(id) == "" {
				id = alt
			}
			if u, ok := refs[strings.ToLower(strings.TrimSpace(id))]; ok {
				add(m[0], alt, u, 0, 0)
			}
		}
	}

	for _, m := range htmlImgTagRe.FindAllStringIndex(raw, -1) {
		tag := raw[m[0]:m[1]]
		attrs := parseHTMLAttrs(tag)
		src := attrs["src"]
		if src == "" {
			src = firstSrcsetURL(attrs["srcset"])
		}
		if src == "" {
			continue
		}
		width, _ := parseDimension(attrs["width"])
		height, _ := parseDimension(attrs["height"])
		add(m[0], attrs["alt"], src, width, height)
	}

	sort.SliceStable(out, func(i, j int) bool { return out[i].pos < out[j].pos })
	for i := range out {
		out[i].index = i
	}
	return out
}

func parseHTMLAttrs(tag string) map[string]string {
	attrs := make(map[string]string)
	for _, m := range htmlAttrRe.FindAllStringSubmatch(tag, -1) {
		name := strings.ToLower(m[1])
		value := m[3]
		if value == "" {
			value = m[4]
		}
		if value == "" {
			value = m[5]
		}
		if name == "img" {
			continue
		}
		if _, exists := attrs[name]; !exists {
			attrs[name] = value
		}
	}
	return attrs
}

func firstSrcsetURL(srcset string) string {
	for _, part := range strings.Split(srcset, ",") {
		fields := strings.Fields(strings.TrimSpace(part))
		if len(fields) > 0 && fields[0] != "" {
			return fields[0]
		}
	}
	return ""
}

func parseDimension(v string) (int, bool) {
	v = strings.TrimSpace(strings.ToLower(v))
	v = strings.TrimSuffix(v, "px")
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

// resolveReadmeImageURL 把 README 里的图片地址解析成可下载 URL：相对路径拼到
// raw.githubusercontent.com/{owner}/{repo}/{branch}/，GitHub blob/raw 链接转 raw。
func resolveReadmeImageURL(raw, owner, repo, branch string) (string, bool) {
	raw = html.UnescapeString(strings.TrimSpace(raw))
	raw = strings.Trim(raw, "<>")
	if raw == "" {
		return "", false
	}
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "data:") || strings.HasPrefix(lower, "javascript:") {
		return "", false
	}
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	if !strings.Contains(raw, "://") {
		// 相对路径：去掉 query / fragment 后 clean，query 保留。
		rel := raw
		query := ""
		if i := strings.IndexAny(rel, "?#"); i >= 0 {
			query = rel[i:]
			rel = rel[:i]
		}
		rel = strings.ReplaceAll(rel, " ", "%20")
		rel = strings.TrimPrefix(rel, "/")
		rel = path.Clean(rel)
		if rel == "." || rel == "" || strings.HasPrefix(rel, "../") {
			return "", false
		}
		return "https://raw.githubusercontent.com/" + owner + "/" + repo + "/" + branch + "/" + rel + query, true
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "github.com" || host == "www.github.com" {
		parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
		// /{owner}/{repo}/blob/{branch}/{path} 或 /{owner}/{repo}/raw/{branch}/{path}
		if len(parts) >= 5 && (parts[2] == "blob" || parts[2] == "raw") {
			out := "https://raw.githubusercontent.com/" + parts[0] + "/" + parts[1] + "/" + strings.Join(parts[3:], "/")
			if parsed.RawQuery != "" {
				out += "?" + parsed.RawQuery
			}
			return out, true
		}
	}
	return parsed.String(), true
}

var badgeHostSuffixes = []string{
	"shields.io", "badge.fury.io", "badgen.net", "badgesize.io", "codecov.io", "coveralls.io",
	"travis-ci.org", "travis-ci.com", "circleci.com", "codeclimate.com", "sonarcloud.io",
	"pepy.tech", "readthedocs.org", "readthedocs.io", "star-history.com", "contrib.rocks",
	"opencollective.com", "snyk.io", "codacy.com", "deepsource.io", "goreportcard.com",
	"bestpractices.dev", "securityscorecards.dev", "david-dm.org", "packagephobia.com",
	"bundlephobia.com", "libraries.io", "isitmaintained.com", "firsttimersonly.com",
	"cla-assistant.io", "allcontributors.org", "crowdin.com", "weblate.org", "discordapp.com",
}

func isBadgeURL(host, lowerPath string) bool {
	for _, suffix := range badgeHostSuffixes {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return true
		}
	}
	if strings.Contains(host, "shields.io") || strings.Contains(host, "badgen") || strings.Contains(lowerPath, "/badge") || strings.Contains(lowerPath, "/badges/") {
		return true
	}
	if (host == "github.com" || host == "www.github.com") && (strings.Contains(lowerPath, "/actions/workflows/") || strings.Contains(lowerPath, "/workflows/")) {
		return true
	}
	return false
}

// isAvatarOrSponsorAsset 排除 README 里常见的非项目 Logo 图片：
//   - GitHub 用户头像（avatars.githubusercontent.com、github.com/{user}.png，如赞助者墙）；
//   - 赞助 / 致谢 / 贡献者目录下的图片（/assets/thanks/depot-logo.svg 之类）。
func isAvatarOrSponsorAsset(host, lowerPath string) bool {
	if host == "avatars.githubusercontent.com" {
		return true
	}
	if host == "github.com" || host == "www.github.com" {
		trimmed := strings.Trim(lowerPath, "/")
		if !strings.Contains(trimmed, "/") && strings.HasSuffix(trimmed, ".png") {
			return true // github.com/{user}.png = 用户头像
		}
	}
	segments := strings.Split(strings.Trim(lowerPath, "/"), "/")
	for _, seg := range segments[:max(0, len(segments)-1)] {
		switch seg {
		case "thanks", "sponsor", "sponsors", "sponsored", "backers", "partners", "contributors", "supporters":
			return true
		}
	}
	return false
}

var allowedLogoExts = map[string]bool{
	".svg": true, ".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".gif": true, ".ico": true,
}

var positiveKeywords = []string{
	"logo", "icon", "brand", "mark", "emblem", "symbol", "mascot", "avatar", "appicon", "app-icon", "wordmark",
}

var strongNegativeNameKeywords = []string{
	"screenshot", "screen-shot", "screen_shot", "screencast", "demo", "preview", "example", "sample",
	"showcase", "banner", "hero", "cover", "thumbnail", "social-preview", "socialpreview", "og-image",
	"ogimage", "wordmark-wide", "splash",
}

var negativeTextKeywords = []string{
	"badge", "shield", "build", "ci status", "coverage", "license", "version", "download", "test",
	"status", "release", "discord", "telegram", "twitter", "sponsor", "funding", "donate", "chat",
	"stars", "star history", "contributors", "npm", "pypi", "crates", "docker", "goreport", "quality",
	"score", "pipeline", "workflow", "deploy", "docs", "documentation", "changelog",
}

func containsAny(s string, keywords []string) bool {
	for _, k := range keywords {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

func scoreReadmeImage(img readmeImage, resolved string) (int, bool) {
	parsed, err := url.Parse(resolved)
	if err != nil {
		return 0, false
	}
	host := strings.ToLower(parsed.Hostname())
	lowerPath := strings.ToLower(parsed.Path)
	if isBadgeURL(host, lowerPath) || isAvatarOrSponsorAsset(host, lowerPath) {
		return 0, false
	}
	ext := strings.ToLower(path.Ext(path.Base(lowerPath)))
	if ext == "" || !allowedLogoExts[ext] {
		return 0, false
	}
	base := path.Base(lowerPath)
	stem := strings.ToLower(strings.TrimSuffix(base, ext))
	alt := strings.ToLower(strings.TrimSpace(img.alt))
	if strings.Contains(alt, "user avatar") {
		return 0, false
	}
	if containsAny(stem, strongNegativeNameKeywords) {
		return 0, false
	}
	positiveAlt := containsAny(alt, positiveKeywords)
	positiveName := containsAny(stem, positiveKeywords)
	if !positiveAlt && !positiveName {
		// 没有任何 Logo 语义信号：宁可不用，也不要拿文档配图 / 图表当项目头像。
		return 0, false
	}
	// 徽章类 alt（如 "build | coverage"）即便文件名带 icon 也排掉。
	if containsAny(alt, negativeTextKeywords) && !positiveAlt {
		return 0, false
	}
	score := 0
	if positiveAlt {
		score += 3
	}
	if positiveName {
		score += 3
	}
	switch stem {
	case "logo", "logo-dark", "logo-light", "logo-white", "logo-black", "logo-color", "icon", "favicon",
		"appicon", "app-icon", "avatar", "brand", "mark", "emblem", "logo-mark":
		score += 2
	}
	switch ext {
	case ".svg":
		score += 2
	case ".png", ".webp":
		score += 1
	}
	if img.index < 5 {
		// 越靠前加分越多（第 0 张 +5，第 4 张 +1，第 5 张起不加分）。
		score += 5 - img.index
	}
	if img.width > 0 && img.width <= 320 {
		score += 1
	}
	if img.height > 0 && img.height <= 320 {
		score += 1
	}
	if img.width > 600 || img.height > 600 {
		score -= 3
	}
	return score, true
}
