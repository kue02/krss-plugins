package sharelinks

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"encoding/xml"
	"errors"
	"html/template"
	"net/http"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

//go:embed templates/*.html
var templateFS embed.FS

var (
	sharePageTemplate  = template.Must(template.ParseFS(templateFS, "templates/page.html"))
	shareErrorTemplate = template.Must(template.ParseFS(templateFS, "templates/error.html"))
)

const (
	contentTypeHTML = "text/html; charset=utf-8"
	contentTypeJSON = "application/json; charset=utf-8"
	contentTypeAtom = "application/atom+xml; charset=utf-8"
)

// ServePublic 处理宿主转发的匿名公开请求。
//
// req.Path 已去掉 /share 前缀（恒以 / 开头）：
//   - "/<token>"            → 只读网页（webEnabled=false 时 404）
//   - "/<token>/json"       → JSON
//   - "/<token>/feed.xml"   → Atom 1.0
//
// 公开端点不返回 Go error（除极端情况外），所有预期失败都映射为带有安全错误体的 HTTP 响应。
func (p *Plugin) ServePublic(ctx context.Context, req plugin.PublicHTTPRequest) (plugin.PublicHTTPResponse, error) {
	if m := strings.ToUpper(strings.TrimSpace(req.Method)); m != "" && m != http.MethodGet && m != http.MethodHead {
		return plugin.PublicHTTPResponse{
			Status:      http.StatusMethodNotAllowed,
			ContentType: "text/plain; charset=utf-8",
			Body:        []byte("method not allowed"),
		}, nil
	}
	path := req.Path
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	trimmed := strings.TrimPrefix(path, "/")
	// 尾斜杠只放宽到 /<token>/（旧 /share/:token/ 也命中）；其它多余段一律 404。
	trimmed = strings.TrimSuffix(trimmed, "/")
	if trimmed == "" {
		return p.publicErrorResponse(responseKindHTML, errNotFound), nil
	}
	parts := strings.Split(trimmed, "/")
	token := parts[0]
	switch len(parts) {
	case 1:
		return p.serveHTML(ctx, token), nil
	case 2:
		switch parts[1] {
		case "json":
			return p.serveJSON(ctx, token), nil
		case "feed.xml":
			return p.serveAtom(ctx, token, strings.TrimRight(req.BaseURL, "/")), nil
		}
	}
	return p.publicErrorResponse(responseKindHTML, errNotFound), nil
}

const (
	responseKindHTML = "html"
	responseKindJSON = "json"
)

type shareHTMLItem struct {
	Title   string
	URL     string
	Byline  string
	Summary string
}

type shareHTMLPage struct {
	Title   string
	Updated string
	Count   int
	AtomURL string
	JSONURL string
	Items   []shareHTMLItem
	IsEmpty bool
}

type shareErrorPage struct {
	Title   string
	Message string
}

func (p *Plugin) serveHTML(ctx context.Context, token string) plugin.PublicHTTPResponse {
	link, name, createdAt, err := p.resolvePublic(ctx, token)
	if err != nil {
		return p.publicErrorResponse(responseKindHTML, err)
	}
	if !link.WebEnabled {
		return p.publicErrorResponse(responseKindHTML, errWebDisabled)
	}
	targetMissing := false
	entries, err := p.publicEntries(ctx, link, &targetMissing)
	if err != nil {
		return p.publicErrorResponse(responseKindHTML, err)
	}
	if targetMissing {
		return p.publicErrorResponse(responseKindHTML, errTargetMissing)
	}
	page := shareHTMLPage{
		Title:   name,
		Updated: formatLocal(updatedAt(entries, createdAt)),
		Count:   len(entries),
		AtomURL: "/share/" + token + "/feed.xml",
		JSONURL: "/share/" + token + "/json",
		IsEmpty: len(entries) == 0,
	}
	for _, entry := range entries {
		when := ""
		if t := parseEntryTime(entry.PublishedAt); t != nil {
			when = formatLocal(*t)
		}
		byline := entry.FeedTitle
		if when != "" {
			if byline != "" {
				byline = byline + " · " + when
			} else {
				byline = when
			}
		}
		page.Items = append(page.Items, shareHTMLItem{
			Title:   entry.Title,
			URL:     safeEntryURL(entry.URL),
			Byline:  byline,
			Summary: entry.Summary,
		})
	}
	var buf bytes.Buffer
	if err := sharePageTemplate.Execute(&buf, page); err != nil {
		return p.publicErrorResponse(responseKindHTML, err)
	}
	return plugin.PublicHTTPResponse{
		Status:      http.StatusOK,
		ContentType: contentTypeHTML,
		Body:        buf.Bytes(),
	}
}

