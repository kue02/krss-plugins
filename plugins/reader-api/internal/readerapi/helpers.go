package readerapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/multipart"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kue02/krss/sdk/plugin"
)

// ---------------------------------------------------------------------------
// 响应
// ---------------------------------------------------------------------------

func jsonResponse(status int, v any) plugin.APIHTTPResponse {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return plugin.APIHTTPResponse{
		Status:      status,
		ContentType: "application/json; charset=utf-8",
		Body:        buf.Bytes(),
	}
}

func rawResponse(status int, contentType, body string, headers map[string]string) plugin.APIHTTPResponse {
	return plugin.APIHTTPResponse{
		Status:      status,
		ContentType: contentType,
		Headers:     headers,
		Body:        []byte(body),
	}
}

func textResponse(status int, body string) plugin.APIHTTPResponse {
	return rawResponse(status, "text/plain; charset=utf-8", body, nil)
}

func errorResp(status int, message string) plugin.APIHTTPResponse {
	return textResponse(status, message)
}

func greaderUnauthorized() plugin.APIHTTPResponse {
	return rawResponse(401, "text/plain; charset=utf-8", "Unauthorized\r\n", map[string]string{
		"X-Reader-Google-Bad-Token": "true",
		"WWW-Authenticate":          `Basic realm="Krss Reader API"`,
	})
}

func hostFailureResp(err error) plugin.APIHTTPResponse {
	msg := "Krss host error"
	if err != nil {
		msg = "Krss host error: " + err.Error()
	}
	return errorResp(502, msg)
}

// ---------------------------------------------------------------------------
// 请求头 / 表单
// ---------------------------------------------------------------------------

func headerValue(headers map[string]string, name string) string {
	for k, v := range headers {
		if strings.EqualFold(k, name) {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func mergeValues(dst, src url.Values) {
	for k, list := range src {
		dst[k] = append(dst[k], list...)
	}
}

func parseRequestValues(req plugin.APIHTTPRequest) (url.Values, error) {
	values := url.Values{}
	if strings.TrimSpace(req.Query) != "" {
		q, err := url.ParseQuery(req.Query)
		if err != nil {
			return nil, fmt.Errorf("invalid query string: %w", err)
		}
		mergeValues(values, q)
	}
	if len(req.Body) == 0 {
		return values, nil
	}
	ct := headerValue(req.Headers, "Content-Type")
	mediaType, params, err := mime.ParseMediaType(ct)
	if err != nil || mediaType == "" {
		mediaType = "application/x-www-form-urlencoded"
		params = nil
	}
	switch strings.ToLower(mediaType) {
	case "application/x-www-form-urlencoded":
		form, err := url.ParseQuery(string(req.Body))
		if err != nil {
			return nil, fmt.Errorf("invalid form body: %w", err)
		}
		mergeValues(values, form)
	case "multipart/form-data":
		boundary := ""
		if params != nil {
			boundary = params["boundary"]
		}
		if boundary == "" {
			return nil, errors.New("multipart body missing boundary")
		}
		reader := multipart.NewReader(bytes.NewReader(req.Body), boundary)
		for {
			part, err := reader.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, fmt.Errorf("invalid multipart body: %w", err)
			}
			if part.FileName() != "" {
				_ = part.Close()
				continue
			}
			raw, err := io.ReadAll(io.LimitReader(part, 1<<20))
			_ = part.Close()
			if err != nil {
				return nil, err
			}
			values.Add(part.FormName(), string(raw))
		}
	default:
		// 未知 Content-Type 时尽量按 urlencoded 尝试（部分第三方客户端不设头）。
		if form, err := url.ParseQuery(string(req.Body)); err == nil {
			mergeValues(values, form)
		}
	}
	return values, nil
}

func firstValue(values url.Values, key string) string {
	list := values[key]
	if len(list) == 0 {
		return ""
	}
	return list[0]
}

// ---------------------------------------------------------------------------
// 时间工具
// ---------------------------------------------------------------------------

func parseTimeField(raw string) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	return time.Time{}
}

// parseLooseUnix 把纯数字时间戳按长度宽容解析：≥16 位微秒，≥13 位毫秒，其余秒。
func parseLooseUnix(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	if strings.ContainsAny(s, ".eE+-") {
		return time.Time{}, false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return time.Time{}, false
		}
	}
	s = strings.TrimLeft(s, "0")
	if s == "" {
		return time.Time{}, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return time.Time{}, false
	}
	switch {
	case len(s) >= 16:
		return time.UnixMicro(n).UTC(), true
	case len(s) >= 13:
		return time.UnixMilli(n).UTC(), true
	default:
		return time.Unix(n, 0).UTC(), true
	}
}

