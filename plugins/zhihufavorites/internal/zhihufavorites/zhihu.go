// Package zhihufavorites 知乎收藏插件。
//
// 移植自宿主旧内置知乎收藏适配器，适配新收藏来源契约：收藏夹 / 赞同 / 划线范围分页、
// 公开用户收藏夹、正文解析、取消收藏；出网经宿主代抓（Host.Net），带 x-zse-93/96 签名。
package zhihufavorites

import (
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/kue02/krss/sdk/plugin"
)

const (
	baseURL       = "https://www.zhihu.com"
	zhihuSite     = "zhihu"
	pageSize      = 20
	userAgent     = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/145.0.0.0 Safari/537.36"
	authMessage   = "需要登录知乎：请粘贴含 z_c0、d_c0 的完整 Cookie 或扫码登录"
)

// isDigits 判断是否纯数字。
func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

// flexibleID 兼容知乎接口里时而是数字、时而是字符串的 id。
type flexibleID string

func (f *flexibleID) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "null" || trimmed == "" {
		*f = ""
		return nil
	}
	if len(trimmed) >= 2 && trimmed[0] == '"' && trimmed[len(trimmed)-1] == '"' {
		*f = flexibleID(trimmed[1 : len(trimmed)-1])
		return nil
	}
	*f = flexibleID(trimmed)
	return nil
}

func (f flexibleID) String() string { return string(f) }

// zhihuContent 一条知乎内容（回答 / 文章 / 想法 / 视频）。
type zhihuContent struct {
	Type        string    `json:"type"`
	ID          flexibleID `json:"id"`
	Title       string    `json:"title"`
	URL         string    `json:"url"`
	Excerpt     string    `json:"excerpt"`
	ExcerptNew  string    `json:"excerpt_new"`
	Content     string    `json:"content"`
	Thumbnail   string    `json:"thumbnail"`
	ImageURL    string    `json:"image_url"`
	CreatedTime int64     `json:"created_time"`
	UpdatedTime int64     `json:"updated_time"`
	Question    struct {
		ID    flexibleID `json:"id"`
		Title string    `json:"title"`
	} `json:"question"`
	Author struct {
		Name      string `json:"name"`
		URLToken  string `json:"url_token"`
		AvatarURL string `json:"avatar_url"`
	} `json:"author"`
}

// zhihuCollection 收藏夹。
type zhihuCollection struct {
	ID        flexibleID `json:"id"`
	Title     string     `json:"title"`
	ItemCount int        `json:"item_count"`
}

// zhihuMe 当前登录账号。
type zhihuMe struct {
	ID       flexibleID `json:"id"`
	URLToken string     `json:"url_token"`
	Name     string     `json:"name"`
}

// zhihuPaging 列表分页信息。
type zhihuPaging struct {
	IsEnd bool   `json:"is_end"`
	Next  string `json:"next"`
}

// zhihuActivity 赞同动态。
type zhihuActivity struct {
	Verb        string       `json:"verb"`
	Type        string       `json:"type"`
	Target      zhihuContent `json:"target"`
	Content     zhihuContent `json:"content"`
	CreatedTime int64        `json:"created_time"`
}

// zhihuSegment 划线 / 摘录。
type zhihuSegment struct {
	ID          flexibleID `json:"id"`
	Content     string     `json:"content"`
	CreatedTime int64      `json:"created_time"`
	UpdatedTime int64      `json:"updated_time"`
	SourceContent struct {
		Token       string `json:"token"`
		VoteupCount int    `json:"voteup_count"`
		QuestionID  flexibleID `json:"question_id"`
	} `json:"source_content"`
	SourceContentID flexibleID `json:"source_content_id"`
}

var zhihuTagPattern = regexp.MustCompile(`<[^>]+>`)

func stripZhihuExcerpt(raw string) string {
	text := zhihuTagPattern.ReplaceAllString(raw, "")
	text = html.UnescapeString(text)
	text = strings.Join(strings.Fields(text), " ")
	return strings.TrimSpace(text)
}

