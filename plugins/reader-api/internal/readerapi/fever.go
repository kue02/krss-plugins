package readerapi

import (
	"context"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kue02/krss/sdk/plugin"
)

func feverAuthFail() plugin.APIHTTPResponse {
	return jsonResponse(200, map[string]any{"api_version": 4, "auth": 0})
}

func feverAuthOK(cfg Config, values url.Values) bool {
	key := strings.TrimSpace(firstValue(values, "api_key"))
	if key == "" {
		return false
	}
	expected := configAPIKey(cfg)
	if constantTimeEqual(strings.ToLower(key), expected) {
		return true
	}
	return constantTimeEqual(key, cfg.FeverPassword)
}

func parseCommaInts(raw string) []int64 {
	var out []int64
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		n, err := strconv.ParseInt(part, 10, 64)
		if err != nil {
			continue
		}
		out = append(out, n)
	}
	return out
}

func hasAnyZeroOrAll(ids []int64) bool {
	for _, id := range ids {
		if id == 0 {
			return true
		}
	}
	return false
}

func (p *Plugin) serveFever(ctx context.Context, cfg Config, req plugin.APIHTTPRequest) (plugin.APIHTTPResponse, error) {
	if !cfg.FeverEnabled {
		return jsonResponse(404, map[string]any{"api_version": 4, "auth": 0}), nil
	}
	values, err := parseRequestValues(req)
	if err != nil {
		return errorResp(400, err.Error()), nil
	}
	if !feverAuthOK(cfg, values) {
		return feverAuthFail(), nil
	}
	if _, hasRefresh := values["refresh"]; hasRefresh {
		return textResponse(501, "Not Implemented!"), nil
	}

	cat, err := p.loadCatalog(ctx)
	if err != nil {
		return hostFailureResp(err), nil
	}
	lastRefreshed := cat.maxLastFetched()
	if lastRefreshed.IsZero() {
		lastRefreshed = p.nowTime()
	}
	resp := map[string]any{
		"api_version":            4,
		"auth":                   1,
		"last_refreshed_on_time": lastRefreshed.Unix(),
	}

	// 写操作先执行，后续若带 unread_item_ids / saved_item_ids 返回的是更新后的集合。
	writeKind, writeErr := p.processFeverMark(ctx, values)
	if writeErr != nil {
		return hostFailureResp(writeErr), nil
	}

	requested := func(key string) bool {
		_, ok := values[key]
		return ok
	}
	if requested("groups") || requested("feeds") {
		groups, feedsGroups := p.feverGroups(ctx, cat)
		if requested("groups") {
			resp["groups"] = groups
		}
		if requested("feeds") {
			resp["feeds"] = p.feverFeeds(ctx, cat)
		}
		resp["feeds_groups"] = feedsGroups
	}
	if requested("favicons") {
		resp["favicons"] = []any{}
	}
	if requested("links") {
		resp["links"] = []any{}
	}
	if requested("items") {
		items, total, err := p.feverItems(ctx, cat, values)
		if err != nil {
			return hostFailureResp(err), nil
		}
		resp["items"] = items
		resp["total_items"] = total
	}
	if requested("unread_item_ids") || writeKind == "unread" {
		ids, err := p.feverUnreadIDs(ctx)
		if err != nil {
			return hostFailureResp(err), nil
		}
		resp["unread_item_ids"] = strings.Join(ids, ",")
	}
	if requested("saved_item_ids") || writeKind == "saved" {
		ids, err := p.feverSavedIDs(ctx)
		if err != nil {
			return hostFailureResp(err), nil
		}
		resp["saved_item_ids"] = strings.Join(ids, ",")
	}
	return jsonResponse(200, resp), nil
}

func (p *Plugin) feverUnreadIDs(ctx context.Context) ([]string, error) {
	unread := true
	ids, err := p.host.HostEntryIDs(ctx, plugin.HostEntryIDsQuery{UnreadOnly: &unread})
	if err != nil {
		return nil, err
	}
	return p.feverCompactIDs(ctx, feverIDKindEntry, ids), nil
}

