package readerapi

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kue02/krss/sdk/plugin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func feverRequest(p *Plugin, cfg Config, values url.Values) plugin.APIHTTPResponse {
	req := plugin.APIHTTPRequest{
		Prefix:  "/fever",
		Method:  "POST",
		Path:    "/fever/",
		BaseURL: testBaseURL,
		Headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
	}
	if values != nil {
		req.Body = []byte(values.Encode())
	}
	resp, err := p.ServeAPI(context.Background(), req)
	if err != nil {
		panic(err)
	}
	return resp
}

func feverKey(cfg Config) string {
	sum := md5.Sum([]byte(cfg.FeverUsername + ":" + cfg.FeverPassword))
	return hex.EncodeToString(sum[:])
}

func feverItemIDs(t *testing.T, body map[string]any) []string {
	t.Helper()
	var out []string
	for _, raw := range body["items"].([]any) {
		out = append(out, strconvItoa(int(raw.(map[string]any)["id"].(float64))))
	}
	return out
}

func TestFeverAuthDisabledAndRefresh(t *testing.T) {
	p, _, store, cfg := newTestFixture()

	// 缺失 / 错误 key -> HTTP 200 auth=0
	for _, values := range []url.Values{
		nil,
		{"api_key": {"wrong"}},
	} {
		resp := feverRequest(p, cfg, values)
		require.Equal(t, 200, resp.Status)
		body := decodeJSON(t, resp)
		assert.Equal(t, float64(4), body["api_version"])
		assert.Equal(t, float64(0), body["auth"])
		assert.NotContains(t, body, "last_refreshed_on_time")
	}

	// md5 大小写不敏感、直接密码均可
	for _, key := range []string{feverKey(cfg), strings.ToUpper(feverKey(cfg)), cfg.FeverPassword} {
		resp := feverRequest(p, cfg, url.Values{"api_key": {key}})
		require.Equal(t, 200, resp.Status)
		body := decodeJSON(t, resp)
		assert.Equal(t, float64(1), body["auth"])
		assert.Equal(t, float64(4), body["api_version"])
		expectedLast, _ := time.Parse(time.RFC3339, "2026-12-29T12:00:00Z")
		assert.Equal(t, float64(expectedLast.Unix()), body["last_refreshed_on_time"])
	}

	// refresh -> 501 纯文本
	resp := feverRequest(p, cfg, url.Values{"api_key": {feverKey(cfg)}, "refresh": {"1"}})
	require.Equal(t, 501, resp.Status)
	assert.Equal(t, "Not Implemented!", string(resp.Body))

	// 禁用 Fever -> 404 JSON 包装，即使 key 正确也 404
	disabled := cfg
	disabled.FeverEnabled = false
	store.setConfig(disabled)
	resp = feverRequest(p, disabled, url.Values{"api_key": {feverKey(cfg)}})
	require.Equal(t, 404, resp.Status)
	body := decodeJSON(t, resp)
	assert.Equal(t, float64(4), body["api_version"])
	assert.Equal(t, float64(0), body["auth"])
}