// canonicalURL 按内容类型拼规范链接。
func canonicalURL(c zhihuContent) string {
	switch c.Type {
	case "answer":
		if c.Question.ID != "" && c.ID != "" {
			return fmt.Sprintf("https://www.zhihu.com/question/%s/answer/%s", c.Question.ID, c.ID)
		}
		if c.ID != "" {
			return fmt.Sprintf("https://www.zhihu.com/answer/%s", c.ID)
		}
	case "article":
		if c.ID != "" {
			return fmt.Sprintf("https://zhuanlan.zhihu.com/p/%s", c.ID)
		}
	case "pin":
		if c.ID != "" {
			return fmt.Sprintf("https://www.zhihu.com/pin/%s", c.ID)
		}
	case "zvideo":
		if c.ID != "" {
			return fmt.Sprintf("https://www.zhihu.com/zvideo/%s", c.ID)
		}
	case "question":
		if c.ID != "" {
			return fmt.Sprintf("https://www.zhihu.com/question/%s", c.ID)
		}
	}
	return ""
}

// itemURL 取展示链接（优先原始 url，api.zhihu.com 回退规范链接）。
func itemURL(c zhihuContent) string {
	raw := strings.TrimSpace(c.URL)
	if raw != "" {
		normalized := raw
		if strings.HasPrefix(normalized, "//") {
			normalized = "https:" + normalized
		} else if strings.HasPrefix(normalized, "/") {
			normalized = "https://www.zhihu.com" + normalized
		} else if !strings.HasPrefix(normalized, "http://") && !strings.HasPrefix(normalized, "https://") {
			normalized = "https://www.zhihu.com/" + normalized
		}
		if parsed, err := url.Parse(normalized); err == nil && strings.EqualFold(parsed.Hostname(), "api.zhihu.com") {
			if canonical := canonicalURL(c); canonical != "" {
				return canonical
			}
		}
		return normalized
	}
	if canonical := canonicalURL(c); canonical != "" {
		return canonical
	}
	return "https://www.zhihu.com/"
}

func itemTitle(c zhihuContent, excerpt string) string {
	if t := strings.TrimSpace(c.Title); t != "" {
		return t
	}
	if t := strings.TrimSpace(c.Question.Title); t != "" {
		if c.Type == "answer" && c.Author.Name != "" {
			return t + " · " + c.Author.Name
		}
		return t
	}
	if excerpt != "" {
		runes := []rune(excerpt)
		if len(runes) > 60 {
			runes = runes[:60]
		}
		return string(runes)
	}
	return "知乎收藏"
}

// zhihuIsVoteUp 判断动态是否为赞同动作。
func zhihuIsVoteUp(verb string) bool {
	v := strings.ToUpper(strings.TrimSpace(verb))
	return strings.Contains(v, "VOTE_UP") || strings.Contains(v, "VOTEUP") || strings.Contains(v, "LIKE")
}

// zhihuVoteUpContent 取出赞同动作指向的合法内容（回答 / 文章 / 想法 / 视频）。
func zhihuVoteUpContent(act zhihuActivity) (zhihuContent, bool) {
	if !zhihuIsVoteUp(act.Verb) {
		return zhihuContent{}, false
	}
	content := act.Target
	if content.ID == "" && content.Type == "" {
		content = act.Content
	}
	if content.ID == "" || content.Type == "" {
		return zhihuContent{}, false
	}
	switch strings.ToLower(content.Type) {
	case "answer", "article", "pin", "zvideo":
		return content, true
	default:
		return zhihuContent{}, false
	}
}

// votedFolder 赞同内容的分组名。
func votedFolder(contentType string) string {
	switch strings.ToLower(contentType) {
	case "answer":
		return "赞同的回答"
	case "article":
		return "赞同的文章"
	case "pin":
		return "赞同的想法"
	case "zvideo":
		return "赞同的视频"
	default:
		return "赞同"
	}
}

// zhihuNextScopeCursor 由下一页 URL / paging.next 派生游标（整 URL 作为游标）。
func zhihuNextScopeCursor(baseURL, currentURL, next string, pageSize int) string {
	next = strings.TrimSpace(next)
	if next != "" {
		if strings.HasPrefix(next, "/") {
			return baseURL + next
		}
		if strings.HasPrefix(next, "http://") || strings.HasPrefix(next, "https://") {
			return next
		}
		return baseURL + "/" + strings.TrimLeft(next, "/")
	}
	parsed, err := url.Parse(currentURL)
	if err != nil {
		return ""
	}
	q := parsed.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))
	q.Set("offset", strconv.Itoa(offset+pageSize))
	parsed.RawQuery = q.Encode()
	return parsed.String()
}