type shareJSONEntry struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	URL         string `json:"url,omitempty"`
	Author      string `json:"author,omitempty"`
	FeedTitle   string `json:"feedTitle,omitempty"`
	PublishedAt string `json:"publishedAt,omitempty"`
	Summary     string `json:"summary,omitempty"`
	Content     string `json:"content,omitempty"`
}

type shareJSONResponse struct {
	Share struct {
		Title      string `json:"title"`
		TargetType string `json:"targetType"`
		UpdatedAt  string `json:"updatedAt,omitempty"`
	} `json:"share"`
	Count   int              `json:"count"`
	Entries []shareJSONEntry `json:"entries"`
}

func (p *Plugin) serveJSON(ctx context.Context, token string) plugin.PublicHTTPResponse {
	link, name, createdAt, err := p.resolvePublic(ctx, token)
	if err != nil {
		return p.publicErrorResponse(responseKindJSON, err)
	}
	targetMissing := false
	entries, err := p.publicEntries(ctx, link, &targetMissing)
	if err != nil {
		return p.publicErrorResponse(responseKindJSON, err)
	}
	if targetMissing {
		return p.publicErrorResponse(responseKindJSON, errTargetMissing)
	}
	resp := shareJSONResponse{}
	resp.Share.Title = name
	resp.Share.TargetType = link.TargetType
	resp.Share.UpdatedAt = formatUTC(updatedAt(entries, createdAt))
	resp.Count = len(entries)
	resp.Entries = make([]shareJSONEntry, 0, len(entries))
	for _, entry := range entries {
		item := shareJSONEntry{
			ID:        entry.ID,
			Title:     entry.Title,
			URL:       safeEntryURL(entry.URL),
			Author:    entry.Author,
			FeedTitle: entry.FeedTitle,
			Summary:   entry.Summary,
			Content:   entry.Content,
		}
		if t := parseEntryTime(entry.PublishedAt); t != nil {
			item.PublishedAt = formatUTC(*t)
		}
		resp.Entries = append(resp.Entries, item)
	}
	body, err := json.Marshal(resp)
	if err != nil {
		return p.publicErrorResponse(responseKindJSON, err)
	}
	return plugin.PublicHTTPResponse{
		Status:      http.StatusOK,
		ContentType: contentTypeJSON,
		Body:        body,
	}
}

type atomLink struct {
	Rel  string `xml:"rel,attr"`
	Href string `xml:"href,attr"`
	Type string `xml:"type,attr,omitempty"`
}

type atomAuthor struct {
	Name string `xml:"name"`
}

type atomText struct {
	Type  string `xml:"type,attr,omitempty"`
	Value string `xml:",chardata"`
}

type atomEntry struct {
	ID      string      `xml:"id"`
	Title   string      `xml:"title"`
	Links   []atomLink  `xml:"link"`
	Updated string      `xml:"updated"`
	Author  *atomAuthor `xml:"author,omitempty"`
	Summary *atomText   `xml:"summary,omitempty"`
}

type atomFeed struct {
	XMLName xml.Name    `xml:"feed"`
	XMLNS   string      `xml:"xmlns,attr"`
	ID      string      `xml:"id"`
	Title   string      `xml:"title"`
	Updated string      `xml:"updated"`
	Links   []atomLink  `xml:"link"`
	Entries []atomEntry `xml:"entry"`
}