func parseUnixSecondsLoose(raw string) int64 {
	t, ok := parseLooseUnix(raw)
	if !ok {
		return 0
	}
	return t.Unix()
}

func unixMicro(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixNano() / 1e3
}

func unixMillis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixNano() / 1e6
}

func entryPublished(e plugin.HostEntry) time.Time {
	if t := parseTimeField(e.PublishedAt); !t.IsZero() {
		return t
	}
	return parseTimeField(e.CreatedAt)
}

func entryCreated(e plugin.HostEntry) time.Time {
	if t := parseTimeField(e.CreatedAt); !t.IsZero() {
		return t
	}
	return parseTimeField(e.PublishedAt)
}

func entryUpdated(e plugin.HostEntry) time.Time {
	if t := parseTimeField(e.UpdatedAt); !t.IsZero() {
		return t
	}
	if t := entryPublished(e); !t.IsZero() {
		return t
	}
	return parseTimeField(e.CreatedAt)
}

// ---------------------------------------------------------------------------
// 凭据与 token
// ---------------------------------------------------------------------------

func hmacHex(key, message string) string {
	mac := hmac.New(sha256.New, []byte(key))
	_, _ = mac.Write([]byte(message))
	return hex.EncodeToString(mac.Sum(nil))
}

func (c Config) authToken() string {
	return c.GReaderUsername + "/" + hmacHex(c.GReaderPassword, "krss-reader-api:auth:"+c.GReaderUsername)
}

func (c Config) actionToken() string {
	token := hmacHex(c.GReaderPassword, "krss-reader-api:action:"+c.GReaderUsername)
	if len(token) > 57 {
		return token[:57]
	}
	return token
}

func constantTimeEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// ---------------------------------------------------------------------------
// 订阅 / 文件夹目录
// ---------------------------------------------------------------------------

type catalog struct {
	feeds        []plugin.HostFeed
	folders      []plugin.HostFolder
	folderByID   map[string]plugin.HostFolder
	folderPath   map[string]string
	folderByPath map[string]plugin.HostFolder
	feedByID     map[string]plugin.HostFeed
	feedByURL    map[string]plugin.HostFeed
	children     map[string][]string
}

func (p *Plugin) loadCatalog(ctx context.Context) (*catalog, error) {
	if p.host == nil {
		return nil, errors.New("宿主接口不可用")
	}
	feeds, err := p.host.HostFeeds(ctx)
	if err != nil {
		return nil, err
	}
	folders, err := p.host.HostFolders(ctx)
	if err != nil {
		return nil, err
	}
	cat := &catalog{
		feeds:        feeds,
		folders:      folders,
		folderByID:   map[string]plugin.HostFolder{},
		folderPath:   map[string]string{},
		folderByPath: map[string]plugin.HostFolder{},
		feedByID:     map[string]plugin.HostFeed{},
		feedByURL:    map[string]plugin.HostFeed{},
		children:     map[string][]string{},
	}
	for _, f := range folders {
		cat.folderByID[f.ID] = f
		parent := strings.TrimSpace(f.ParentID)
		if parent != "" {
			cat.children[parent] = append(cat.children[parent], f.ID)
		}
	}
	// 文件夹完整路径：父路径 + "/" + 名称；防环。
	var resolve func(id string, seen map[string]bool) string
	resolve = func(id string, seen map[string]bool) string {
		if id == "" || seen[id] {
			return ""
		}
		if path, ok := cat.folderPath[id]; ok {
			return path
		}
		folder, ok := cat.folderByID[id]
		if !ok {
			return ""
		}
		seen[id] = true
		parentPath := resolve(strings.TrimSpace(folder.ParentID), seen)
		delete(seen, id)
		name := strings.TrimSpace(folder.Name)
		if name == "" {
			name = folder.ID
		}
		path := name
		if parentPath != "" {
			path = parentPath + "/" + name
		}
		cat.folderPath[id] = path
		return path
	}
	for _, f := range folders {
		path := resolve(f.ID, map[string]bool{})
		if path != "" {
			cat.folderByPath[path] = f
		}
	}
	for _, feed := range feeds {
		cat.feedByID[feed.ID] = feed
		url := strings.TrimSpace(feed.URL)
		if url != "" {
			cat.feedByURL[url] = feed
		}
	}
	return cat, nil
}

func (c *catalog) labelForFeed(feed plugin.HostFeed) string {
	if c == nil {
		return ""
	}
	return c.folderPath[strings.TrimSpace(feed.FolderID)]
}

