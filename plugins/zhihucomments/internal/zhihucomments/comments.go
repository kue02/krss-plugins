package zhihucomments

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/kue02/krss/sdk/plugin"
)

// 评论数据通道：宿主内置评论区负责渲染（排序 / 分页 / 楼中楼 / 作者链接），
// 本插件只提供知乎评论数据。出网默认走宿主代抓（host.Net）；
// KRSS_ZHIHUCOMMENTS_API_BASE 仅用于本地预览 / 测试钩子，非空时直连该 base。
const (
	zhihuSite          = "zhihu"
	zhihuCookieSetting = "zhihu_cookie"
	zhihuAPIHost       = "https://www.zhihu.com"
)

// CommentsHost 是插件对宿主网络代抓 / 凭证读取的最小依赖面（*sdk.Host 天然满足）。
type CommentsHost interface {
	Net(ctx context.Context, req plugin.NetRequest) (plugin.NetResponse, error)
	Credentials(ctx context.Context, site string) (map[string]string, error)
}

// 知乎条目 URL 解析结果：kind ∈ articles / answers / pins。
type parsedTarget struct {
	kind string
	id   string
}

// 顶层 / 楼中楼响应宽容解析。
type zhihuPaging struct {
	Next   string      `json:"next"`
	IsEnd  bool        `json:"is_end"`
	Total  json.Number `json:"total"`
	Totals json.Number `json:"totals"`
}

type zhihuAPIError struct {
	Code    json.Number `json:"code"`
	Message string      `json:"message"`
}

type zhihuResponse struct {
	Data   []json.RawMessage `json:"data"`
	Paging zhihuPaging       `json:"paging"`
	Error  *zhihuAPIError    `json:"error"`
	Total  json.Number       `json:"total"`
}

// authMessage 未登录 / 登录态失效时统一给用户的引导文案（不泄漏 cookie）。
const authMessage = "需要登录知乎：请到 设置 → 插件 → 知乎评论 扫码登录或粘贴 Cookie"

// authErrorCodes 命中即按登录态失效归类（未登录 / Cookie 失效）。
var authErrorCodes = map[string]bool{
	"40353": true, "100": true, "401": true,
}

// riskErrorCodes 平台风控 / 安全验证类错误码，归 risk（可重试），不提示去重新登录。
var riskErrorCodes = map[string]bool{
	"-352": true, "40362": true,
}

var authMessageRe = regexp.MustCompile(`(?i)未登录|登录|失效|401|unauthor`)

var riskMessageRe = regexp.MustCompile(`(?i)风控|验证码|安全验证|captcha`)

// parseTarget 把条目原文 URL 解析成知乎评论接口需要的 kind / id；不支持的形态返回 ok=false。
func parseTarget(rawURL string) (parsedTarget, bool) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return parsedTarget{}, false
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return parsedTarget{}, false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	path := u.Path

	var m []string
	switch host {
	case "zhuanlan.zhihu.com":
		m = matchPath(path, `^/p/(\d+)`)
		if m != nil {
			return parsedTarget{kind: "articles", id: m[1]}, true
		}
	case "www.zhihu.com", "zhihu.com":
		if m = matchPath(path, `^/question/\d+/answer/(\d+)`); m != nil {
			return parsedTarget{kind: "answers", id: m[1]}, true
		}
		if m = matchPath(path, `^/pin/(\d+)`); m != nil {
			return parsedTarget{kind: "pins", id: m[1]}, true
		}
		if m = matchPath(path, `^/article/(\d+)`); m != nil {
			return parsedTarget{kind: "articles", id: m[1]}, true
		}
	}
	return parsedTarget{}, false
}

func matchPath(path, pattern string) []string {
	re := regexp.MustCompile(pattern)
	return re.FindStringSubmatch(path)
}

// orderBy 排序映射：hot → score，new → ts；空 / 非法回落 hot（score）。
func orderBy(sort string) string {
	switch strings.TrimSpace(strings.ToLower(sort)) {
	case plugin.CommentSortNew:
		return "ts"
	default:
		return "score"
	}
}

// sortOf 回填实际生效的排序口径。
func sortOf(order string) string {
	if order == "ts" {
		return plugin.CommentSortNew
	}
	return plugin.CommentSortHot
}

