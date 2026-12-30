// Package wechatread 内置插件：让微信公众号文章在「阅读模式」里能显示正文。
//
// 背景：公众号网页把正文放在 <div id="js_content" style="visibility:hidden;opacity:0">，
// 图片又写在 data-src（懒加载）。通用 go-readability 会把「不可见」节点当垃圾丢掉，
// 只能抽出标题/作者/「不喜欢」几十个字。本插件实现 plugin.ReadabilityExtractor：
// 直接从 #js_content 取子节点、去掉 visibility/opacity 隐藏声明、把 data-src 补成 src。
package wechatread

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"

	"golang.org/x/net/html"

	"github.com/kue02/krss/sdk/plugin"
)

const pluginID = "wechatread"

// Plugin 微信公众号正文抽取插件。
type Plugin struct{}

// 编译期断言：Plugin 同时实现正文抽取与原站渲染两个可选扩展点。
// 签名必须与 plugin.ReadabilityExtractor / plugin.OriginalSiteRenderer 完全一致，
// 否则 sdk.Serve 的能力断言会失败，readability / original-site 两个能力不被识别。
var (
	_ plugin.ReadabilityExtractor = Plugin{}
	_ plugin.OriginalSiteRenderer = Plugin{}
)

// Meta 插件元信息。默认启用：这是对现有阅读模式的修复，不是可选实验能力。
func (Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:          pluginID,
		Name:        "微信公众号正文",
		Description: "阅读模式直接从公众号网页的 js_content 抽取正文，修复微信隐藏正文导致只抓到几十个字的问题。",
		Version:     "0.0.2",
		Builtin:     false,
		Transport:   plugin.TransportHTTP,
		// 本插件取代宿主内置正文抽取链路（core.readability）：实现 ReadabilityExtractor，
		// 未声明 Replaces 时宿主按「插件没接管」继续走内置抽取，本插件的绑定不会生效。
		// 声明 ≠ 授权：需用户在授权面板显式同意后才接管。
		Replaces: []string{plugin.CoreReadability},
	}
}

// ID 插件 id（供 ReadabilityExtractor 记录日志用）。
func (Plugin) ID() string { return pluginID }

// Actions 无。
func (Plugin) Actions() []plugin.Action { return nil }

// SettingsSections 无（行为无需配置）。
func (Plugin) SettingsSections() []plugin.SettingsSection { return nil }

// EntryProcessors 无。
func (Plugin) EntryProcessors() []plugin.EntryProcessor { return nil }

