package readerapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/kue02/krss/sdk/plugin"
)

func normalizeGReaderPath(raw string) string {
	p := strings.TrimSpace(raw)
	if i := strings.Index(p, "?"); i >= 0 {
		p = p[:i]
	}
	p = strings.TrimPrefix(p, "/")
	for _, prefix := range []string{"reader/api/greader.php", "api/greader.php", "greader.php"} {
		if p == prefix {
			p = ""
			break
		}
		if strings.HasPrefix(p, prefix+"/") {
			p = strings.TrimPrefix(p, prefix+"/")
			break
		}
	}
	if p == "" || p == "reader" {
		return "/"
	}
	switch {
	case p == "api/0":
		return "/reader/api/0"
	case strings.HasPrefix(p, "reader/api/0/"):
		return "/" + p
	case strings.HasPrefix(p, "api/0/"):
		return "/reader/api/0/" + strings.TrimPrefix(p, "api/0/")
	case strings.HasPrefix(p, "reader/accounts/"):
		return "/accounts/" + strings.TrimPrefix(p, "reader/accounts/")
	case p == "accounts/ClientLogin":
		return "/accounts/ClientLogin"
	}
	return "/" + p
}

func validateGReaderAuthHeader(cfg Config, req plugin.APIHTTPRequest) bool {
	auth := headerValue(req.Headers, "Authorization")
	if auth == "" {
		return false
	}
	lower := strings.ToLower(auth)
	switch {
	case strings.HasPrefix(lower, "googlelogin "):
		val := strings.TrimSpace(auth[len("googlelogin "):])
		if strings.HasPrefix(strings.ToLower(val), "auth=") {
			val = strings.TrimSpace(val[len("auth="):])
		}
		return constantTimeEqual(val, cfg.authToken())
	case strings.HasPrefix(lower, "bearer "):
		val := strings.TrimSpace(auth[len("bearer "):])
		return constantTimeEqual(val, cfg.actionToken())
	case strings.HasPrefix(lower, "basic "):
		user, pass, ok := parseBasicAuth(auth)
		if !ok {
			return false
		}
		return constantTimeEqual(user, cfg.GReaderUsername) && constantTimeEqual(pass, cfg.GReaderPassword)
	default:
		return false
	}
}

func authorizeGReader(cfg Config, req plugin.APIHTTPRequest, values url.Values) bool {
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "POST" || method == "PUT" {
		headerOK := validateGReaderAuthHeader(cfg, req)
		token := strings.TrimSpace(firstValue(values, "T"))
		if headerOK {
			return token == "" || token == "x" || constantTimeEqual(token, cfg.actionToken())
		}
		return token != "" && constantTimeEqual(token, cfg.actionToken())
	}
	return validateGReaderAuthHeader(cfg, req)
}

func (p *Plugin) serveGReader(ctx context.Context, cfg Config, req plugin.APIHTTPRequest) (plugin.APIHTTPResponse, error) {
	if !cfg.GReaderEnabled {
		return textResponse(404, "Google Reader API is disabled"), nil
	}
	path := normalizeGReaderPath(req.Path)
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = "GET"
	}
	if path == "/" || path == "/reader/api/0" || path == "/reader/api/0/" {
		if method == "GET" || method == "HEAD" {
			return textResponse(200, "OK"), nil
		}
		return errorResp(405, "Method Not Allowed"), nil
	}

	values, err := parseRequestValues(req)
	if err != nil {
		return errorResp(400, err.Error()), nil
	}

	if path == "/accounts/ClientLogin" {
		return p.handleClientLogin(cfg, req, values), nil
	}

	if !strings.HasPrefix(path, "/reader/api/0/") {
		return textResponse(404, "Not Found"), nil
	}
	if !authorizeGReader(cfg, req, values) {
		return greaderUnauthorized(), nil
	}

	sub := strings.TrimPrefix(path, "/reader/api/0/")
	switch {
	case sub == "token":
		return textResponse(200, cfg.actionToken()), nil
	case sub == "user-info":
		return jsonResponse(200, map[string]any{
			"userId":        cfg.GReaderUsername,
			"userName":      cfg.GReaderUsername,
			"userProfileId": cfg.GReaderUsername,
			"userEmail":     cfg.GReaderUsername,
		}), nil
	case sub == "subscription/list":
		return p.handleSubscriptionList(ctx, req), nil
	case sub == "tag/list":
		return p.handleTagList(ctx, req), nil
	case sub == "unread-count":
		return p.handleUnreadCount(ctx, req), nil
	case sub == "stream/items/ids":
		return p.handleStreamItemsIDs(ctx, req, values, ""), nil
	case sub == "stream/items/contents":
		return p.handleStreamItemsContents(ctx, req, values), nil
	case sub == "stream/contents":
		return p.handleStreamContents(ctx, req, values, ""), nil
	case strings.HasPrefix(sub, "stream/contents/"):
		stream := strings.TrimPrefix(sub, "stream/contents/")
		return p.handleStreamContents(ctx, req, values, stream), nil
	case sub == "edit-tag":
		return p.handleEditTag(ctx, req, values), nil
	case sub == "mark-all-as-read":
		return p.handleMarkAllAsRead(ctx, req, values), nil
	case sub == "search/items/ids":
		return p.handleSearchItemsIDs(ctx, req, values), nil
	case sub == "subscription/edit":
		return p.handleSubscriptionEdit(ctx, req, values), nil
	case sub == "subscription/quickadd":
		return p.handleSubscriptionQuickAdd(ctx, req, values), nil
	case sub == "rename-tag":
		return p.handleRenameTag(ctx, req, values), nil
	case sub == "disable-tag":
		return errorResp(501, "Not Implemented"), nil
	case sub == "preference/list":
		return jsonResponse(200, map[string]any{"prefs": []any{}}), nil
	case sub == "preference/stream/list":
		return jsonResponse(200, map[string]any{"preference_streams": []any{}}), nil
	default:
		return textResponse(404, "Not Found"), nil
	}
}