// resolveCookie 先读宿主凭证库，空回落插件设置里的 legacy cookie；规范化后返回 cookie 与 d_c0。
func (p *Plugin) resolveCookie(ctx context.Context) (string, string, error) {
	cookie := ""
	if p.host != nil {
		creds, err := p.host.Credentials(ctx, zhihuSite)
		if err != nil {
			// 凭证读取失败不直接判死：回落设置里的 legacy cookie，再不行由调用方按未登录归类。
			creds = nil
		}
		if v, ok := creds["cookie"]; ok {
			cookie = strings.TrimSpace(v)
		}
	}
	if cookie == "" && p.store != nil {
		cookie = plugin.Settings{PluginID: pluginID, Store: p.store}.Get(ctx, zhihuCookieSetting)
	}
	cookie = normalizeCookie(cookie)
	if cookie == "" {
		return "", "", plugin.NewCommentError(plugin.CommentErrorAuth, authMessage, false)
	}
	dc0 := extractCookie(cookie, "d_c0")
	if dc0 == "" {
		return "", "", plugin.NewCommentError(plugin.CommentErrorAuth,
			"当前保存的 Cookie 缺少 d_c0，无法签名请求，请重新粘贴完整 Cookie 或扫码登录", false)
	}
	return cookie, dc0, nil
}

// normalizeCookie 对齐旧 app.js：去掉 `cookie:` 前缀、换行折成分号、清理多余分号。
func normalizeCookie(raw string) string {
	s := strings.TrimSpace(raw)
	s = regexp.MustCompile(`^\s*cookie\s*:`).ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "\r", ";")
	s = strings.ReplaceAll(s, "\n", ";")
	s = regexp.MustCompile(`;\s*;+`).ReplaceAllString(s, ";")
	s = strings.Trim(s, " ;")
	return s
}

// extractCookie 从 Cookie 串里取某个键的原始值（不剥引号；保留与发送字节一致的 d_c0）。
func extractCookie(cookie, name string) string {
	lower := strings.ToLower(name)
	for _, part := range strings.Split(cookie, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		eq := strings.Index(part, "=")
		if eq < 0 {
			continue
		}
		key := strings.TrimSpace(part[:eq])
		if strings.ToLower(key) != lower {
			continue
		}
		return strings.TrimSpace(part[eq+1:])
	}
	return ""
}

// commentHeaders 按旧 app.js commentHeaders 的实际请求头口径构造签名 / 登录头。
func commentHeaders(fullURL, cookie, dc0, referer string) map[string]string {
	if strings.TrimSpace(referer) == "" {
		referer = zhihuAPIHost + "/"
	}
	return map[string]string{
		"Cookie":           cookie,
		"x-zse-93":         zhihuZSE93,
		"x-zse-96":         zhihuCreateZSE96(fullURL, dc0),
		"x-requested-with": "fetch",
		"Referer":          referer,
		"User-Agent":       zhihuDesktopUA,
	}
}

// apiURL 本地测试钩子：KRSS_ZHIHUCOMMENTS_API_BASE 非空时把官方前缀替换成测试 base。
func apiURL(raw string) string {
	base := strings.TrimSpace(os.Getenv("KRSS_ZHIHUCOMMENTS_API_BASE"))
	if base == "" {
		return raw
	}
	return strings.Replace(raw, zhihuAPIHost, strings.TrimRight(base, "/"), 1)
}

