package miniflux_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func entriesResponse(list ...string) string {
	return `{"total":` + strconv.Itoa(len(list)) + `,"entries":[` + strings.Join(list, ",") + `]}`
}

func unreadEntry(id int64) string {
	return entryJSON(id, 1, "unread", "post "+itoa(id), "https://example.org/"+itoa(id),
		"Alice", "<p>body</p>", "2026-12-01T10:00:00Z", false, "[]")
}

// feedHandler 首轮假 Miniflux：分类 + 订阅 + 未读/星标分页。
// starred=true 时返回空（星标阶段收尾）；未读按 offset 分页，每页 200。
func feedHandler(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/v1/categories":
		w.Write([]byte(`[{"id":2,"title":"News"}]`))
	case "/v1/feeds":
		w.Write([]byte(`[{"id":1,"feed_url":"https://example.org/feed.xml","site_url":"https://example.org/","title":"Example","category":{"id":2,"title":"News"}}]`))
	case "/v1/entries":
		q := r.URL.Query()
		if q.Get("starred") == "true" {
			w.Write([]byte(entriesResponse()))
			return
		}
		offset, _ := strconv.Atoi(q.Get("offset"))
		if offset >= 200 {
			w.Write([]byte(entriesResponse()))
			return
		}
		list := make([]string, 200)
		for i := range list {
			list[i] = unreadEntry(int64(i + 1))
		}
		w.Write([]byte(entriesResponse(list...)))
	}
}

// TestPull_FirstRoundPagination 首轮：分类+订阅整刷（ReplaceFeeds）→ 未读分页 → 星标分页 → Done。
func TestPull_FirstRoundPagination(t *testing.T) {
	p, calls := newHarness(t, feedHandler)
	ctx := context.Background()

	// 第一页：ReplaceFeeds=true + 完整 Feeds + 未读第一页
	res, err := p.Pull(ctx, "")
	require.NoError(t, err)
	require.True(t, res.ReplaceFeeds, "首轮第一页必须携带完整 Feeds")
	require.Len(t, res.Feeds, 1)
	require.Equal(t, "1", res.Feeds[0].Key)
	require.Equal(t, "https://example.org/feed.xml", res.Feeds[0].URL)
	require.Equal(t, "News", res.Feeds[0].Folder)
	require.Len(t, res.Entries, 200)
	require.False(t, res.Done)
	require.NotEmpty(t, res.NextCursor)

	// 第二页：未读第二页为空 → 切到星标阶段（不再带 Feeds）
	res2, err := p.Pull(ctx, res.NextCursor)
	require.NoError(t, err)
	require.False(t, res2.ReplaceFeeds)
	require.False(t, res2.Done)
	require.NotEmpty(t, res2.NextCursor)

	// 第三页：星标为空 → Done=true，游标落盘
	res3, err := p.Pull(ctx, res2.NextCursor)
	require.NoError(t, err)
	require.True(t, res3.Done)
	require.NotEmpty(t, res3.NextCursor)

	require.Equal(t, "test-token-123", (*calls)[0].token)
	require.Equal(t, "application/json", (*calls)[0].accept)
}