func (p *Plugin) handleClientLogin(cfg Config, req plugin.APIHTTPRequest, values url.Values) plugin.APIHTTPResponse {
	email := strings.TrimSpace(firstValue(values, "Email"))
	passwd := firstValue(values, "Passwd")
	if !constantTimeEqual(email, cfg.GReaderUsername) || !constantTimeEqual(passwd, cfg.GReaderPassword) {
		return greaderUnauthorized()
	}
	token := cfg.authToken()
	if strings.EqualFold(strings.TrimSpace(firstValue(values, "output")), "json") {
		return jsonResponse(200, map[string]string{
			"SID":  token,
			"LSID": "null",
			"Auth": token,
		})
	}
	return rawResponse(200, "text/plain; charset=US-ASCII",
		fmt.Sprintf("SID=%s\nLSID=null\nAuth=%s\n", token, token), nil)
}

func (p *Plugin) handleSubscriptionList(ctx context.Context, req plugin.APIHTTPRequest) plugin.APIHTTPResponse {
	cat, err := p.loadCatalog(ctx)
	if err != nil {
		return hostFailureResp(err)
	}
	base := strings.TrimRight(strings.TrimSpace(req.BaseURL), "/")
	subs := make([]map[string]any, 0, len(cat.feeds))
	for _, feed := range cat.feeds {
		item := map[string]any{
			"id":    "feed/" + feed.ID,
			"title": feed.Title,
			"url":   feed.URL,
		}
		if feed.SiteURL != "" {
			item["htmlUrl"] = feed.SiteURL
		} else {
			item["htmlUrl"] = ""
		}
		if iconPath := strings.TrimSpace(feed.IconPath); iconPath != "" {
			segs := strings.Split(strings.TrimLeft(iconPath, "/"), "/")
			for i := range segs {
				segs[i] = url.PathEscape(segs[i])
			}
			item["iconUrl"] = base + "/icons/" + strings.Join(segs, "/")
		}
		categories := []map[string]string{}
		if label := cat.labelForFeed(feed); label != "" {
			categories = append(categories, map[string]string{
				"id":    "user/-/label/" + label,
				"label": label,
			})
		}
		item["categories"] = categories
		subs = append(subs, item)
	}
	return jsonResponse(200, map[string]any{"subscriptions": subs})
}

func (p *Plugin) handleTagList(ctx context.Context, req plugin.APIHTTPRequest) plugin.APIHTTPResponse {
	cat, err := p.loadCatalog(ctx)
	if err != nil {
		return hostFailureResp(err)
	}
	stats, err := p.host.HostStats(ctx)
	if err != nil {
		return hostFailureResp(err)
	}
	tags := []map[string]any{
		{"id": "user/-/state/com.google/starred"},
		{"id": "user/-/state/com.google/reading-list"},
	}
	for _, folder := range cat.folders {
		path := cat.folderPath[folder.ID]
		if path == "" {
			continue
		}
		tag := map[string]any{
			"id":    "user/-/label/" + path,
			"type":  "folder",
			"label": path,
		}
		if count, ok := stats.FolderUnread[folder.ID]; ok {
			tag["unread_count"] = count
		} else {
			tag["unread_count"] = 0
		}
		tags = append(tags, tag)
	}
	return jsonResponse(200, map[string]any{"tags": tags})
}