func (p *Plugin) feverSavedIDs(ctx context.Context) ([]string, error) {
	ids, err := p.host.HostEntryIDs(ctx, plugin.HostEntryIDsQuery{StarredOnly: true})
	if err != nil {
		return nil, err
	}
	return p.feverCompactIDs(ctx, feverIDKindEntry, ids), nil
}

func (p *Plugin) feverCompactIDs(ctx context.Context, kind string, hostIDs []string) []string {
	out := make([]string, 0, len(hostIDs))
	for _, raw := range hostIDs {
		id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil || id <= 0 {
			continue
		}
		out = append(out, strconv.FormatInt(p.feverIDA(ctx, kind, id), 10))
	}
	return out
}

func (p *Plugin) feverGroups(ctx context.Context, cat *catalog) ([]map[string]any, []map[string]any) {
	groups := make([]map[string]any, 0, len(cat.folders))
	feedsGroups := make([]map[string]any, 0)
	for _, folder := range cat.folders {
		groupHostID, err := strconv.ParseInt(strings.TrimSpace(folder.ID), 10, 64)
		if err != nil || groupHostID <= 0 {
			continue
		}
		title := cat.folderPath[folder.ID]
		if title == "" {
			title = folder.Name
		}
		groups = append(groups, map[string]any{
			"id":    p.feverIDA(ctx, feverIDKindFolder, groupHostID),
			"title": title,
		})
		var feedIDs []string
		for _, feed := range cat.feeds {
			if strings.TrimSpace(feed.FolderID) == folder.ID {
				if feedID, err := strconv.ParseInt(strings.TrimSpace(feed.ID), 10, 64); err == nil && feedID > 0 {
					feedIDs = append(feedIDs, strconv.FormatInt(p.feverIDA(ctx, feverIDKindFeed, feedID), 10))
				}
			}
		}
		feedsGroups = append(feedsGroups, map[string]any{
			"group_id": p.feverIDA(ctx, feverIDKindFolder, groupHostID),
			"feed_ids": strings.Join(feedIDs, ","),
		})
	}
	return groups, feedsGroups
}

func (p *Plugin) feverFeeds(ctx context.Context, cat *catalog) []map[string]any {
	type feedWithID struct {
		id   int64
		feed plugin.HostFeed
	}
	list := make([]feedWithID, 0, len(cat.feeds))
	for _, feed := range cat.feeds {
		id, err := strconv.ParseInt(strings.TrimSpace(feed.ID), 10, 64)
		if err != nil || id <= 0 {
			continue
		}
		list = append(list, feedWithID{id: id, feed: feed})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].id < list[j].id })
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		feed := item.feed
		lastUpdated := int64(0)
		if t := parseTimeField(feed.LastFetchedAt); !t.IsZero() {
			lastUpdated = t.Unix()
		}
		compact := p.feverIDA(ctx, feverIDKindFeed, item.id)
		out = append(out, map[string]any{
			"id":                   compact,
			"favicon_id":           compact,
			"title":                feed.Title,
			"url":                  feed.URL,
			"site_url":             feed.SiteURL,
			"is_spark":             0,
			"last_updated_on_time": lastUpdated,
		})
	}
	return out
}

// feverFeedFilter 解析 feed_ids / group_ids（Fever 侧压缩 ID）：返回过滤后的宿主 feed ID 列表与是否命中为空。
func (p *Plugin) feverFeedFilter(ctx context.Context, cat *catalog, values url.Values) (feedIDs []string, empty bool) {
	if raw := strings.TrimSpace(firstValue(values, "feed_ids")); raw != "" {
		ids := parseCommaInts(raw)
		if len(ids) == 0 {
			return nil, true
		}
		if hasAnyZeroOrAll(ids) {
			return nil, false
		}
		seen := map[string]bool{}
		for _, id := range ids {
			if id <= 0 {
				continue
			}
			hostID := p.feverHostID(ctx, feverIDKindFeed, id)
			key := strconv.FormatInt(hostID, 10)
			if _, ok := cat.feedByID[key]; ok && !seen[key] {
				seen[key] = true
				feedIDs = append(feedIDs, key)
			}
		}
		if len(feedIDs) == 0 {
			return nil, true
		}
		return feedIDs, false
	}
	if raw := strings.TrimSpace(firstValue(values, "group_ids")); raw != "" {
		ids := parseCommaInts(raw)
		if len(ids) == 0 {
			return nil, true
		}
		if hasAnyZeroOrAll(ids) {
			return nil, false
		}
		seen := map[string]bool{}
		for _, groupID := range ids {
			if groupID <= 0 {
				// -1 = sparks，忽略。
				continue
			}
			hostID := p.feverHostID(ctx, feverIDKindFolder, groupID)
			key := strconv.FormatInt(hostID, 10)
			folder, ok := cat.folderByID[key]
			if !ok {
				continue
			}
			for _, feedID := range cat.folderSubtreeFeedIDs(folder.ID) {
				if !seen[feedID] {
					seen[feedID] = true
					feedIDs = append(feedIDs, feedID)
				}
			}
		}
		if len(feedIDs) == 0 {
			return nil, true
		}
		return feedIDs, false
	}
	return nil, false
}

