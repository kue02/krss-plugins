package bilibilifavorites

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/mmcdole/gofeed"

	"github.com/kue02/krss/sdk/plugin"
)

// netGetter 宿主出网通道最小面。
type netGetter interface {
	Net(ctx context.Context, req plugin.NetRequest) (plugin.NetResponse, error)
}

// buildRSSHubURL 拼接 RSSHub 实例地址 + 路由（带 accessKey）。
func buildRSSHubURL(baseURL, accessKey, route string) (string, error) {
	base, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil || base.Scheme == "" || base.Host == "" {
		return "", fmt.Errorf("RSSHub 实例地址不正确: %s", baseURL)
	}
	routeURL, err := url.Parse(route)
	if err != nil {
		return "", err
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/" + strings.TrimLeft(routeURL.Path, "/")
	query := routeURL.Query()
	if accessKey != "" {
		query.Set("key", accessKey)
	}
	base.RawQuery = query.Encode()
	return base.String(), nil
}

// fetchRSSHubFeed 经宿主代抓 RSSHub 路由并解析为 feed。
func fetchRSSHubFeed(ctx context.Context, host netGetter, baseURL, accessKey, route string) (*gofeed.Feed, error) {
	feedURL, err := buildRSSHubURL(baseURL, accessKey, route)
	if err != nil {
		return nil, plugin.NewFavoriteError(plugin.FavoriteErrorOther, err.Error(), 0)
	}
	resp, err := host.Net(ctx, plugin.NetRequest{
		URL:     feedURL,
		Method:  http.MethodGet,
		Headers: map[string]string{"accept": "application/rss+xml, application/atom+xml, application/xml, text/xml, */*"},
	})
	if err != nil {
		return nil, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "RSSHub 拉取失败: "+err.Error(), 0)
	}
	if resp.Status < 200 || resp.Status >= 300 {
		return nil, plugin.NewFavoriteError(plugin.FavoriteErrorOther,
			fmt.Sprintf("RSSHub 路由 %s 返回 HTTP %d", route, resp.Status), 0)
	}
	feed, err := gofeed.NewParser().Parse(bytes.NewReader([]byte(resp.Body)))
	if err != nil {
		return nil, plugin.NewFavoriteError(plugin.FavoriteErrorOther, "解析 RSSHub 输出失败: "+err.Error(), 0)
	}
	return feed, nil
}

var htmlTagPattern = regexp.MustCompile(`(?s)<[^>]*>`)

// stripHTML 去标签并反转义 HTML 实体。
func stripHTML(raw string) string {
	text := html.UnescapeString(strings.TrimSpace(htmlTagPattern.ReplaceAllString(raw, " ")))
	return strings.Join(strings.Fields(text), " ")
}

// summarizeHTML 截取纯文本摘要。
func summarizeHTML(raw string, max int) string {
	text := stripHTML(raw)
	if len([]rune(text)) <= max {
		return text
	}
	runes := []rune(text)
	return strings.TrimSpace(string(runes[:max])) + "…"
}

// firstImageURL 从 HTML 正文里提取首张图片。
func firstImageURL(raw string) string {
	m := regexp.MustCompile(`(?i)<img[^>]+src=["']([^"']+)["']`)
	if match := m.FindStringSubmatch(raw); len(match) == 2 {
		return strings.TrimSpace(match[1])
	}
	return ""
}

// rssEntryToItem 把 RSSHub feed 条目映射为收藏条目。
func rssEntryToItem(sourceID, route string, entry *gofeed.Item) (plugin.FavoriteItem, bool) {
	if entry == nil {
		return plugin.FavoriteItem{}, false
	}
	link := strings.TrimSpace(entry.Link)
	if link == "" {
		return plugin.FavoriteItem{}, false
	}
	content := strings.TrimSpace(entry.Content)
	if content == "" {
		content = strings.TrimSpace(entry.Description)
	}
	cover := firstImageURL(content)
	if cover == "" && entry.Image != nil {
		cover = strings.TrimSpace(entry.Image.URL)
	}
	author := ""
	if entry.Author != nil {
		author = strings.TrimSpace(entry.Author.Name)
	}
	id := link
	if sum := sha1.Sum([]byte(link)); sum[0] != 0 {
		id = "public:" + sourceID + ":" + hex.EncodeToString(sum[:6])
	}
	meta, _ := json.Marshal(map[string]string{
		"origin": "rsshub",
		"route":  route,
		"link":   link,
	})
	item := plugin.FavoriteItem{
		ID:       id,
		Title:    strings.TrimSpace(entry.Title),
		URL:      link,
		Author:   author,
		Summary:  summarizeHTML(content, 240),
		ImageURL: cover,
		Content:  content,
		Meta:     string(meta),
	}
	if item.Title == "" {
		item.Title = summarizeHTML(content, 40)
	}
	if entry.PublishedParsed != nil {
		item.PublishedAt = entry.PublishedParsed.UTC().Format(time.RFC3339)
	}
	return item, true
}