// TestPull_FirstRoundFeedsFail 订阅拉取失败必须整轮报错，绝不返回空清单。
func TestPull_FirstRoundFeedsFail(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/feeds" {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error_message":"boom"}`))
			return
		}
		w.Write([]byte(`[]`))
	}
	p, _ := newHarness(t, handler)
	_, err := p.Pull(context.Background(), "")
	require.Error(t, err)
}

// TestPull_IncrementalChangedThenAfter 增量：第一页整刷订阅对账，changed_after 变更分页 → after 补齐新发布条目。
func TestPull_IncrementalChangedThenAfter(t *testing.T) {
	var changedCalls, afterCalls []fakeCall
	handler := func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/v1/categories":
			w.Write([]byte(`[{"id":2,"title":"News"}]`))
		case "/v1/feeds":
			w.Write([]byte(`[{"id":1,"feed_url":"https://example.org/feed.xml","site_url":"https://example.org/","title":"Example","category":{"id":2,"title":"News"}}]`))
		case "/v1/entries":
			if q.Get("changed_after") != "" {
				changedCalls = append(changedCalls, fakeCall{query: r.URL.RawQuery})
				offset, _ := strconv.Atoi(q.Get("offset"))
				if offset >= 200 {
					w.Write([]byte(entriesResponse()))
					return
				}
				list := make([]string, 200)
				for i := range list {
					list[i] = unreadEntry(int64(i + 1))
				}
				w.Write([]byte(entriesResponse(list...)))
			} else {
				afterCalls = append(afterCalls, fakeCall{query: r.URL.RawQuery})
				w.Write([]byte(entriesResponse(entryJSON(99, 1, "unread", "new", "https://example.org/99", "", "", "2026-12-03T10:00:00Z", false, "[]"))))
			}
		}
	}
	p, _ := newHarness(t, handler)
	ctx := context.Background()

	raw, _ := json.Marshal(map[string]any{"v": 1, "since": 1700000000, "stage": "changed", "offset": 0})
	cursor := base64.StdEncoding.EncodeToString(raw)

	// 增量第一页：整刷订阅 + 第一页变更条目
	res1, err := p.Pull(ctx, cursor)
	require.NoError(t, err)
	require.False(t, res1.Done)
	require.True(t, res1.ReplaceFeeds, "增量第一页必须整刷订阅对账")
	require.Len(t, res1.Feeds, 1)
	require.Equal(t, "1", res1.Feeds[0].Key)
	require.Len(t, res1.Entries, 200)
	require.Contains(t, changedCalls[0].query, "changed_after=1700000000")
	require.Contains(t, changedCalls[0].query, "order=changed_at")
	require.Contains(t, changedCalls[0].query, "direction=asc")

	// changed 第二页为空 → 切到 after 阶段；后续分页不再带清单
	res2, err := p.Pull(ctx, res1.NextCursor)
	require.NoError(t, err)
	require.False(t, res2.Done)
	require.False(t, res2.ReplaceFeeds, "后续分页不重复带订阅清单")
	require.Empty(t, res2.Feeds)
	require.Empty(t, afterCalls, "changed 未翻完前不走 after 补齐")

	res3, err := p.Pull(ctx, res2.NextCursor)
	require.NoError(t, err)
	require.True(t, res3.Done)
	require.False(t, res3.ReplaceFeeds)
	require.Len(t, afterCalls, 1, "changed 分页结束后才走 after 补齐")
	require.Contains(t, afterCalls[0].query, "after=1700000000")
}

// TestPull_IncrementalFeedsFail 增量第一页订阅拉取失败必须整轮报错，绝不返回空清单。
func TestPull_IncrementalFeedsFail(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/feeds" {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error_message":"boom"}`))
			return
		}
		w.Write([]byte(`[]`))
	}
	p, _ := newHarness(t, handler)
	raw, _ := json.Marshal(map[string]any{"v": 1, "since": 1700000000, "stage": "changed", "offset": 0})
	cursor := base64.StdEncoding.EncodeToString(raw)
	_, err := p.Pull(context.Background(), cursor)
	require.Error(t, err)
}

// TestPull_EntryMapping 条目字段映射：已读/星标/ enclosure；无 URL 跳过。
func TestPull_EntryMapping(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/categories", "/v1/feeds":
			w.Write([]byte(`[]`))
		default:
			w.Write([]byte(entriesResponse(
				entryJSON(10, 1, "read", "Read post", "https://example.org/10", "Bob", "<p>x</p>",
					"2026-12-01T10:00:00Z", true, `[{"url":"https://example.org/a.mp3","mime_type":"audio/mpeg"}]`),
				entryJSON(11, 1, "unread", "No URL", "", "Carol", "<p>y</p>", "2026-12-02T10:00:00Z", false, "[]"),
			)))
		}
	}
	p, _ := newHarness(t, handler)
	res, err := p.Pull(context.Background(), "")
	require.NoError(t, err)
	require.Len(t, res.Entries, 1, "无 url 的条目必须跳过")
	e := res.Entries[0]
	require.Equal(t, "10", e.Key)
	require.Equal(t, "1", e.FeedKey)
	require.True(t, e.Read)
	require.True(t, e.Starred)
	require.Equal(t, "https://example.org/a.mp3", e.EnclosureURL)
	require.Equal(t, "audio/mpeg", e.EnclosureType)
	require.Equal(t, "2026-12-01T10:00:00Z", e.PublishedAt)
}

// TestPull_InvalidCursor 损坏游标报错，宿主不推进、下轮重跑。
func TestPull_InvalidCursor(t *testing.T) {
	p, _ := newHarness(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`[]`)) })
	_, err := p.Pull(context.Background(), "!!!not-base64!!!")
	require.Error(t, err)
}

// TestPull_CursorSinceWindow 完成轮 NextCursor 的 since ≈ 当前时间 - 24h。
func TestPull_CursorSinceWindow(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/entries" {
			w.Write([]byte(entriesResponse()))
			return
		}
		w.Write([]byte(`[]`))
	}
	p, _ := newHarness(t, handler)
	ctx := context.Background()

	res, err := p.Pull(ctx, "")
	require.NoError(t, err)
	require.False(t, res.Done)
	res2, err := p.Pull(ctx, res.NextCursor)
	require.NoError(t, err)
	require.True(t, res2.Done)

	var cur struct {
		Since int64 `json:"since"`
	}
	raw, err := base64.StdEncoding.DecodeString(res2.NextCursor)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &cur))
	require.Greater(t, cur.Since, int64(0))
}