func (p *Plugin) feverItems(ctx context.Context, cat *catalog, values url.Values) ([]map[string]any, int, error) {
	// total_items 是全库条目数，不随过滤变化。
	totalRes, err := p.host.HostEntriesPage(ctx, plugin.HostEntriesQuery{All: true, Limit: 1})
	if err != nil {
		return nil, 0, err
	}
	total := totalRes.Total

	feedIDs, emptyFilter := p.feverFeedFilter(ctx, cat, values)
	if emptyFilter {
		return []map[string]any{}, total, nil
	}
	allowedFeed := map[string]bool{}
	if len(feedIDs) > 0 {
		for _, id := range feedIDs {
			allowedFeed[id] = true
		}
	}

	var entries []plugin.HostEntry
	if raw := strings.TrimSpace(firstValue(values, "with_ids")); raw != "" {
		ids := parseCommaInts(raw)
		if len(ids) > 50 {
			ids = ids[:50]
		}
		var wanted []string
		for _, id := range ids {
			if id > 0 {
				if hostID := p.feverHostID(ctx, feverIDKindEntry, id); hostID > 0 {
					wanted = append(wanted, strconv.FormatInt(hostID, 10))
				}
			}
		}
		entries, err = p.fetchEntriesByIDs(ctx, wanted)
		if err != nil {
			return nil, 0, err
		}
		if len(allowedFeed) > 0 {
			filtered := entries[:0]
			for _, entry := range entries {
				if allowedFeed[entry.FeedID] {
					filtered = append(filtered, entry)
				}
			}
			entries = filtered
		}
	} else {
		_, hasMaxID := values["max_id"]
		_, hasSinceID := values["since_id"]
		hq := plugin.HostEntriesQuery{
			FullContent: true,
			Limit:       50,
			Sort:        "id_desc",
		}
		if len(feedIDs) > 0 {
			hq.FeedIDs = feedIDs
		} else {
			hq.All = true
		}
		switch {
		case hasMaxID:
			if n, err := strconv.ParseInt(strings.TrimSpace(firstValue(values, "max_id")), 10, 64); err == nil && n > 0 && n < feverMaxSafeID {
				if hostID := p.feverHostID(ctx, feverIDKindEntry, n); hostID > 0 {
					hq.BeforeID = strconv.FormatInt(hostID, 10)
				}
			}
		case hasSinceID:
			hq.Sort = "id_asc"
			if n, err := strconv.ParseInt(strings.TrimSpace(firstValue(values, "since_id")), 10, 64); err == nil && n > 0 && n < feverMaxSafeID {
				if hostID := p.feverHostID(ctx, feverIDKindEntry, n); hostID > 0 {
					hq.AfterID = strconv.FormatInt(hostID, 10)
				}
			}
		}
		res, err := p.host.HostEntriesPage(ctx, hq)
		if err != nil {
			return nil, 0, err
		}
		entries = res.Entries
	}

	out := make([]map[string]any, 0, len(entries))
	for _, entry := range entries {
		htmlContent := entry.Content
		if strings.TrimSpace(htmlContent) == "" {
			htmlContent = htmlEscape(entry.Summary)
		}
		created := entryPublished(entry)
		if created.IsZero() {
			created = entryCreated(entry)
		}
		createdOnTime := int64(0)
		if !created.IsZero() {
			createdOnTime = created.Unix()
		}
		isSaved := 0
		if entry.Starred {
			isSaved = 1
		}
		isRead := 0
		if entry.Read {
			isRead = 1
		}
		entryHostID := entryIDInt(entry.ID)
		feedHostID := entryIDInt(entry.FeedID)
		out = append(out, map[string]any{
			"id":              p.feverIDA(ctx, feverIDKindEntry, entryHostID),
			"feed_id":         p.feverIDA(ctx, feverIDKindFeed, feedHostID),
			"title":           entry.Title,
			"author":          entry.Author,
			"html":            htmlContent,
			"url":             entry.URL,
			"is_saved":        isSaved,
			"is_read":         isRead,
			"created_on_time": createdOnTime,
		})
	}
	return out, total, nil
}