// fetchCommentJSON 拉取评论接口（默认宿主代抓；测试钩子直连），返回响应体。
func (p *Plugin) fetchCommentJSON(ctx context.Context, target plugin.CommentTarget, fullURL, cookie, dc0 string) (plugin.NetResponse, error) {
	headers := commentHeaders(fullURL, cookie, dc0, target.URL)
	feedID := parseFeedID(target.FeedID)

	// 本地预览 / 测试钩子：直连测试 base，绕过宿主代抓。
	if base := strings.TrimSpace(os.Getenv("KRSS_ZHIHUCOMMENTS_API_BASE")); base != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL(fullURL), nil)
		if err != nil {
			return plugin.NetResponse{}, plugin.NewCommentError(plugin.CommentErrorNetwork, err.Error(), true)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		client := &http.Client{Timeout: 15 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return plugin.NetResponse{}, plugin.NewCommentError(plugin.CommentErrorNetwork, err.Error(), true)
		}
		defer resp.Body.Close()
		body, err := readBody(resp)
		if err != nil {
			return plugin.NetResponse{}, err
		}
		return plugin.NetResponse{Status: resp.StatusCode, Body: body, ContentType: resp.Header.Get("Content-Type")}, nil
	}

	if p.host == nil {
		return plugin.NetResponse{}, plugin.NewCommentError(plugin.CommentErrorUnknown, "宿主通道不可用", false)
	}
	resp, err := p.host.Net(ctx, plugin.NetRequest{
		URL:     apiURL(fullURL),
		Method:  http.MethodGet,
		Headers: headers,
		FeedID:  feedID,
	})
	if err != nil {
		return plugin.NetResponse{}, plugin.NewCommentError(plugin.CommentErrorNetwork, err.Error(), true)
	}
	return resp, nil
}

// readBody 限 1MB 读取直连响应体。
func readBody(resp *http.Response) (string, error) {
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", plugin.NewCommentError(plugin.CommentErrorNetwork, err.Error(), true)
	}
	return string(body), nil
}

// classifyResponse 按 HTTP 状态与 body 归类；成功返回解码后的响应。
func classifyResponse(resp plugin.NetResponse) (*zhihuResponse, *plugin.CommentError) {
	if resp.Status < 200 || resp.Status >= 300 {
		return nil, plugin.NewCommentError(plugin.CommentErrorNetwork,
			fmt.Sprintf("知乎接口返回 HTTP %d", resp.Status), true)
	}
	var out zhihuResponse
	if err := json.Unmarshal([]byte(resp.Body), &out); err != nil {
		return nil, plugin.NewCommentError(plugin.CommentErrorUnknown, "知乎评论响应解析失败", true)
	}
	if out.Error != nil {
		return nil, classifyAPIError(out.Error)
	}
	return &out, nil
}

// classifyAPIError 按 code / 消息归类登录态、风控、暂不可用。
func classifyAPIError(e *zhihuAPIError) *plugin.CommentError {
	code := e.Code.String()
	msg := strings.TrimSpace(e.Message)
	if authErrorCodes[code] || (msg != "" && authMessageRe.MatchString(msg)) {
		return plugin.NewCommentError(plugin.CommentErrorAuth, authMessage, false)
	}
	if riskErrorCodes[code] || (msg != "" && riskMessageRe.MatchString(msg)) {
		detail := msg
		if detail == "" {
			detail = "触发知乎风控，请稍后重试"
		}
		return plugin.NewCommentError(plugin.CommentErrorRisk, detail, true)
	}
	detail := msg
	if detail == "" {
		detail = "知乎接口暂不可用"
	}
	return plugin.NewCommentError(plugin.CommentErrorUnavailable, detail, false)
}

// totalFrom 取 paging.total / paging.totals / 顶层 total 里第一个非空数值。
func totalFrom(r *zhihuResponse) int {
	for _, n := range []json.Number{r.Paging.Total, r.Paging.Totals, r.Total} {
		if v, err := n.Int64(); err == nil && v > 0 {
			return int(v)
		}
	}
	return 0
}

// parseFeedID 把条目订阅 id 字符串解析成 int64；失败回落 0。
func parseFeedID(feedID string) int64 {
	v, _ := strconv.ParseInt(strings.TrimSpace(feedID), 10, 64)
	return v
}

// buildPage 把知乎响应映射成宿主 CommentPage。
func buildPage(r *zhihuResponse, rootID, sort string) plugin.CommentPage {
	page := plugin.CommentPage{
		Items:      make([]plugin.CommentItem, 0, len(r.Data)),
		Total:      totalFrom(r),
		NextCursor: strings.TrimSpace(r.Paging.Next),
		HasMore:    !r.Paging.IsEnd && strings.TrimSpace(r.Paging.Next) != "",
		Sort:       sort,
	}
	for _, raw := range r.Data {
		item := mapComment(raw, rootID)
		page.Items = append(page.Items, item)
	}
	return page
}