func (c *catalog) folderSubtreeIDs(id string) []string {
	if c == nil || id == "" {
		return nil
	}
	if _, ok := c.folderByID[id]; !ok {
		return nil
	}
	out := []string{id}
	seen := map[string]bool{id: true}
	queue := []string{id}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, child := range c.children[cur] {
			if seen[child] {
				continue
			}
			seen[child] = true
			out = append(out, child)
			queue = append(queue, child)
		}
	}
	return out
}

func (c *catalog) folderSubtreeFeedIDs(id string) []string {
	ids := c.folderSubtreeIDs(id)
	if len(ids) == 0 {
		return nil
	}
	set := map[string]bool{}
	for _, folderID := range ids {
		set[folderID] = true
	}
	var out []string
	for _, feed := range c.feeds {
		if set[strings.TrimSpace(feed.FolderID)] {
			out = append(out, feed.ID)
		}
	}
	return out
}

func (c *catalog) findFeed(raw string) (plugin.HostFeed, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return plugin.HostFeed{}, false
	}
	if strings.HasPrefix(s, "feed/") {
		s = strings.TrimPrefix(s, "feed/")
	}
	if f, ok := c.feedByID[s]; ok {
		return f, true
	}
	if f, ok := c.feedByURL[s]; ok {
		return f, true
	}
	if decoded, err := url.PathUnescape(s); err == nil {
		if f, ok := c.feedByURL[decoded]; ok {
			return f, true
		}
	}
	return plugin.HostFeed{}, false
}

func labelRaw(raw string) string {
	s := strings.TrimSpace(raw)
	switch {
	case strings.HasPrefix(s, "user/-/label/"):
		s = strings.TrimPrefix(s, "user/-/label/")
	case strings.HasPrefix(s, "label/"):
		s = strings.TrimPrefix(s, "label/")
	}
	s = strings.TrimPrefix(s, "/")
	if decoded, err := url.PathUnescape(s); err == nil && strings.Contains(s, "%") {
		s = decoded
	}
	return s
}

func (c *catalog) findFolderByLabel(raw string) (plugin.HostFolder, string, bool) {
	label := labelRaw(raw)
	if label == "" {
		return plugin.HostFolder{}, "", false
	}
	if f, ok := c.folderByPath[label]; ok {
		return f, label, true
	}
	for _, f := range c.folders {
		if strings.TrimSpace(f.Name) == label {
			return f, c.folderPath[f.ID], true
		}
	}
	return plugin.HostFolder{}, "", false
}

func (c *catalog) folderNewestTime(folderID string) time.Time {
	ids := map[string]bool{}
	for _, id := range c.folderSubtreeIDs(folderID) {
		ids[id] = true
	}
	var newest time.Time
	for _, feed := range c.feeds {
		if !ids[strings.TrimSpace(feed.FolderID)] {
			continue
		}
		if t := parseTimeField(feed.LastFetchedAt); t.After(newest) {
			newest = t
		}
	}
	return newest
}

func (c *catalog) maxLastFetched() time.Time {
	var newest time.Time
	for _, feed := range c.feeds {
		if t := parseTimeField(feed.LastFetchedAt); t.After(newest) {
			newest = t
		}
	}
	return newest
}

// ---------------------------------------------------------------------------
// 条目 ID / 条目 JSON
// ---------------------------------------------------------------------------

const longItemIDPrefix = "tag:google.com,2005:reader/item/"

func isAllHex(s string) bool {
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return s != ""
}

func isAllDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// parseEntryID 兼容长格式 hex、16 位无前缀 hex（Reeder）与十进制（Liferea / FreshRSS）。
func parseEntryID(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("空条目 ID")
	}
	if strings.HasPrefix(s, longItemIDPrefix) {
		rest := strings.TrimPrefix(s, longItemIDPrefix)
		if !isAllHex(rest) || len(rest) > 16 {
			return "", fmt.Errorf("非法条目 ID: %s", raw)
		}
		n, err := strconv.ParseUint(rest, 16, 64)
		if err != nil || n == 0 {
			return "", fmt.Errorf("非法条目 ID: %s", raw)
		}
		return strconv.FormatUint(n, 10), nil
	}
	if len(s) == 16 && isAllHex(s) {
		n, err := strconv.ParseUint(s, 16, 64)
		if err != nil || n == 0 {
			return "", fmt.Errorf("非法条目 ID: %s", raw)
		}
		return strconv.FormatUint(n, 10), nil
	}
	if !isAllDigits(s) {
		return "", fmt.Errorf("非法条目 ID: %s", raw)
	}
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil || n == 0 {
		return "", fmt.Errorf("非法条目 ID: %s", raw)
	}
	return strconv.FormatUint(n, 10), nil
}

func longHexEntryID(entryID string) string {
	n, err := strconv.ParseUint(strings.TrimSpace(entryID), 10, 64)
	if err != nil {
		return fmt.Sprintf("%016x", 0)
	}
	return fmt.Sprintf("%016x", n)
}