func htmlEscape(s string) string {
	replacer := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&#34;", "'", "&#39;")
	return replacer.Replace(s)
}

// processFeverMark 处理 Fever 写操作，返回需要回传的 id 集合类型（unread / saved / ""）。
func (p *Plugin) processFeverMark(ctx context.Context, values url.Values) (string, error) {
	mark := strings.ToLower(strings.TrimSpace(firstValue(values, "mark")))
	as := strings.ToLower(strings.TrimSpace(firstValue(values, "as")))
	if mark == "" || as == "" {
		return "", nil
	}
	switch mark {
	case "item":
		var ids []string
		addID := func(raw string) {
			n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
			if err != nil || n <= 0 {
				return
			}
			hostID := p.feverHostID(ctx, feverIDKindEntry, n)
			if hostID <= 0 {
				return
			}
			ids = append(ids, strconv.FormatInt(hostID, 10))
		}
		for _, part := range strings.Split(firstValue(values, "id"), ",") {
			addID(part)
		}
		for _, raw := range values["with_ids"] {
			for _, part := range strings.Split(raw, ",") {
				addID(part)
			}
		}
		ids = dedupStrings(ids)
		if len(ids) > 50 {
			ids = ids[:50]
		}
		if len(ids) == 0 {
			return "", nil
		}
		update := plugin.HostEntryStateUpdate{IDs: ids}
		switch as {
		case "read", "unread":
			v := as == "read"
			update.Read = &v
		case "saved", "unsaved":
			v := as == "saved"
			update.Starred = &v
		default:
			return "", nil
		}
		if _, err := p.host.UpdateEntriesState(ctx, update); err != nil {
			return "", err
		}
		if update.Read != nil {
			return "unread", nil
		}
		return "saved", nil
	case "feed":
		if as != "read" {
			return "", nil
		}
		feedID, err := strconv.ParseInt(strings.TrimSpace(firstValue(values, "id")), 10, 64)
		if err != nil || feedID <= 0 {
			return "", nil
		}
		hostFeedID := p.feverHostID(ctx, feverIDKindFeed, feedID)
		if hostFeedID <= 0 {
			return "", nil
		}
		req := plugin.HostMarkAllReadRequest{FeedID: strconv.FormatInt(hostFeedID, 10)}
		if raw := strings.TrimSpace(firstValue(values, "before")); raw != "" {
			if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
				req.Before = time.Unix(n, 0).UTC().Format(time.RFC3339)
			}
		}
		if err := p.host.MarkAllRead(ctx, req); err != nil {
			return "", err
		}
		return "unread", nil
	case "group":
		if as != "read" {
			return "", nil
		}
		groupID, err := strconv.ParseInt(strings.TrimSpace(firstValue(values, "id")), 10, 64)
		if err != nil {
			return "", nil
		}
		if groupID == -1 {
			return "", nil
		}
		req := plugin.HostMarkAllReadRequest{}
		if groupID > 0 {
			hostGroupID := p.feverHostID(ctx, feverIDKindFolder, groupID)
			if hostGroupID <= 0 {
				return "", nil
			}
			req.FolderID = strconv.FormatInt(hostGroupID, 10)
		}
		if raw := strings.TrimSpace(firstValue(values, "before")); raw != "" {
			if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
				req.Before = time.Unix(n, 0).UTC().Format(time.RFC3339)
			}
		}
		if err := p.host.MarkAllRead(ctx, req); err != nil {
			return "", err
		}
		return "unread", nil
	default:
		return "", nil
	}
}