func newestMicro(t time.Time) string {
	if t.IsZero() {
		return "0"
	}
	return strconv.FormatInt(unixMicro(t), 10)
}

func (p *Plugin) handleUnreadCount(ctx context.Context, req plugin.APIHTTPRequest) plugin.APIHTTPResponse {
	cat, err := p.loadCatalog(ctx)
	if err != nil {
		return hostFailureResp(err)
	}
	stats, err := p.host.HostStats(ctx)
	if err != nil {
		return hostFailureResp(err)
	}
	counts := make([]map[string]any, 0, len(cat.feeds)+len(cat.folders)+1)
	for _, feed := range cat.feeds {
		counts = append(counts, map[string]any{
			"id":                      "feed/" + feed.ID,
			"count":                   stats.FeedUnread[feed.ID],
			"newestItemTimestampUsec": newestMicro(parseTimeField(feed.LastFetchedAt)),
		})
	}
	for _, folder := range cat.folders {
		path := cat.folderPath[folder.ID]
		if path == "" {
			continue
		}
		counts = append(counts, map[string]any{
			"id":                      "user/-/label/" + path,
			"count":                   stats.FolderUnread[folder.ID],
			"newestItemTimestampUsec": newestMicro(cat.folderNewestTime(folder.ID)),
		})
	}
	counts = append(counts, map[string]any{
		"id":                      "user/-/state/com.google/reading-list",
		"count":                   stats.TotalUnread,
		"newestItemTimestampUsec": newestMicro(cat.maxLastFetched()),
	})
	return jsonResponse(200, map[string]any{
		"max":          stats.TotalUnread,
		"unreadcounts": counts,
	})
}

// ---------------------------------------------------------------------------
// stream 查询解析与条目抓取
// ---------------------------------------------------------------------------

type streamQuery struct {
	all            bool
	feedIDs        []string
	folderID       string
	unreadOnly     *bool
	starredOnly    bool
	excludeStarred bool
	keyword        string
	beforeID       string
	afterID        string
	sort           string
	before         string
	after          string
	fullContent    bool
	empty          bool
}

func (q streamQuery) toHostQuery(offset, limit int) plugin.HostEntriesQuery {
	hq := plugin.HostEntriesQuery{
		All:         q.all,
		FeedIDs:     append([]string(nil), q.feedIDs...),
		FolderID:    q.folderID,
		UnreadOnly:  q.unreadOnly,
		StarredOnly: q.starredOnly,
		Keyword:     q.keyword,
		BeforeID:    q.beforeID,
		AfterID:     q.afterID,
		Sort:        q.sort,
		Before:      q.before,
		After:       q.after,
		FullContent: q.fullContent,
		Offset:      offset,
		Limit:       limit,
	}
	return hq
}

type resolvedStream struct {
	streamID string
	title    string
	query    streamQuery
}

func resolveStream(raw string, cat *catalog) resolvedStream {
	s := strings.TrimSpace(raw)
	if s == "" {
		return resolvedStream{streamID: "user/-/state/com.google/reading-list", title: "Reading List", query: streamQuery{all: true}}
	}
	switch {
	case s == "reading-list" || s == "user/-/state/com.google/reading-list":
		return resolvedStream{streamID: "user/-/state/com.google/reading-list", title: "Reading List", query: streamQuery{all: true}}
	case s == "starred" || s == "user/-/state/com.google/starred":
		return resolvedStream{streamID: "user/-/state/com.google/starred", title: "Starred", query: streamQuery{all: true, starredOnly: true}}
	case s == "read" || s == "user/-/state/com.google/read":
		unread := false
		return resolvedStream{streamID: "user/-/state/com.google/read", title: "Read", query: streamQuery{all: true, unreadOnly: &unread}}
	case strings.HasPrefix(s, "user/-/label/") || strings.HasPrefix(s, "label/"):
		if folder, path, ok := cat.findFolderByLabel(s); ok {
			return resolvedStream{
				streamID: "user/-/label/" + path,
				title:    path,
				query:    streamQuery{folderID: folder.ID},
			}
		}
		return resolvedStream{streamID: s, title: labelRaw(s), query: streamQuery{empty: true}}
	case strings.HasPrefix(s, "feed/"):
		rest := strings.TrimPrefix(s, "feed/")
		if feed, ok := cat.findFeed(rest); ok {
			title := strings.TrimSpace(feed.Title)
			if title == "" {
				title = "Feed"
			}
			return resolvedStream{
				streamID: "feed/" + feed.ID,
				title:    title,
				query:    streamQuery{feedIDs: []string{feed.ID}},
			}
		}
		return resolvedStream{streamID: s, title: rest, query: streamQuery{empty: true}}
	default:
		if feed, ok := cat.findFeed(s); ok {
			title := strings.TrimSpace(feed.Title)
			if title == "" {
				title = "Feed"
			}
			return resolvedStream{streamID: "feed/" + feed.ID, title: title, query: streamQuery{feedIDs: []string{feed.ID}}}
		}
		return resolvedStream{streamID: s, title: s, query: streamQuery{empty: true}}
	}
}