func TestFeverFlagsAndItems(t *testing.T) {
	p, host, _, cfg := newTestFixture()
	key := feverKey(cfg)

	// 多标志合并响应
	resp := feverRequest(p, cfg, url.Values{
		"api_key":         {key},
		"api":             {"1"},
		"groups":          {"1"},
		"feeds":           {"1"},
		"favicons":        {"1"},
		"links":           {"1"},
		"items":           {"1"},
		"unread_item_ids": {"1"},
		"saved_item_ids":  {"1"},
	})
	require.Equal(t, 200, resp.Status)
	body := decodeJSON(t, resp)
	assert.Equal(t, float64(1), body["auth"])
	assert.Equal(t, []any{}, body["favicons"])
	assert.Equal(t, []any{}, body["links"])

	groups := body["groups"].([]any)
	require.Len(t, groups, 3)
	assert.Equal(t, float64(11), groups[0].(map[string]any)["id"])
	assert.Equal(t, "Tech", groups[0].(map[string]any)["title"])
	assert.Equal(t, "Tech/AI", groups[1].(map[string]any)["title"])

	feeds := body["feeds"].([]any)
	require.Len(t, feeds, 3)
	f101 := feeds[0].(map[string]any)
	assert.Equal(t, float64(101), f101["id"])
	assert.Equal(t, float64(101), f101["favicon_id"])
	assert.Equal(t, "Tech Blog", f101["title"])
	assert.Equal(t, "https://tech.example/feed", f101["url"])
	assert.Equal(t, "https://tech.example", f101["site_url"])
	assert.Equal(t, float64(0), f101["is_spark"])
	lastFetched, _ := time.Parse(time.RFC3339, "2026-12-29T12:00:00Z")
	assert.Equal(t, float64(lastFetched.Unix()), f101["last_updated_on_time"])

	feedsGroups := body["feeds_groups"].([]any)
	require.Len(t, feedsGroups, 3)
	assert.Equal(t, "101", feedsGroups[0].(map[string]any)["feed_ids"])
	assert.Equal(t, "102", feedsGroups[1].(map[string]any)["feed_ids"])
	assert.Equal(t, "", feedsGroups[2].(map[string]any)["feed_ids"])

	assert.Equal(t, float64(7), body["total_items"])
	assert.Equal(t, []string{"207", "206", "205", "204", "203", "202", "201"}, feverItemIDs(t, body))
	items := body["items"].([]any)
	first := items[0].(map[string]any)
	assert.Equal(t, float64(103), first["feed_id"])
	assert.Equal(t, "Eta", first["title"])
	assert.Equal(t, "&lt;b&gt;&amp;&lt;/b&gt;", first["html"])
	assert.Equal(t, float64(0), first["is_saved"])
	assert.Equal(t, float64(0), first["is_read"])
	pub, _ := time.Parse(time.RFC3339, "2026-12-23T10:00:00Z")
	assert.Equal(t, float64(pub.Unix()), first["created_on_time"])
	last := items[6].(map[string]any)
	assert.Equal(t, float64(101), last["feed_id"])
	assert.Equal(t, "<p>Hi &amp; there</p>", last["html"])

	assert.Equal(t, "201,203,204,205,207", body["unread_item_ids"])
	assert.Equal(t, "202,203", body["saved_item_ids"])

	// with_ids 保持请求顺序并过滤缺失
	resp = feverRequest(p, cfg, url.Values{"api_key": {key}, "items": {"1"}, "with_ids": {"204,201,999"}})
	require.Equal(t, 200, resp.Status)
	body = decodeJSON(t, resp)
	assert.Equal(t, []string{"204", "201"}, feverItemIDs(t, body))
	assert.Equal(t, float64(7), body["total_items"])

	// with_ids + feed_ids 过滤
	resp = feverRequest(p, cfg, url.Values{"api_key": {key}, "items": {"1"}, "with_ids": {"204,201"}, "feed_ids": {"101"}})
	require.Equal(t, 200, resp.Status)
	body = decodeJSON(t, resp)
	assert.Equal(t, []string{"201"}, feverItemIDs(t, body))

	// max_id -> 小于该 ID，id 降序
	resp = feverRequest(p, cfg, url.Values{"api_key": {key}, "items": {"1"}, "max_id": {"203"}})
	require.Equal(t, 200, resp.Status)
	body = decodeJSON(t, resp)
	assert.Equal(t, []string{"202", "201"}, feverItemIDs(t, body))
	assert.Equal(t, float64(7), body["total_items"])

	// max_id=0 -> 最新 50（全部 7 条降序）
	resp = feverRequest(p, cfg, url.Values{"api_key": {key}, "items": {"1"}, "max_id": {"0"}})
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, []string{"207", "206", "205", "204", "203", "202", "201"}, feverItemIDs(t, decodeJSON(t, resp)))

	// since_id -> 大于该 ID，id 升序
	resp = feverRequest(p, cfg, url.Values{"api_key": {key}, "items": {"1"}, "since_id": {"203"}})
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, []string{"204", "205", "206", "207"}, feverItemIDs(t, decodeJSON(t, resp)))

	// feed_ids 过滤 + 0 表示全部
	resp = feverRequest(p, cfg, url.Values{"api_key": {key}, "items": {"1"}, "feed_ids": {"101"}})
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, []string{"203", "201"}, feverItemIDs(t, decodeJSON(t, resp)))
	resp = feverRequest(p, cfg, url.Values{"api_key": {key}, "items": {"1"}, "feed_ids": {"0"}})
	require.Equal(t, 200, resp.Status)
	assert.Len(t, feverItemIDs(t, decodeJSON(t, resp)), 7)
	resp = feverRequest(p, cfg, url.Values{"api_key": {key}, "items": {"1"}, "feed_ids": {"9999"}})
	require.Equal(t, 200, resp.Status)
	body = decodeJSON(t, resp)
	assert.Empty(t, feverItemIDs(t, body))
	assert.Equal(t, float64(7), body["total_items"])

	// group_ids 展开子孙文件夹：11 -> feed 101 + 102
	resp = feverRequest(p, cfg, url.Values{"api_key": {key}, "items": {"1"}, "group_ids": {"11"}})
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, []string{"205", "203", "202", "201"}, feverItemIDs(t, decodeJSON(t, resp)))
	// -1 sparks -> 空；0 -> 全部；不存在 -> 空
	resp = feverRequest(p, cfg, url.Values{"api_key": {key}, "items": {"1"}, "group_ids": {"-1"}})
	require.Equal(t, 200, resp.Status)
	assert.Empty(t, feverItemIDs(t, decodeJSON(t, resp)))
	resp = feverRequest(p, cfg, url.Values{"api_key": {key}, "items": {"1"}, "group_ids": {"0"}})
	require.Equal(t, 200, resp.Status)
	assert.Len(t, feverItemIDs(t, decodeJSON(t, resp)), 7)
	resp = feverRequest(p, cfg, url.Values{"api_key": {key}, "items": {"1"}, "group_ids": {"999"}})
	require.Equal(t, 200, resp.Status)
	assert.Empty(t, feverItemIDs(t, decodeJSON(t, resp)))

	// 未知参数仍返回成功包装
	resp = feverRequest(p, cfg, url.Values{"api_key": {key}, "whatever": {"1"}})
	require.Equal(t, 200, resp.Status)
	body = decodeJSON(t, resp)
	assert.Equal(t, float64(1), body["auth"])

	// 宿主错误 -> 502
	host.failErr = assert.AnError
	resp = feverRequest(p, cfg, url.Values{"api_key": {key}, "items": {"1"}})
	require.Equal(t, 502, resp.Status)
}