// FetchClassifiers 无。
func (Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// MatchReadability 只接手微信公众号文章页。
func (Plugin) MatchReadability(_ context.Context, u *url.URL) bool {
	if u == nil {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "mp.weixin.qq.com", "weixin.qq.com":
		return true
	}
	return false
}

// ExtractReadable 抽取 #js_content 的正文片段；找不到（如提示页/已删除）返回空串交给通用抽取。
func (Plugin) ExtractReadable(_ context.Context, _ *url.URL, body []byte) (string, error) {
	return Extract(body)
}

// Extract 从整页 HTML 里抽出 #js_content 的内容并做可见性/懒加载清洗。
// 返回空串表示这页没有正文容器（调用方回退 go-readability）。
func Extract(body []byte) (string, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	root := findElementByID(doc, "js_content")
	if root == nil {
		return "", nil
	}

	var buf bytes.Buffer
	for child := root.FirstChild; child != nil; {
		next := child.NextSibling
		if child.Type == html.ElementNode {
			if _, skip := skipTags[child.Data]; skip {
				root.RemoveChild(child)
				child = next
				continue
			}
		}
		cleanNode(child)
		if err := html.Render(&buf, child); err != nil {
			return "", err
		}
		child = next
	}
	return strings.TrimSpace(buf.String()), nil
}

// findElementByID 深度优先找 id 匹配的元素。
func findElementByID(n *html.Node, id string) *html.Node {
	if n.Type == html.ElementNode {
		for _, attr := range n.Attr {
			if attr.Key == "id" && attr.Val == id {
				return n
			}
		}
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if found := findElementByID(child, id); found != nil {
			return found
		}
	}
	return nil
}

// skipTags 整段丢弃的标签：脚本/样式本来就不是正文，noscript 里是降级提示。
var skipTags = map[string]struct{}{
	"script": {}, "style": {}, "link": {}, "meta": {}, "noscript": {},
}

// cleanNode 递归清洗一个节点：丢脚本样式、去掉隐藏声明、补全懒加载图片/视频地址。
func cleanNode(n *html.Node) {
	if n.Type == html.ElementNode {
		cleanAttrs(n)
	}
	for child := n.FirstChild; child != nil; {
		next := child.NextSibling
		if child.Type == html.ElementNode {
			if _, skip := skipTags[child.Data]; skip {
				n.RemoveChild(child)
			} else {
				cleanNode(child)
			}
		} else {
			cleanNode(child)
		}
		child = next
	}
}

// cleanAttrs 处理单个元素的属性：去隐藏样式，data-src 补成 src。
func cleanAttrs(n *html.Node) {
	lazySrc := ""
	for _, attr := range n.Attr {
		if attr.Key == "data-src" {
			if v := strings.TrimSpace(attr.Val); v != "" {
				lazySrc = v
			}
		}
	}

	hasSrc := false
	for _, attr := range n.Attr {
		if attr.Key == "src" && strings.TrimSpace(attr.Val) != "" {
			hasSrc = true
		}
	}

	out := n.Attr[:0]
	for _, attr := range n.Attr {
		switch attr.Key {
		case "style":
			if cleaned := cleanStyle(attr.Val); cleaned != "" {
				attr.Val = cleaned
				out = append(out, attr)
			}
		default:
			out = append(out, attr)
		}
	}

	// 懒加载元素（img/iframe/video）没有可用 src 时，用 data-src 补上。
	if lazySrc != "" && !hasSrc {
		switch n.Data {
		case "img", "iframe", "video":
			out = append(out, html.Attribute{Key: "src", Val: lazySrc})
		}
	}
	n.Attr = out
}

// cleanStyle 去掉 visibility:hidden 与 opacity:0 这类「先藏起来等 JS 显示」的声明。
// 保留 display:none（那是真的不想显示，比如隐藏广告/占位），避免把无关块放出来。
func cleanStyle(style string) string {
	parts := strings.Split(style, ";")
	out := parts[:0]
	for _, part := range parts {
		decl := strings.TrimSpace(part)
		if decl == "" {
			continue
		}
		prop, value, found := strings.Cut(decl, ":")
		if found {
			prop = strings.ToLower(strings.TrimSpace(prop))
			value = strings.ToLower(strings.TrimSpace(value))
			if prop == "visibility" && strings.Contains(value, "hidden") {
				continue
			}
			if prop == "opacity" && (value == "0" || value == "0.0" || strings.HasPrefix(value, "0.")) {
				continue
			}
		}
		out = append(out, decl)
	}
	return strings.TrimSpace(strings.Join(out, "; "))
}

// MatchOriginalSite 微信公众号会拒绝被 iframe 内嵌，这里接管「查看原文网站」。
func (Plugin) MatchOriginalSite(ctx context.Context, u *url.URL) bool {
	return (Plugin{}).MatchReadability(ctx, u)
}

// RenderOriginalSite 把公众号整页转成一份可同源内嵌的完整 HTML 文档。
func (Plugin) RenderOriginalSite(_ context.Context, u *url.URL, body []byte) (string, error) {
	inner, err := Extract(body)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(inner) == "" {
		return "", errors.New("no article content")
	}
	inner, err = rewriteImagesThroughProxy(inner, u)
	if err != nil {
		return "", err
	}
	return originalSiteDocument(inner), nil
}

// rewriteImagesThroughProxy 把正文里的外链图片/视频改写成站内媒体代理地址。
// 公众号图片有防盗链：直接用 iframe 加载 mp.weixin.qq.com 会显示「未经允许不可引用」水印，
// 走 /api/proxy/image 让服务端带上正确 Referer 取图才正常。
func rewriteImagesThroughProxy(inner string, articleURL *url.URL) (string, error) {
	doc, err := html.Parse(strings.NewReader("<!DOCTYPE html><html><body>" + inner + "</body></html>"))
	if err != nil {
		return "", err
	}
	referer := ""
	if articleURL != nil {
		referer = articleURL.String()
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "img", "video", "source":
				for i := range n.Attr {
					attr := &n.Attr[i]
					if attr.Key != "src" && attr.Key != "data-src" {
						continue
					}
					value := strings.TrimSpace(attr.Val)
					if !strings.HasPrefix(value, "http://") && !strings.HasPrefix(value, "https://") {
						continue
					}
					attr.Val = proxiedMediaURL(value, referer)
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)
	body := findElementByTag(doc, "body")
	if body == nil {
		return "", errors.New("body not found")
	}
	var buf bytes.Buffer
	for child := body.FirstChild; child != nil; child = child.NextSibling {
		if err := html.Render(&buf, child); err != nil {
			return "", err
		}
	}
	return buf.String(), nil
}

func proxiedMediaURL(raw, referer string) string {
	enc := base64.URLEncoding.EncodeToString([]byte(raw))
	if referer == "" {
		return "/api/proxy/image/" + enc
	}
	return "/api/proxy/image/" + enc + "?ref=" + base64.URLEncoding.EncodeToString([]byte(referer))
}

func findElementByTag(n *html.Node, tag string) *html.Node {
	if n.Type == html.ElementNode && n.Data == tag {
		return n
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if found := findElementByTag(child, tag); found != nil {
			return found
		}
	}
	return nil
}

// originalSiteDocument 给抽出的正文套一层阅读排版，图片限宽、链接新窗口打开。
func originalSiteDocument(inner string) string {
	return `<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8">` +
		`<meta name="viewport" content="width=device-width, initial-scale=1">` +
		`<base target="_blank">` +
		`<style>html,body{margin:0;padding:0;background:#fff;color:#222}` +
		`body{max-width:720px;margin:0 auto;padding:24px 20px 64px;` +
		`font:16px/1.75 -apple-system,BlinkMacSystemFont,"PingFang SC","Microsoft YaHei",sans-serif;` +
		`word-break:break-word;-webkit-text-size-adjust:100%}` +
		`img,video,iframe{max-width:100%;height:auto}` +
		`a{color:#576b95}` +
		`pre,code{white-space:pre-wrap;word-break:break-all}` +
		`table{max-width:100%;overflow:auto}` +
		`</style></head><body>` + inner + `</body></html>`
}