func applyTagFilters(q *streamQuery, values url.Values) {
	process := func(raw string, include bool) {
		tag := strings.TrimSpace(raw)
		if tag == "" {
			return
		}
		switch {
		case strings.HasSuffix(tag, "/read") || tag == "read":
			// include read => only read; exclude read => only unread
			if include {
				v := false
				q.unreadOnly = &v
			} else {
				v := true
				q.unreadOnly = &v
			}
		case strings.HasSuffix(tag, "/starred") || tag == "starred":
			if include {
				q.starredOnly = true
			} else {
				q.excludeStarred = true
			}
		case strings.HasSuffix(tag, "/kept-unread") || strings.HasSuffix(tag, "/unread") || tag == "kept-unread" || tag == "unread":
			if include {
				v := true
				q.unreadOnly = &v
			} else {
				v := false
				q.unreadOnly = &v
			}
		}
	}
	for _, raw := range values["it"] {
		for _, part := range strings.Split(raw, ",") {
			process(part, true)
		}
	}
	for _, raw := range values["xt"] {
		for _, part := range strings.Split(raw, ",") {
			process(part, false)
		}
	}
	if q.starredOnly && q.excludeStarred {
		q.empty = true
	}
}

func parseStreamPaging(values url.Values) (offset, limit int, sortOrder string, err error) {
	limit = 50
	if raw := strings.TrimSpace(firstValue(values, "n")); raw != "" {
		n, convErr := strconv.Atoi(raw)
		if convErr != nil {
			return 0, 0, "", fmt.Errorf("invalid n: %s", raw)
		}
		if n <= 0 {
			n = 50
		}
		if n > 1000 {
			n = 1000
		}
		limit = n
	}
	if raw := strings.TrimSpace(firstValue(values, "c")); raw != "" {
		c, convErr := strconv.Atoi(raw)
		if convErr != nil || c < 0 {
			return 0, 0, "", fmt.Errorf("invalid continuation: %s", raw)
		}
		offset = c
	}
	sortOrder = ""
	if strings.EqualFold(strings.TrimSpace(firstValue(values, "r")), "o") {
		sortOrder = "id_asc"
	}
	return offset, limit, sortOrder, nil
}

func applyTimeFilters(q *streamQuery, values url.Values) {
	if raw := strings.TrimSpace(firstValue(values, "ot")); raw != "" {
		if t, ok := parseLooseUnix(raw); ok {
			q.before = t.Format(time.RFC3339)
		}
	}
	if raw := strings.TrimSpace(firstValue(values, "nt")); raw != "" {
		if t, ok := parseLooseUnix(raw); ok {
			q.after = t.Format(time.RFC3339)
		}
	}
}