func TestFeverWrites(t *testing.T) {
	p, host, _, cfg := newTestFixture()
	key := feverKey(cfg)
	call := func(values url.Values) map[string]any {
		values.Set("api_key", key)
		resp := feverRequest(p, cfg, values)
		require.Equal(t, 200, resp.Status, "body: %s", string(resp.Body))
		return decodeJSON(t, resp)
	}

	// mark=item as=read
	body := call(url.Values{"mark": {"item"}, "as": {"read"}, "id": {"201"}})
	assert.Equal(t, "203,204,205,207", body["unread_item_ids"])
	require.NotEmpty(t, host.stateOps)
	last := host.stateOps[len(host.stateOps)-1]
	assert.Equal(t, []string{"201"}, last.IDs)
	require.NotNil(t, last.Read)
	assert.True(t, *last.Read)
	assert.Nil(t, last.Starred)
	assert.True(t, host.entries[0].Read)

	// mark=item as=unread + with_ids
	body = call(url.Values{"mark": {"item"}, "as": {"unread"}, "with_ids": {"202,203"}})
	assert.Contains(t, body["unread_item_ids"], "202")
	assert.Contains(t, body["unread_item_ids"], "203")
	last = host.stateOps[len(host.stateOps)-1]
	assert.ElementsMatch(t, []string{"202", "203"}, last.IDs)
	require.NotNil(t, last.Read)
	assert.False(t, *last.Read)

	// saved / unsaved
	body = call(url.Values{"mark": {"item"}, "as": {"saved"}, "id": {"204"}})
	assert.Equal(t, "202,203,204", body["saved_item_ids"])
	last = host.stateOps[len(host.stateOps)-1]
	require.NotNil(t, last.Starred)
	assert.True(t, *last.Starred)

	body = call(url.Values{"mark": {"item"}, "as": {"unsaved"}, "with_ids": {"202"}})
	assert.Equal(t, "203,204", body["saved_item_ids"])
	last = host.stateOps[len(host.stateOps)-1]
	require.NotNil(t, last.Starred)
	assert.False(t, *last.Starred)

	// mark=item 无效组合忽略
	beforeState := len(host.stateOps)
	body = call(url.Values{"mark": {"item"}, "as": {"bogus"}, "id": {"201"}})
	assert.Equal(t, float64(1), body["auth"])
	assert.Len(t, host.stateOps, beforeState)

	// 重置 101 未读状态，测试 mark=feed before=0
	for i := range host.entries {
		if host.entries[i].FeedID == "101" {
			host.entries[i].Read = false
		}
	}
	beforeMarks := len(host.markOps)
	body = call(url.Values{"mark": {"feed"}, "as": {"read"}, "id": {"101"}, "before": {"0"}})
	assert.Equal(t, "202,204,205,207", body["unread_item_ids"])
	require.Len(t, host.markOps, beforeMarks+1)
	assert.Equal(t, "101", host.markOps[len(host.markOps)-1].FeedID)
	assert.Empty(t, host.markOps[len(host.markOps)-1].Before)

	// mark=feed before=unix，只标更早的 feed 103 条目
	for i := range host.entries {
		if host.entries[i].FeedID == "103" {
			host.entries[i].Read = false
		}
	}
	beforeTime := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	body = call(url.Values{"mark": {"feed"}, "as": {"read"}, "id": {"103"}, "before": {strconvItoa(int(beforeTime.Unix()))}})
	assert.Contains(t, body["unread_item_ids"], "204")
	assert.NotContains(t, body["unread_item_ids"], "206")
	assert.Equal(t, beforeTime.Format(time.RFC3339), host.markOps[len(host.markOps)-1].Before)

	// mark=group id=11 -> FolderID=11
	beforeMarks = len(host.markOps)
	body = call(url.Values{"mark": {"group"}, "as": {"read"}, "id": {"11"}})
	assert.NotContains(t, body["unread_item_ids"], "201")
	require.Len(t, host.markOps, beforeMarks+1)
	assert.Equal(t, "11", host.markOps[len(host.markOps)-1].FolderID)

	// mark=group id=0 -> 全部（FeedID/FolderID 都空）
	beforeMarks = len(host.markOps)
	call(url.Values{"mark": {"group"}, "as": {"read"}, "id": {"0"}})
	require.Len(t, host.markOps, beforeMarks+1)
	assert.Empty(t, host.markOps[len(host.markOps)-1].FeedID)
	assert.Empty(t, host.markOps[len(host.markOps)-1].FolderID)

	// mark=group id=-1 -> no-op
	beforeMarks = len(host.markOps)
	body = call(url.Values{"mark": {"group"}, "as": {"read"}, "id": {"-1"}})
	assert.Equal(t, float64(1), body["auth"])
	assert.Len(t, host.markOps, beforeMarks)

	// mark=feed as=unread 忽略
	beforeMarks = len(host.markOps)
	call(url.Values{"mark": {"feed"}, "as": {"unread"}, "id": {"103"}})
	assert.Len(t, host.markOps, beforeMarks)

	// query 参数也可驱动写操作（无 body）
	req := plugin.APIHTTPRequest{
		Prefix:  "/api/fever.php",
		Method:  "POST",
		Path:    "/api/fever.php",
		BaseURL: testBaseURL,
		Query:   "api_key=" + key + "&mark=item&as=read&id=207",
	}
	resp, err := p.ServeAPI(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status)
	body = decodeJSON(t, resp)
	assert.NotContains(t, body["unread_item_ids"], "207")
}