var (
	zhihuAnswerURLPattern  = regexp.MustCompile(`^/question/\d+/answer/(\d+)`)
	zhihuArticleURLPattern = regexp.MustCompile(`^/p/(\d+)`)
	zhihuPinURLPattern     = regexp.MustCompile(`^/pin/(\d+)`)
)

// zhihuContentAPIPath 把知乎内容链接（回答 / 专栏文章 / 想法 / api.zhihu.com）映射到 v4 接口。
func zhihuContentAPIPath(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return ""
	}
	host := strings.ToLower(strings.TrimPrefix(u.Hostname(), "www."))
	pathValue := u.Path
	if host == "api.zhihu.com" {
		segs := strings.Split(strings.Trim(pathValue, "/"), "/")
		if len(segs) >= 2 && segs[1] != "" {
			switch segs[0] {
			case "answers", "articles", "pins":
				return "/api/v4/" + segs[0] + "/" + segs[1]
			}
		}
		return ""
	}
	if host != "zhihu.com" && !strings.HasSuffix(host, ".zhihu.com") {
		return ""
	}
	if m := zhihuAnswerURLPattern.FindStringSubmatch(pathValue); len(m) == 2 {
		return "/api/v4/answers/" + m[1]
	}
	if m := zhihuArticleURLPattern.FindStringSubmatch(pathValue); len(m) == 2 {
		return "/api/v4/articles/" + m[1]
	}
	if m := zhihuPinURLPattern.FindStringSubmatch(pathValue); len(m) == 2 {
		return "/api/v4/pins/" + m[1]
	}
	return ""
}

// looksLikeStructuredJSONContent 判断接口把整段 JSON 当成正文返回的情况。
func looksLikeStructuredJSONContent(content string) bool {
	text := strings.TrimSpace(regexp.MustCompile(`(?s)<[^>]*>`).ReplaceAllString(content, ""))
	text = html.UnescapeString(text)
	if len(text) < 20 {
		return false
	}
	if text[0] != '{' && text[0] != '[' {
		return false
	}
	head := text
	if len(head) > 120 {
		head = head[:120]
	}
	return strings.Contains(head, `"`) && (strings.Contains(head, `":`) || strings.Contains(head, `": `))
}

// contentToItem 把知乎内容映射为 FavoriteItem。
func contentToItem(c zhihuContent, folder, kind string) plugin.FavoriteItem {
	excerpt := strings.TrimSpace(c.Excerpt)
	if excerpt == "" {
		excerpt = strings.TrimSpace(c.ExcerptNew)
	}
	authorURL := ""
	if token := strings.TrimSpace(c.Author.URLToken); token != "" {
		authorURL = "https://www.zhihu.com/people/" + token
	}
	cover := strings.TrimSpace(c.Thumbnail)
	if cover == "" {
		cover = strings.TrimSpace(c.ImageURL)
	}
	meta, _ := json.Marshal(map[string]string{
		"origin":      kind,
		"contentType": c.Type,
		"contentId":   c.ID.String(),
		"questionId":  c.Question.ID.String(),
		"collectionId": folder,
	})
	item := plugin.FavoriteItem{
		ID:        c.ID.String(),
		Title:     itemTitle(c, excerpt),
		URL:       itemURL(c),
		Author:    strings.TrimSpace(c.Author.Name),
		AuthorURL: authorURL,
		ImageURL:  cover,
		Summary:   stripZhihuExcerpt(excerpt),
		Content:   strings.TrimSpace(c.Content),
		FeedTitle: folder,
		Meta:      string(meta),
	}
	if c.CreatedTime > 0 {
		item.PublishedAt = time.Unix(c.CreatedTime, 0).UTC().Format("2006-01-02T15:04:05Z")
	}
	return item
}

// zhihuErrorBody 解析响应里的 error 对象。
func zhihuErrorBody(body string) (code int, message string, needLogin bool) {
	var payload struct {
		Error *struct {
			Code      int    `json:"code"`
			Message   string `json:"message"`
			Msg       string `json:"msg"`
			NeedLogin bool   `json:"need_login"`
		} `json:"error"`
		Code      int    `json:"code"`
		Message   string `json:"message"`
		NeedLogin bool   `json:"need_login"`
	}
	if json.Unmarshal([]byte(body), &payload) != nil {
		return 0, "", false
	}
	if payload.Error != nil {
		message = strings.TrimSpace(payload.Error.Message)
		if message == "" {
			message = strings.TrimSpace(payload.Error.Msg)
		}
		return payload.Error.Code, message, payload.Error.NeedLogin
	}
	return payload.Code, strings.TrimSpace(payload.Message), payload.NeedLogin
}