// mapComment 单条评论映射；rootID 非空时表示楼中楼回复。
func mapComment(raw json.RawMessage, rootID string) plugin.CommentItem {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	_ = dec.Decode(&m)

	item := plugin.CommentItem{
		ID:         fieldString(m, "id"),
		RootID:     rootID,
		Author:     mapAuthor(m),
		Content:    htmlToText(fieldString(m, "content")),
		LikeCount:  fieldInt(m, "vote_count", "like_count"),
		ReplyCount: fieldInt(m, "child_comment_count", "reply_count"),
	}
	if ts := fieldInt(m, "created_time"); ts > 0 {
		item.CreatedAt = formatTime(ts)
	}
	return item
}

// mapAuthor 宽容取作者：author 对象 → 其内 member 子对象 → 顶层字段，逐层回落。
func mapAuthor(m map[string]any) plugin.CommentAuthor {
	obj, _ := m["author"].(map[string]any)
	if obj == nil {
		obj = m
	}
	if member, ok := obj["member"].(map[string]any); ok && member != nil {
		obj = member
	}
	author := plugin.CommentAuthor{
		ID:        fieldString(obj, "id"),
		Name:      fieldString(obj, "name"),
		AvatarURL: firstNonEmpty(fieldString(obj, "avatar"), fieldString(obj, "avatar_url")),
	}
	if author.Name == "" {
		author.Name = "匿名用户"
	}
	if token := fieldString(obj, "url_token"); token != "" {
		author.ProfileURL = "https://www.zhihu.com/people/" + token
	}
	return author
}

// htmlToText 对齐旧 app.js：<br> / 块级闭合标签换行，去标签，解码常见实体，保留换行。
func htmlToText(html string) string {
	s := strings.TrimSpace(html)
	s = brRe.ReplaceAllString(s, "\n")
	s = blockCloseRe.ReplaceAllString(s, "\n")
	s = tagRe.ReplaceAllString(s, "")
	for _, e := range []struct {
		re  *regexp.Regexp
		rep string
	}{
		{nbspRe, " "},
		{ltRe, "<"},
		{gtRe, ">"},
		{quotRe, `"`},
		{aposRe, "'"},
		{ampRe, "&"},
	} {
		s = e.re.ReplaceAllString(s, e.rep)
	}
	s = blankLinesRe.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

var (
	brRe         = regexp.MustCompile(`<\s*br\s*\/?>`)
	blockCloseRe = regexp.MustCompile(`<\/(p|div|li|h[1-6]|blockquote)>`)
	tagRe        = regexp.MustCompile(`<[^>]*>`)
	nbspRe       = regexp.MustCompile(`&nbsp;`)
	ltRe         = regexp.MustCompile(`&lt;`)
	gtRe         = regexp.MustCompile(`&gt;`)
	quotRe       = regexp.MustCompile(`&quot;`)
	aposRe       = regexp.MustCompile(`&#39;|&#x27;`)
	ampRe        = regexp.MustCompile(`&amp;`)
	blankLinesRe = regexp.MustCompile(`\n{3,}`)
)

// formatTime 秒级时间戳 → RFC3339；毫秒时间戳自动归一。
func formatTime(ts int) string {
	sec := int64(ts)
	if sec > 1e12 {
		sec = sec / 1000
	}
	if sec <= 0 {
		return ""
	}
	return time.Unix(sec, 0).Format(time.RFC3339)
}

func fieldString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		v, ok := m[k]
		if !ok {
			continue
		}
		switch t := v.(type) {
		case string:
			if t != "" {
				return t
			}
		case json.Number:
			return t.String()
		case float64:
			return strconv.FormatFloat(t, 'f', -1, 64)
		}
	}
	return ""
}

func fieldInt(m map[string]any, keys ...string) int {
	for _, k := range keys {
		v, ok := m[k]
		if !ok {
			continue
		}
		switch t := v.(type) {
		case json.Number:
			if i, err := t.Int64(); err == nil {
				return int(i)
			}
		case float64:
			return int(t)
		case string:
			var i int
			if _, err := fmt.Sscanf(strings.TrimSpace(t), "%d", &i); err == nil {
				return i
			}
		}
	}
	return 0
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