// TestPull_FirstRoundMultiPage 未读续翻多页后星标空收尾：游标逐页推进，末页 Done。
func TestPull_FirstRoundMultiPage(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/categories":
			w.Write([]byte(`[{"id":2,"title":"News"}]`))
		case "/v1/feeds":
			w.Write([]byte(`[{"id":1,"feed_url":"https://example.org/feed.xml","site_url":"https://example.org/","title":"Example","category":{"id":2,"title":"News"}}]`))
		case "/v1/entries":
			q := r.URL.Query()
			if q.Get("starred") == "true" {
				w.Write([]byte(entriesResponse()))
				return
			}
			offset, _ := strconv.Atoi(q.Get("offset"))
			if offset >= 600 {
				w.Write([]byte(entriesResponse()))
				return
			}
			list := make([]string, 200)
			for i := range list {
				list[i] = unreadEntry(int64(offset + i + 1))
			}
			w.Write([]byte(entriesResponse(list...)))
		}
	}
	p, _ := newHarness(t, handler)
	ctx := context.Background()

	cursor := ""
	nonEmpty := 0
	calls := 0
	for {
		res, err := p.Pull(ctx, cursor)
		require.NoError(t, err)
		calls++
		if len(res.Entries) > 0 {
			nonEmpty++
		}
		if res.Done {
			break
		}
		cursor = res.NextCursor
		require.Less(t, calls, 10, "游标不应无限推进")
	}
	require.GreaterOrEqual(t, nonEmpty, 3, "至少三页非空续翻")
}

// TestPull_DoneCursorEmptyStageReentersIncremental H1 回归：首轮 Done 后持久化的仅 since 游标
// （stage 为空、offset=0）再次进入时必须落到增量 changed 阶段，返回非 nil Pull 并在首页整刷清单。
func TestPull_DoneCursorEmptyStageReentersIncremental(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/categories":
			w.Write([]byte(`[{"id":2,"title":"News"}]`))
		case "/v1/feeds":
			w.Write([]byte(`[{"id":1,"feed_url":"https://example.org/feed.xml","site_url":"https://example.org/","title":"Example","category":{"id":2,"title":"News"}}]`))
		case "/v1/entries":
			w.Write([]byte(entriesResponse()))
		}
	}
	p, calls := newHarness(t, handler)
	ctx := context.Background()

	// 1. 完整首轮跑到 Done
	cursor := ""
	var doneCursor string
	for {
		res, err := p.Pull(ctx, cursor)
		require.NoError(t, err)
		if res.Done {
			doneCursor = res.NextCursor
			break
		}
		cursor = res.NextCursor
	}
	require.NotEmpty(t, doneCursor)

	// 2. 持久化游标解码：Stage 为空、仅带 since
	var cur struct {
		Since  int64  `json:"since"`
		Stage  string `json:"stage"`
		Offset int    `json:"offset"`
	}
	raw, err := base64.StdEncoding.DecodeString(doneCursor)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &cur))
	require.Greater(t, cur.Since, int64(0))
	require.Empty(t, cur.Stage)
	require.Zero(t, cur.Offset)

	// 3. 原样回传 Done 游标（stage 为空）：必须落到增量阶段，返回非 nil Pull 并整刷清单
	res, err := p.Pull(ctx, doneCursor)
	require.NoError(t, err)
	require.NotNil(t, res, "增量游标 stage 为空时 Pull 不能返回 nil")
	require.True(t, res.ReplaceFeeds, "增量首页必须整刷订阅清单")
	require.Len(t, res.Feeds, 1)
	require.False(t, res.Done)

	var changedHit bool
	for _, c := range *calls {
		if strings.Contains(c.query, "changed_after=") {
			changedHit = true
		}
	}
	require.True(t, changedHit, "应命中 changed_after 查询")
}

// TestPull_IncrementalCursorEmptyStageDirect 直接构造 {since, stage:"", offset:0} 游标，验证默认到 changed 阶段。
func TestPull_IncrementalCursorEmptyStageDirect(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/categories":
			w.Write([]byte(`[{"id":2,"title":"News"}]`))
		case "/v1/feeds":
			w.Write([]byte(`[{"id":1,"feed_url":"https://example.org/feed.xml","site_url":"https://example.org/","title":"Example","category":{"id":2,"title":"News"}}]`))
		case "/v1/entries":
			w.Write([]byte(entriesResponse()))
		}
	}
	p, _ := newHarness(t, handler)
	raw, err := json.Marshal(map[string]any{"v": 1, "since": 1700000000, "stage": "", "offset": 0})
	require.NoError(t, err)
	cursor := base64.StdEncoding.EncodeToString(raw)

	res, err := p.Pull(context.Background(), cursor)
	require.NoError(t, err)
	require.NotNil(t, res)
	require.True(t, res.ReplaceFeeds)
	require.Len(t, res.Feeds, 1)
	require.False(t, res.Done)
}