// classify 按状态码 + 响应体归一化收藏错误。
func classify(status int, body string) *plugin.FavoriteError {
	switch {
	case status == 401:
		return plugin.NewFavoriteError(plugin.FavoriteErrorLoginRequired, authMessage, 0)
	case status == 403:
		code, _, needLogin := zhihuErrorBody(body)
		if needLogin || code == 40353 || code == 10001 {
			return plugin.NewFavoriteError(plugin.FavoriteErrorLoginRequired, authMessage, 0)
		}
		if code == 40352 || code == 40362 {
			return plugin.NewFavoriteError(plugin.FavoriteErrorRiskControl, "知乎风控拦截，请在知乎完成安全验证后重试", 0)
		}
		return plugin.NewFavoriteError(plugin.FavoriteErrorRiskControl, "知乎返回 403，可能触发风控，请稍后再试", 0)
	case status < 200 || status >= 300:
		_, msg, _ := zhihuErrorBody(body)
		if msg == "" {
			msg = fmt.Sprintf("知乎接口返回 HTTP %d", status)
		}
		return plugin.NewFavoriteError(plugin.FavoriteErrorOther, msg, 0)
	default:
		return nil
	}
}

// zhihuActivityPattern 匹配公开动态标题「<用户><动作>: <内容标题>」。
var zhihuActivityPattern = regexp.MustCompile(`^(.+?)\s*(赞同了[^:：]+|收藏了[^:：]+|喜欢了[^:：]+|回答了[^:：]+|发布了[^:：]+|提出了[^:：]+|关注了[^:：]+|评论了[^:：]+)[:：]\s*(.*)$`)

// parseZhihuActivityTitle 解析 RSSHub 知乎动态标题「<用户><动作>: <内容标题>」。
// 动态标题常混入 HTML（<br />、<a ...>），先截掉标签部分再匹配；
// 支持全部动作词识别，最终由 zhihuActivityFolder 过滤掉关注/评论等非内容动态。
func parseZhihuActivityTitle(raw string) (actor, action, title string, ok bool) {
	plain := strings.TrimSpace(raw)
	if idx := strings.IndexByte(plain, '<'); idx >= 0 {
		plain = plain[:idx]
	}
	plain = stripHTML(plain)
	match := zhihuActivityPattern.FindStringSubmatch(plain)
	if len(match) != 4 {
		return "", "", "", false
	}
	actor = strings.TrimSpace(match[1])
	action = strings.TrimSpace(match[2])
	title = strings.TrimSpace(match[3])
	if actor == "" || action == "" {
		return "", "", "", false
	}
	return actor, action, title, true
}

// zhihuActivityFolder 把公开动态动作映射到收藏夹：只保留赞同 / 收藏，
// 回答、发布与关注、评论等一律跳过。
func zhihuActivityFolder(action string) (folder string, ok bool) {
	switch {
	case strings.Contains(action, "赞同"):
		return "公开赞同", true
	case strings.Contains(action, "收藏"), strings.Contains(action, "喜欢"):
		return "公开收藏", true
	default:
		return "", false
	}
}

// normalizeCookie 清理 Cookie 串。
func normalizeCookie(raw string) string {
	s := strings.TrimSpace(raw)
	if m := regexp.MustCompile(`^\s*cookie\s*:`).FindString(s); m != "" {
		s = strings.Replace(s, m, "", 1)
	}
	s = strings.ReplaceAll(s, "\r", ";")
	s = strings.ReplaceAll(s, "\n", ";")
	s = regexp.MustCompile(`;\s*;+`).ReplaceAllString(s, ";")
	return strings.Trim(s, " ;")
}

// extractCookie 从 Cookie 串取键值（不剥引号）。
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
		if strings.ToLower(strings.TrimSpace(part[:eq])) == lower {
			return strings.TrimSpace(part[eq+1:])
		}
	}
	return ""
}