func entryIDInt(entryID string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(entryID), 10, 64)
	return n
}

type contentBlock struct {
	Direction string `json:"direction"`
	Content   string `json:"content"`
}

type hrefItem struct {
	Href string `json:"href"`
	Type string `json:"type,omitempty"`
}

type originBlock struct {
	StreamID string `json:"streamId"`
	Title    string `json:"title"`
	HTMLURL  string `json:"htmlUrl"`
}

type enclosureItem struct {
	Href string `json:"href"`
	URL  string `json:"url"`
	Type string `json:"type,omitempty"`
}

type greaderItem struct {
	ID            string          `json:"id"`
	CrawlTimeMsec string          `json:"crawlTimeMsec"`
	TimestampUsec string          `json:"timestampUsec"`
	Published     int64           `json:"published"`
	Updated       int64           `json:"updated"`
	Title         string          `json:"title"`
	Author        string          `json:"author"`
	Categories    []string        `json:"categories"`
	Canonical     []hrefItem      `json:"canonical,omitempty"`
	Alternate     []hrefItem      `json:"alternate,omitempty"`
	Summary       contentBlock    `json:"summary"`
	Content       contentBlock    `json:"content"`
	Origin        originBlock     `json:"origin"`
	Enclosure     []enclosureItem `json:"enclosure,omitempty"`
}

func buildGreaderItem(entry plugin.HostEntry, cat *catalog) greaderItem {
	feed, _ := cat.feedByID[strings.TrimSpace(entry.FeedID)]
	feedTitle := strings.TrimSpace(entry.FeedTitle)
	if feedTitle == "" {
		feedTitle = strings.TrimSpace(feed.Title)
	}
	published := entryPublished(entry)
	created := entryCreated(entry)
	updated := entryUpdated(entry)
	categories := []string{"user/-/state/com.google/reading-list"}
	if label := cat.labelForFeed(feed); label != "" {
		categories = append(categories, "user/-/label/"+label)
	}
	if entry.Read {
		categories = append(categories, "user/-/state/com.google/read")
	}
	if entry.Starred {
		categories = append(categories, "user/-/state/com.google/starred")
	}
	summaryHTML := html.EscapeString(entry.Summary)
	contentHTML := summaryHTML
	if strings.TrimSpace(entry.Content) != "" {
		contentHTML = entry.Content
	}
	item := greaderItem{
		ID:            longItemIDPrefix + longHexEntryID(entry.ID),
		CrawlTimeMsec: strconv.FormatInt(unixMillis(created), 10),
		TimestampUsec: strconv.FormatInt(unixMicro(published), 10),
		Published:     published.Unix(),
		Updated:       updated.Unix(),
		Title:         entry.Title,
		Author:        entry.Author,
		Categories:    categories,
		Summary:       contentBlock{Direction: "ltr", Content: summaryHTML},
		Content:       contentBlock{Direction: "ltr", Content: contentHTML},
		Origin: originBlock{
			StreamID: "feed/" + strings.TrimSpace(entry.FeedID),
			Title:    feedTitle,
			HTMLURL:  feed.SiteURL,
		},
	}
	if published.IsZero() {
		item.Published = 0
		item.TimestampUsec = "0"
	}
	if updated.IsZero() {
		item.Updated = 0
	}
	if created.IsZero() {
		item.CrawlTimeMsec = "0"
	}
	if strings.TrimSpace(entry.URL) != "" {
		item.Canonical = []hrefItem{{Href: entry.URL}}
		item.Alternate = []hrefItem{{Href: entry.URL, Type: "text/html"}}
	}
	if strings.TrimSpace(entry.EnclosureURL) != "" {
		item.Enclosure = []enclosureItem{{
			Href: entry.EnclosureURL,
			URL:  entry.EnclosureURL,
			Type: entry.EnclosureType,
		}}
	}
	return item
}

// entryQueryKey 用于单测/排序稳定的字符串化 sort 辅助。
func sortFeedIDs(ids []string) []string {
	out := append([]string(nil), ids...)
	sort.SliceStable(out, func(i, j int) bool {
		ai, _ := strconv.Atoi(out[i])
		aj, _ := strconv.Atoi(out[j])
		return ai < aj
	})
	return out
}

// basicAuth 解析 Authorization: Basic。
func parseBasicAuth(value string) (string, string, bool) {
	if !strings.HasPrefix(strings.ToLower(value), "basic ") {
		return "", "", false
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value[6:]))
	if err != nil {
		return "", "", false
	}
	parts := strings.SplitN(string(raw), ":", 2)
	if len(parts) != 2 {
		return "", "", false
	}
	return parts[0], parts[1], true
}