func (p *Plugin) serveAtom(ctx context.Context, token, baseURL string) plugin.PublicHTTPResponse {
	link, name, createdAt, err := p.resolvePublic(ctx, token)
	if err != nil {
		return p.publicErrorResponse(responseKindJSON, err)
	}
	targetMissing := false
	entries, err := p.publicEntries(ctx, link, &targetMissing)
	if err != nil {
		return p.publicErrorResponse(responseKindJSON, err)
	}
	if targetMissing {
		return p.publicErrorResponse(responseKindJSON, errTargetMissing)
	}
	shareURL := publicURL(baseURL, token)
	feed := atomFeed{
		XMLNS:   "http://www.w3.org/2005/Atom",
		ID:      "urn:krss:share:" + token,
		Title:   name,
		Updated: formatUTC(updatedAt(entries, createdAt)),
		Links: []atomLink{
			{Rel: "self", Href: shareURL + "/feed.xml", Type: "application/atom+xml"},
		},
	}
	for _, entry := range entries {
		entryURL := safeEntryURL(entry.URL)
		if entryURL == "" {
			entryURL = shareURL
		}
		item := atomEntry{
			ID:      "urn:krss:entry:" + entry.ID,
			Title:   entry.Title,
			Links:   []atomLink{{Rel: "alternate", Href: entryURL}},
			Updated: "",
		}
		if t := parseEntryTime(entry.PublishedAt); t != nil {
			item.Updated = formatUTC(*t)
		}
		if entry.Author != "" {
			item.Author = &atomAuthor{Name: entry.Author}
		}
		if entry.Summary != "" {
			item.Summary = &atomText{Type: "text", Value: entry.Summary}
		}
		feed.Entries = append(feed.Entries, item)
	}
	body, err := xml.MarshalIndent(feed, "", "  ")
	if err != nil {
		return p.publicErrorResponse(responseKindJSON, err)
	}
	return plugin.PublicHTTPResponse{
		Status:      http.StatusOK,
		ContentType: contentTypeAtom,
		Body:        body,
	}
}

// publicErrorResponse 统一错误映射：HTML 给样式化错误页，JSON/Atom 给结构化 JSON 错误体。
func (p *Plugin) publicErrorResponse(kind string, err error) plugin.PublicHTTPResponse {
	status := http.StatusInternalServerError
	jsonMsg := "internal error"
	title := "无法访问"
	message := "分享链接暂时无法打开，请稍后再试。"
	switch {
	case errors.Is(err, errNotFound), errors.Is(err, errTargetMissing), errors.Is(err, errWebDisabled):
		status = http.StatusNotFound
		jsonMsg = "share link not found"
		title = "链接不存在或已关闭"
		message = "这个只读分享链接不存在、已撤销或已关闭网页版。"
	case errors.Is(err, errExpired):
		status = http.StatusGone
		jsonMsg = "share link expired"
		title = "链接已过期"
		message = "这个只读分享链接已超过有效期。"
	case errors.Is(err, errRecommendUnavailable):
		status = http.StatusServiceUnavailable
		jsonMsg = "recommended feed temporarily unavailable"
		title = "暂时不可用"
		message = "推荐内容暂时无法加载，请稍后再试。"
	case errors.Is(err, errHostFailed):
		status = http.StatusServiceUnavailable
		jsonMsg = "share service temporarily unavailable"
		title = "暂时不可用"
		message = "分享内容暂时无法加载，请稍后再试。"
	}
	if kind == responseKindJSON {
		body, _ := json.Marshal(map[string]string{"error": jsonMsg})
		return plugin.PublicHTTPResponse{
			Status:      status,
			ContentType: contentTypeJSON,
			Body:        body,
		}
	}
	var buf bytes.Buffer
	if templateErr := shareErrorTemplate.Execute(&buf, shareErrorPage{Title: title, Message: message}); templateErr != nil {
		return plugin.PublicHTTPResponse{Status: status, ContentType: contentTypeHTML, Body: []byte("无法访问")}
	}
	return plugin.PublicHTTPResponse{
		Status:      status,
		ContentType: contentTypeHTML,
		Body:        buf.Bytes(),
	}
}