// fetchEntriesPage 从宿主拉取 stream 页面；标准查询按 100 分批，excludeStarred 时扫描过滤。
func (p *Plugin) fetchEntriesPage(ctx context.Context, q streamQuery, offset, limit int, fullContent bool) ([]plugin.HostEntry, int, error) {
	if q.empty {
		return []plugin.HostEntry{}, 0, nil
	}
	if offset < 0 {
		offset = 0
	}
	if limit < 1 {
		limit = 1
	}
	q.fullContent = q.fullContent || fullContent
	if q.excludeStarred {
		var all []plugin.HostEntry
		scanOffset := 0
		for {
			hq := q.toHostQuery(scanOffset, 100)
			res, err := p.host.HostEntriesPage(ctx, hq)
			if err != nil {
				return nil, 0, err
			}
			if len(res.Entries) == 0 {
				break
			}
			for _, entry := range res.Entries {
				if !entry.Starred {
					all = append(all, entry)
				}
			}
			scanOffset += len(res.Entries)
			if res.Total > 0 && scanOffset >= res.Total {
				break
			}
			if len(res.Entries) < 100 && (res.Total == 0 || scanOffset >= res.Total) {
				break
			}
		}
		total := len(all)
		if offset >= total {
			return []plugin.HostEntry{}, total, nil
		}
		end := offset + limit
		if end > total {
			end = total
		}
		return all[offset:end], total, nil
	}

	var out []plugin.HostEntry
	curOffset := offset
	total := 0
	for len(out) < limit {
		pageSize := limit - len(out)
		if pageSize > 100 {
			pageSize = 100
		}
		hq := q.toHostQuery(curOffset, pageSize)
		res, err := p.host.HostEntriesPage(ctx, hq)
		if err != nil {
			return nil, 0, err
		}
		total = res.Total
		if len(res.Entries) == 0 {
			break
		}
		out = append(out, res.Entries...)
		curOffset += len(res.Entries)
		if len(out) >= limit {
			break
		}
		if total > 0 && curOffset >= total {
			break
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, total, nil
}

func (p *Plugin) fetchEntriesByIDs(ctx context.Context, ids []string) ([]plugin.HostEntry, error) {
	if len(ids) == 0 {
		return []plugin.HostEntry{}, nil
	}
	byID := make(map[string]plugin.HostEntry, len(ids))
	for start := 0; start < len(ids); start += 100 {
		end := start + 100
		if end > len(ids) {
			end = len(ids)
		}
		batch := append([]string(nil), ids[start:end]...)
		res, err := p.host.HostEntriesPage(ctx, plugin.HostEntriesQuery{
			EntryIDs:    batch,
			FullContent: true,
		})
		if err != nil {
			return nil, err
		}
		for _, entry := range res.Entries {
			byID[entry.ID] = entry
		}
	}
	out := make([]plugin.HostEntry, 0, len(ids))
	for _, id := range ids {
		if entry, ok := byID[id]; ok {
			out = append(out, entry)
		}
	}
	return out, nil
}

func streamContinuation(offset, count, total int) string {
	if total > 0 && offset+count < total {
		return strconv.Itoa(offset + count)
	}
	return ""
}

// ---------------------------------------------------------------------------
// stream/items/ids
// ---------------------------------------------------------------------------

func buildStreamQueryFromValues(values url.Values, rawStream string, cat *catalog, search bool) (resolvedStream, streamQuery, int, int, string, error) {
	resolved := resolveStream(rawStream, cat)
	q := resolved.query
	if search {
		if len(q.feedIDs) == 0 {
			// 文件夹 / 标签 / 多订阅范围在宿主搜索里不生效：退化为全局搜索。
			q = streamQuery{all: true}
		}
		q.keyword = strings.TrimSpace(firstValue(values, "q"))
	}
	applyTagFilters(&q, values)
	applyTimeFilters(&q, values)
	offset, limit, sortOrder, err := parseStreamPaging(values)
	if err != nil {
		return resolvedStream{}, streamQuery{}, 0, 0, "", err
	}
	q.sort = sortOrder
	return resolved, q, offset, limit, sortOrder, nil
}

func (p *Plugin) handleStreamItemsIDs(ctx context.Context, req plugin.APIHTTPRequest, values url.Values, pathStream string) plugin.APIHTTPResponse {
	return p.handleItemsIDs(ctx, values, pathStream, false)
}

func (p *Plugin) handleSearchItemsIDs(ctx context.Context, req plugin.APIHTTPRequest, values url.Values) plugin.APIHTTPResponse {
	return p.handleItemsIDs(ctx, values, "", true)
}

func (p *Plugin) handleItemsIDs(ctx context.Context, values url.Values, pathStream string, search bool) plugin.APIHTTPResponse {
	cat, err := p.loadCatalog(ctx)
	if err != nil {
		return hostFailureResp(err)
	}
	rawStream := strings.TrimSpace(firstValue(values, "s"))
	if pathStream != "" && rawStream == "" {
		rawStream = pathStream
	}
	_, q, offset, limit, _, err := buildStreamQueryFromValues(values, rawStream, cat, search)
	if err != nil {
		return errorResp(400, err.Error())
	}
	entries, total, err := p.fetchEntriesPage(ctx, q, offset, limit, false)
	if err != nil {
		return hostFailureResp(err)
	}
	refs := make([]map[string]any, 0, len(entries))
	for _, entry := range entries {
		refs = append(refs, map[string]any{
			"id":            entry.ID,
			"timestampUsec": strconv.FormatInt(unixMicro(entryPublished(entry)), 10),
		})
	}
	resp := map[string]any{"itemRefs": refs}
	if cont := streamContinuation(offset, len(entries), total); cont != "" {
		resp["continuation"] = cont
	}
	return jsonResponse(200, resp)
}

// ---------------------------------------------------------------------------
// stream/contents & items/contents
// ---------------------------------------------------------------------------

func (p *Plugin) handleStreamContents(ctx context.Context, req plugin.APIHTTPRequest, values url.Values, pathStream string) plugin.APIHTTPResponse {
	cat, err := p.loadCatalog(ctx)
	if err != nil {
		return hostFailureResp(err)
	}
	rawStream := strings.TrimSpace(firstValue(values, "s"))
	if pathStream != "" {
		if decoded, err := url.PathUnescape(pathStream); err == nil {
			pathStream = decoded
		}
		if rawStream == "" {
			rawStream = pathStream
		}
	}
	resolved, q, offset, limit, _, err := buildStreamQueryFromValues(values, rawStream, cat, false)
	if err != nil {
		return errorResp(400, err.Error())
	}
	entries, total, err := p.fetchEntriesPage(ctx, q, offset, limit, true)
	if err != nil {
		return hostFailureResp(err)
	}
	items := make([]greaderItem, 0, len(entries))
	var updated time.Time
	for _, entry := range entries {
		items = append(items, buildGreaderItem(entry, cat))
		if t := entryUpdated(entry); t.After(updated) {
			updated = t
		}
	}
	if updated.IsZero() {
		updated = p.nowTime()
	}
	resp := map[string]any{
		"id":      resolved.streamID,
		"title":   resolved.title,
		"updated": updated.Unix(),
		"items":   items,
	}
	if cont := streamContinuation(offset, len(entries), total); cont != "" {
		resp["continuation"] = cont
	}
	return jsonResponse(200, resp)
}

func parseItemIDs(values url.Values) ([]string, error) {
	var out []string
	for _, raw := range values["i"] {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		id, err := parseEntryID(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

func dedupStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func (p *Plugin) handleStreamItemsContents(ctx context.Context, req plugin.APIHTTPRequest, values url.Values) plugin.APIHTTPResponse {
	cat, err := p.loadCatalog(ctx)
	if err != nil {
		return hostFailureResp(err)
	}
	ids, err := parseItemIDs(values)
	if err != nil {
		return errorResp(400, err.Error())
	}
	ids = dedupStrings(ids)
	entries, err := p.fetchEntriesByIDs(ctx, ids)
	if err != nil {
		return hostFailureResp(err)
	}
	items := make([]greaderItem, 0, len(entries))
	var updated time.Time
	for _, entry := range entries {
		items = append(items, buildGreaderItem(entry, cat))
		if t := entryUpdated(entry); t.After(updated) {
			updated = t
		}
	}
	if updated.IsZero() {
		updated = p.nowTime()
	}
	return jsonResponse(200, map[string]any{
		"id":      "user/-/state/com.google/reading-list",
		"title":   "Reading List",
		"updated": updated.Unix(),
		"items":   items,
	})
}

// ---------------------------------------------------------------------------
// edit-tag / mark-all-as-read
// ---------------------------------------------------------------------------

func (p *Plugin) handleEditTag(ctx context.Context, req plugin.APIHTTPRequest, values url.Values) plugin.APIHTTPResponse {
	var ids []string
	for _, raw := range values["i"] {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		id, err := parseEntryID(raw)
		if err != nil {
			return errorResp(400, err.Error())
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return errorResp(400, "missing item id")
	}
	ids = dedupStrings(ids)

	var readWant, starWant *bool
	setBool := func(target **bool, v bool) bool {
		if *target != nil {
			return **target == v
		}
		val := v
		*target = &val
		return true
	}
	conflict := false
	applyLabel := func(raw string, add bool) {
		tag := strings.TrimSpace(raw)
		if tag == "" {
			return
		}
		switch {
		case tag == "read" || strings.HasSuffix(tag, "/read"):
			// add read => read=true; remove read => read=false
			if !setBool(&readWant, add) {
				conflict = true
			}
		case tag == "kept-unread" || tag == "unread" || strings.HasSuffix(tag, "/kept-unread") || strings.HasSuffix(tag, "/unread"):
			// add kept-unread => read=false; remove kept-unread => read=true
			if !setBool(&readWant, !add) {
				conflict = true
			}
		case tag == "starred" || strings.HasSuffix(tag, "/starred"):
			if !setBool(&starWant, add) {
				conflict = true
			}
		default:
			// 未知标签（broadcast / like / label 等）忽略。
		}
	}
	for _, raw := range values["a"] {
		for _, part := range strings.Split(raw, ",") {
			applyLabel(part, true)
		}
	}
	for _, raw := range values["r"] {
		for _, part := range strings.Split(raw, ",") {
			applyLabel(part, false)
		}
	}
	if conflict {
		return errorResp(400, "conflicting tag state")
	}
	if readWant == nil && starWant == nil {
		return textResponse(200, "OK")
	}
	if _, err := p.host.UpdateEntriesState(ctx, plugin.HostEntryStateUpdate{
		IDs:     ids,
		Read:    readWant,
		Starred: starWant,
	}); err != nil {
		return hostFailureResp(err)
	}
	return textResponse(200, "OK")
}

func (p *Plugin) handleMarkAllAsRead(ctx context.Context, req plugin.APIHTTPRequest, values url.Values) plugin.APIHTTPResponse {
	scope := strings.TrimSpace(firstValue(values, "s"))
	cat, err := p.loadCatalog(ctx)
	if err != nil {
		return hostFailureResp(err)
	}
	reqBody := plugin.HostMarkAllReadRequest{}
	if raw := strings.TrimSpace(firstValue(values, "ts")); raw != "" {
		if t, ok := parseLooseUnix(raw); ok && t.Unix() > 0 {
			reqBody.Before = t.UTC().Format(time.RFC3339)
		}
	}
	switch {
	case scope == "" || scope == "reading-list" || scope == "user/-/state/com.google/reading-list":
		// all feeds
	case strings.HasPrefix(scope, "feed/"):
		feed, ok := cat.findFeed(strings.TrimPrefix(scope, "feed/"))
		if !ok {
			return errorResp(400, "unknown feed: "+scope)
		}
		reqBody.FeedID = feed.ID
	case strings.HasPrefix(scope, "user/-/label/") || strings.HasPrefix(scope, "label/"):
		folder, _, ok := cat.findFolderByLabel(scope)
		if !ok {
			return errorResp(400, "unknown label: "+scope)
		}
		reqBody.FolderID = folder.ID
	default:
		return errorResp(400, "unsupported stream: "+scope)
	}
	if err := p.host.MarkAllRead(ctx, reqBody); err != nil {
		return hostFailureResp(err)
	}
	return textResponse(200, "OK")
}

// ---------------------------------------------------------------------------
// 订阅管理与标签
// ---------------------------------------------------------------------------

func (p *Plugin) findOrCreateFolder(ctx context.Context, cat *catalog, rawLabel string) (string, error) {
	label := strings.TrimSpace(labelRaw(rawLabel))
	if label == "" {
		return "", errors.New("empty label")
	}
	if folder, _, ok := cat.findFolderByLabel(label); ok {
		return folder.ID, nil
	}
	folder, err := p.host.CreateFolder(ctx, plugin.HostFolderInput{Name: label})
	if err != nil {
		return "", err
	}
	return folder.ID, nil
}

func validHTTPURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func (p *Plugin) handleSubscriptionEdit(ctx context.Context, req plugin.APIHTTPRequest, values url.Values) plugin.APIHTTPResponse {
	ac := strings.ToLower(strings.TrimSpace(firstValue(values, "ac")))
	if ac == "" {
		return errorResp(400, "missing ac")
	}
	cat, err := p.loadCatalog(ctx)
	if err != nil {
		return hostFailureResp(err)
	}
	firstScope := ""
	for _, raw := range values["s"] {
		if strings.TrimSpace(raw) != "" {
			firstScope = strings.TrimSpace(raw)
			break
		}
	}
	switch ac {
	case "subscribe":
		if firstScope == "" {
			return errorResp(400, "missing feed url")
		}
		feedURL := strings.TrimPrefix(firstScope, "feed/")
		feedURL = strings.TrimSpace(feedURL)
		if !validHTTPURL(feedURL) {
			return errorResp(400, "invalid feed url")
		}
		folderID := ""
		if label := strings.TrimSpace(firstValue(values, "a")); label != "" {
			folderID, err = p.findOrCreateFolder(ctx, cat, label)
			if err != nil {
				return hostFailureResp(err)
			}
		}
		title := strings.TrimSpace(firstValue(values, "t"))
		if _, err := p.host.CreateFeed(ctx, plugin.HostFeedInput{URL: feedURL, Title: title, FolderID: folderID}); err != nil {
			return errorResp(400, "subscribe failed: "+err.Error())
		}
		return textResponse(200, "OK")
	case "unsubscribe":
		if len(values["s"]) == 0 {
			return errorResp(400, "missing feed")
		}
		for _, raw := range values["s"] {
			scope := strings.TrimSpace(raw)
			if scope == "" {
				continue
			}
			feed, ok := cat.findFeed(scope)
			if !ok {
				continue
			}
			if err := p.host.DeleteFeed(ctx, feed.ID); err != nil {
				return hostFailureResp(err)
			}
		}
		return textResponse(200, "OK")
	case "edit":
		feed, ok := cat.findFeed(firstScope)
		if !ok {
			return errorResp(400, "unknown feed: "+firstScope)
		}
		update := plugin.HostFeedUpdate{}
		if _, hasTitle := values["t"]; hasTitle {
			title := strings.TrimSpace(firstValue(values, "t"))
			update.Title = &title
		}
		if label := strings.TrimSpace(firstValue(values, "a")); label != "" {
			folderID, err := p.findOrCreateFolder(ctx, cat, label)
			if err != nil {
				return hostFailureResp(err)
			}
			update.FolderID = &folderID
		} else {
			if raw := strings.TrimSpace(firstValue(values, "r")); raw != "" {
				currentPath := cat.labelForFeed(feed)
				removed := labelRaw(raw)
				if currentPath != "" && (currentPath == removed || strings.TrimSpace(feed.FolderID) == removed) {
					empty := ""
					update.FolderID = &empty
				}
			}
		}
		if update.Title != nil || update.FolderID != nil || update.URL != nil {
			if err := p.host.UpdateFeed(ctx, feed.ID, update); err != nil {
				return hostFailureResp(err)
			}
		}
		return textResponse(200, "OK")
	default:
		return errorResp(400, "unsupported ac: "+ac)
	}
}

func (p *Plugin) handleSubscriptionQuickAdd(ctx context.Context, req plugin.APIHTTPRequest, values url.Values) plugin.APIHTTPResponse {
	raw := strings.TrimSpace(firstValue(values, "quickadd"))
	if raw == "" {
		return jsonResponse(400, map[string]any{"error": "missing quickadd url"})
	}
	if !validHTTPURL(raw) {
		return jsonResponse(400, map[string]any{"error": "invalid url"})
	}
	cat, err := p.loadCatalog(ctx)
	if err != nil {
		return hostFailureResp(err)
	}
	if existing, ok := cat.findFeed(raw); ok {
		return jsonResponse(400, map[string]any{
			"error":      "already subscribed",
			"numResults": 0,
			"query":      raw,
			"streamId":   "feed/" + existing.ID,
			"streamName": existing.Title,
		})
	}
	created, err := p.host.CreateFeed(ctx, plugin.HostFeedInput{URL: raw})
	if err != nil {
		body, _ := json.Marshal(map[string]any{"error": err.Error(), "numResults": 0, "query": raw})
		var rawObj map[string]any
		_ = json.Unmarshal(body, &rawObj)
		return jsonResponse(400, rawObj)
	}
	return jsonResponse(200, map[string]any{
		"numResults": 1,
		"query":      raw,
		"streamId":   "feed/" + created.ID,
		"streamName": created.Title,
	})
}

func (p *Plugin) handleRenameTag(ctx context.Context, req plugin.APIHTTPRequest, values url.Values) plugin.APIHTTPResponse {
	oldRaw := strings.TrimSpace(firstValue(values, "s"))
	destRaw := strings.TrimSpace(firstValue(values, "dest"))
	if oldRaw == "" || destRaw == "" {
		return errorResp(400, "missing s or dest")
	}
	cat, err := p.loadCatalog(ctx)
	if err != nil {
		return hostFailureResp(err)
	}
	folder, _, ok := cat.findFolderByLabel(oldRaw)
	if !ok {
		return errorResp(400, "unknown label")
	}
	newName := strings.TrimSpace(labelRaw(destRaw))
	if newName == "" || strings.Contains(newName, "/") {
		return errorResp(400, "invalid destination label")
	}
	if err := p.host.UpdateFolder(ctx, folder.ID, plugin.HostFolderUpdate{Name: &newName}); err != nil {
		return hostFailureResp(err)
	}
	return textResponse(200, "OK")
}