func TestFeverSnowflakeIDMappingMatchesFluentProtocol(t *testing.T) {
	p, host, _, cfg := newTestFixture()
	key := feverKey(cfg)
	const node int64 = 37
	snow := func(ts, seq int64) int64 { return (ts << 22) | (node << 12) | seq }
	folderID := snow(1790000000000, 1)
	feedID := snow(1790000001000, 2)
	newerID := snow(1790000003000, 4)
	midID := snow(1790000002000, 3)
	olderID := snow(1790000001000, 1)
	host.folders = []plugin.HostFolder{{ID: strconv.FormatInt(folderID, 10), Name: "Mapped"}}
	host.feeds = []plugin.HostFeed{{ID: strconv.FormatInt(feedID, 10), Title: "Mapped Feed", URL: "https://mapped.example/rss", SiteURL: "https://mapped.example", FolderID: strconv.FormatInt(folderID, 10)}}
	host.entries = []plugin.HostEntry{
		{ID: strconv.FormatInt(olderID, 10), FeedID: strconv.FormatInt(feedID, 10), FeedTitle: "Mapped Feed", Title: "Older", URL: "https://mapped.example/1", PublishedAt: "2026-12-28T10:00:00Z"},
		{ID: strconv.FormatInt(midID, 10), FeedID: strconv.FormatInt(feedID, 10), FeedTitle: "Mapped Feed", Title: "Middle", URL: "https://mapped.example/2", PublishedAt: "2026-12-29T10:00:00Z"},
		{ID: strconv.FormatInt(newerID, 10), FeedID: strconv.FormatInt(feedID, 10), FeedTitle: "Mapped Feed", Title: "Newer", URL: "https://mapped.example/3", PublishedAt: "2026-12-30T10:00:00Z"},
	}

	// Fluent 首轮 max_id=Number.MAX_SAFE_INTEGER：必须能拉到条目，且所有 ID 都能被 JS 精确表示
	resp := feverRequest(p, cfg, url.Values{
		"api_key":         {key},
		"feeds":           {"1"},
		"groups":          {"1"},
		"items":           {"1"},
		"unread_item_ids": {"1"},
		"saved_item_ids":  {"1"},
		"max_id":          {strconv.FormatInt(feverMaxSafeID, 10)},
	})
	require.Equal(t, 200, resp.Status)
	body := decodeJSON(t, resp)
	assert.Equal(t, float64(1), body["auth"])
	items := body["items"].([]any)
	require.Len(t, items, 3)
	ids := feverItemIDs(t, body)
	assert.Equal(t, []string{
		strconv.FormatInt(compactFeverID(newerID), 10),
		strconv.FormatInt(compactFeverID(midID), 10),
		strconv.FormatInt(compactFeverID(olderID), 10),
	}, ids)
	for _, raw := range ids {
		id, err := strconv.ParseInt(raw, 10, 64)
		require.NoError(t, err)
		assert.LessOrEqual(t, id, feverMaxSafeID)
		assert.Equal(t, strconv.FormatInt(id, 10), raw)
	}
	first := items[0].(map[string]any)
	assert.Equal(t, float64(compactFeverID(feedID)), first["feed_id"])

	// 解包紧凑 ID 可还原原始宿主 Snowflake ID（node 被持久化记录）
	for _, hostID := range []int64{folderID, feedID, olderID, midID, newerID} {
		compact := compactFeverID(hostID)
		require.LessOrEqual(t, compact, feverMaxSafeID)
		var kind string
		switch hostID {
		case folderID:
			kind = feverIDKindFolder
		case feedID:
			kind = feverIDKindFeed
		default:
			kind = feverIDKindEntry
		}
		assert.Equal(t, hostID, p.feverHostID(context.Background(), kind, compact))
	}

	// groups / feeds / feeds_groups 都使用紧凑 ID
	groups := body["groups"].([]any)
	require.Len(t, groups, 1)
	assert.Equal(t, float64(compactFeverID(folderID)), groups[0].(map[string]any)["id"])
	feeds := body["feeds"].([]any)
	require.Len(t, feeds, 1)
	assert.Equal(t, float64(compactFeverID(feedID)), feeds[0].(map[string]any)["id"])
	feedsGroups := body["feeds_groups"].([]any)
	require.Len(t, feedsGroups, 1)
	assert.Equal(t, strconv.FormatInt(compactFeverID(feedID), 10), feedsGroups[0].(map[string]any)["feed_ids"])

	// 分页：Fluent 第二页 max_id=第一页最小 ID（中间条目），返回更旧的一条
	midCompact := strconv.FormatInt(compactFeverID(midID), 10)
	resp = feverRequest(p, cfg, url.Values{"api_key": {key}, "items": {"1"}, "max_id": {midCompact}})
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, []string{strconv.FormatInt(compactFeverID(olderID), 10)}, feverItemIDs(t, decodeJSON(t, resp)))

	// since_id
	resp = feverRequest(p, cfg, url.Values{"api_key": {key}, "items": {"1"}, "since_id": {midCompact}})
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, []string{strconv.FormatInt(compactFeverID(newerID), 10)}, feverItemIDs(t, decodeJSON(t, resp)))

	// with_ids 用紧凑 ID 精确取回
	resp = feverRequest(p, cfg, url.Values{"api_key": {key}, "items": {"1"}, "with_ids": {midCompact}})
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, []string{midCompact}, feverItemIDs(t, decodeJSON(t, resp)))

	// feed_ids / group_ids 用紧凑 ID 过滤
	feedCompact := strconv.FormatInt(compactFeverID(feedID), 10)
	resp = feverRequest(p, cfg, url.Values{"api_key": {key}, "items": {"1"}, "feed_ids": {feedCompact}})
	require.Equal(t, 200, resp.Status)
	assert.Len(t, feverItemIDs(t, decodeJSON(t, resp)), 3)
	resp = feverRequest(p, cfg, url.Values{"api_key": {key}, "items": {"1"}, "group_ids": {strconv.FormatInt(compactFeverID(folderID), 10)}})
	require.Equal(t, 200, resp.Status)
	assert.Len(t, feverItemIDs(t, decodeJSON(t, resp)), 3)

	// 标记：item / feed / group 的紧凑 ID 都还原为宿主 ID
	resp = feverRequest(p, cfg, url.Values{"api_key": {key}, "mark": {"item"}, "as": {"read"}, "id": {midCompact}})
	require.Equal(t, 200, resp.Status)
	require.NotEmpty(t, host.stateOps)
	assert.Equal(t, []string{strconv.FormatInt(midID, 10)}, host.stateOps[len(host.stateOps)-1].IDs)

	resp = feverRequest(p, cfg, url.Values{"api_key": {key}, "mark": {"feed"}, "as": {"read"}, "id": {feedCompact}, "before": {"1800000000"}})
	require.Equal(t, 200, resp.Status)
	require.NotEmpty(t, host.markOps)
	assert.Equal(t, strconv.FormatInt(feedID, 10), host.markOps[len(host.markOps)-1].FeedID)

	resp = feverRequest(p, cfg, url.Values{"api_key": {key}, "mark": {"group"}, "as": {"read"}, "id": {strconv.FormatInt(compactFeverID(folderID), 10)}, "before": {"1800000000"}})
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, strconv.FormatInt(folderID, 10), host.markOps[len(host.markOps)-1].FolderID)

	// 重启后（新 Plugin 实例、复用同一 store）仍能靠持久化 node 反解
	store := p.store
	restarted := New(host, store)
	resp = feverRequest(restarted, cfg, url.Values{"api_key": {key}, "items": {"1"}, "with_ids": {midCompact}})
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, []string{midCompact}, feverItemIDs(t, decodeJSON(t, resp)))
}

func TestFeverCompactIDNodeAssumption(t *testing.T) {
	// 文档化的单实例前提：node 不同、timestamp+seq 相同的两个宿主 ID 会映射到同一个 Fever ID，
	// 反解使用首个持久化 node。若未来支持多 node/节点号漂移，本用例会提醒同步修改映射方案。
	p, _, _, _ := newTestFixture()
	const ts, seq int64 = 1790000000000, 7
	nodeA := (ts << 22) | (1 << 12) | seq
	nodeB := (ts << 22) | (2 << 12) | seq
	compactA := p.feverIDA(context.Background(), feverIDKindFeed, nodeA)
	compactB := p.feverIDA(context.Background(), feverIDKindFeed, nodeB)
	assert.Equal(t, compactA, compactB)
	assert.Equal(t, nodeA, p.feverHostID(context.Background(), feverIDKindFeed, compactA))
}
