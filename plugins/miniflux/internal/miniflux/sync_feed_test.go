package miniflux_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/kue02/krss-plugins/plugins/miniflux/internal/miniflux"
	"github.com/kue02/krss/sdk/plugin"

	"github.com/stretchr/testify/require"
)

// dispatchSync 经宿主能力派发通道发一条 SyncRequest，解码 SyncResponse。
func dispatchSync(t *testing.T, p *miniflux.Plugin, req plugin.SyncRequest) plugin.SyncResponse {
	t.Helper()
	ctx := context.Background()
	host, err := plugin.NewCapabilityHost(ctx, p, "miniflux")
	require.NoError(t, err)
	payload, err := json.Marshal(req)
	require.NoError(t, err)
	res, err := host.Dispatch(ctx, plugin.CapabilityRequest{
		Key:     plugin.CapabilityKeySyncSource,
		Payload: payload,
	})
	require.NoError(t, err)
	var out plugin.SyncResponse
	require.NoError(t, json.Unmarshal(res.Payload, &out))
	return out
}

type ruleValues struct {
	ScraperRules          string
	BlocklistRules        string
	KeeplistRules         string
	RewriteRules          string
	BlockFilterEntryRules string
	KeepFilterEntryRules  string
	URLRewriteRules       string
}

var ruleFieldIDs = []string{
	"scraper_rules", "blocklist_rules", "keeplist_rules", "rewrite_rules",
	"block_filter_entry_rules", "keep_filter_entry_rules", "urlrewrite_rules",
}

func (r ruleValues) fields() map[string]string {
	return map[string]string{
		"scraper_rules":            r.ScraperRules,
		"blocklist_rules":          r.BlocklistRules,
		"keeplist_rules":           r.KeeplistRules,
		"rewrite_rules":            r.RewriteRules,
		"block_filter_entry_rules": r.BlockFilterEntryRules,
		"keep_filter_entry_rules":  r.KeepFilterEntryRules,
		"urlrewrite_rules":         r.URLRewriteRules,
	}
}

// ruleFeedJSON 拼一条 Miniflux 订阅 JSON（含七项规则）。
func ruleFeedJSON(id int64, category string, r ruleValues) string {
	cat := "null"
	if category != "" {
		cat = `{"id":2,"title":` + jsonStr(category) + `}`
	}
	return `{"id":` + itoa(id) + `,"feed_url":"https://example.org/feed.xml","site_url":"https://example.org/","title":"Example","category":` + cat +
		`,"scraper_rules":` + jsonStr(r.ScraperRules) + `,"blocklist_rules":` + jsonStr(r.BlocklistRules) +
		`,"keeplist_rules":` + jsonStr(r.KeeplistRules) + `,"rewrite_rules":` + jsonStr(r.RewriteRules) +
		`,"block_filter_entry_rules":` + jsonStr(r.BlockFilterEntryRules) + `,"keep_filter_entry_rules":` + jsonStr(r.KeepFilterEntryRules) +
		`,"urlrewrite_rules":` + jsonStr(r.URLRewriteRules) + `}`
}

func expectRuleFields(t *testing.T, f plugin.SyncFeed) {
	t.Helper()
	require.Len(t, f.Fields, 7)
	for _, id := range ruleFieldIDs {
		_, ok := f.Fields[id]
		require.True(t, ok, "Fields 必须始终包含 %s", id)
	}
}

// ---- 创建 ----

// TestSyncFeed_CreateNoFolder 不选文件夹：不传 category_id，交给 Miniflux 默认分类。
func TestSyncFeed_CreateNoFolder(t *testing.T) {
	var postFeed map[string]any
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/categories":
			w.Write([]byte(`[]`))
		case "/v1/feeds":
			postFeed = decodeBody(t, readBody(r))
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"feed_id":11}`))
		case "/v1/feeds/11":
			w.Write([]byte(ruleFeedJSON(11, "", ruleValues{ScraperRules: "body"})))
		}
	}
	p, calls := newHarness(t, handler)
	resp := dispatchSync(t, p, plugin.SyncRequest{
		Op: plugin.SyncOpFeedCreate,
		FeedCreate: &plugin.SyncFeedCreateRequest{
			URL:   "https://example.org/feed.xml",
			Title: "Example",
		},
	})
	require.Nil(t, resp.Error)
	require.NotNil(t, resp.FeedCreate)
	require.NotNil(t, resp.FeedCreate.Feed)
	feed := resp.FeedCreate.Feed
	require.Equal(t, "11", feed.Key)
	require.Equal(t, "", feed.Folder)
	expectRuleFields(t, *feed)
	require.Equal(t, "body", feed.Fields["scraper_rules"])
	_, hasCat := postFeed["category_id"]
	require.False(t, hasCat, "未选文件夹时不得提交 category_id")
	require.Equal(t, "https://example.org/feed.xml", postFeed["feed_url"])

	var postCalls int
	for _, c := range *calls {
		if c.path == "/v1/feeds" && c.method == http.MethodPost {
			postCalls++
		}
	}
	require.Equal(t, 1, postCalls)
}

// TestSyncFeed_CreateExistingCategory 命中已有顶层分类：提交该分类 id。
func TestSyncFeed_CreateExistingCategory(t *testing.T) {
	var postFeed map[string]any
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/categories":
			w.Write([]byte(`[{"id":2,"title":"News"}]`))
		case "/v1/feeds":
			postFeed = decodeBody(t, readBody(r))
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"feed_id":12}`))
		case "/v1/feeds/12":
			w.Write([]byte(ruleFeedJSON(12, "News", ruleValues{})))
		}
	}
	p, _ := newHarness(t, handler)
	folder := "News"
	resp := dispatchSync(t, p, plugin.SyncRequest{
		Op: plugin.SyncOpFeedCreate,
		FeedCreate: &plugin.SyncFeedCreateRequest{
			URL:    "https://example.org/feed.xml",
			Folder: &folder,
		},
	})
	require.Nil(t, resp.Error)
	require.NotNil(t, resp.FeedCreate.Feed)
	require.Equal(t, "News", resp.FeedCreate.Feed.Folder)
	require.EqualValues(t, 2, postFeed["category_id"])
}

// TestSyncFeed_CreateNewCategory 分类不存在：POST 创建后再建订阅。
func TestSyncFeed_CreateNewCategory(t *testing.T) {
	var postCat, postFeed map[string]any
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/categories":
			if r.Method == http.MethodPost {
				postCat = decodeBody(t, readBody(r))
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"id":5,"title":"Tech"}`))
				return
			}
			w.Write([]byte(`[]`))
		case "/v1/feeds":
			postFeed = decodeBody(t, readBody(r))
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"feed_id":13}`))
		case "/v1/feeds/13":
			w.Write([]byte(ruleFeedJSON(13, "Tech", ruleValues{})))
		}
	}
	p, _ := newHarness(t, handler)
	folder := "Tech"
	resp := dispatchSync(t, p, plugin.SyncRequest{
		Op: plugin.SyncOpFeedCreate,
		FeedCreate: &plugin.SyncFeedCreateRequest{
			URL:    "https://example.org/feed.xml",
			Folder: &folder,
		},
	})
	require.Nil(t, resp.Error)
	require.Equal(t, "Tech", postCat["title"])
	require.EqualValues(t, 5, postFeed["category_id"])
}

// TestSyncFeed_CreateCategoryConflictRefetch 分类创建撞 409：再取一次匹配已有分类。
func TestSyncFeed_CreateCategoryConflictRefetch(t *testing.T) {
	createCalled := false
	var postFeed map[string]any
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/categories":
			if r.Method == http.MethodPost {
				createCalled = true
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error_message":"category already exists"}`))
				return
			}
			if createCalled {
				w.Write([]byte(`[{"id":7,"title":"Tech"}]`))
			} else {
				w.Write([]byte(`[]`))
			}
		case "/v1/feeds":
			postFeed = decodeBody(t, readBody(r))
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"feed_id":14}`))
		case "/v1/feeds/14":
			w.Write([]byte(ruleFeedJSON(14, "Tech", ruleValues{})))
		}
	}
	p, _ := newHarness(t, handler)
	folder := "Tech"
	resp := dispatchSync(t, p, plugin.SyncRequest{
		Op: plugin.SyncOpFeedCreate,
		FeedCreate: &plugin.SyncFeedCreateRequest{
			URL:    "https://example.org/feed.xml",
			Folder: &folder,
		},
	})
	require.Nil(t, resp.Error)
	require.True(t, createCalled, "应先尝试创建分类")
	require.EqualValues(t, 7, postFeed["category_id"])
}

// TestSyncFeed_CreateRulesPassThrough 七项规则原样提交，空串也发送。
func TestSyncFeed_CreateRulesPassThrough(t *testing.T) {
	rules := ruleValues{
		ScraperRules:          "body",
		BlocklistRules:        "block",
		KeeplistRules:         "keep",
		RewriteRules:          "rewrite",
		BlockFilterEntryRules: "EntryTitle='123'",
		KeepFilterEntryRules:  "EntryTitle!='skip'",
		URLRewriteRules:       "add_image_title",
	}
	var postFeed map[string]any
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/categories":
			w.Write([]byte(`[]`))
		case "/v1/feeds":
			postFeed = decodeBody(t, readBody(r))
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"feed_id":15}`))
		case "/v1/feeds/15":
			w.Write([]byte(ruleFeedJSON(15, "", rules)))
		}
	}
	p, _ := newHarness(t, handler)
	resp := dispatchSync(t, p, plugin.SyncRequest{
		Op: plugin.SyncOpFeedCreate,
		FeedCreate: &plugin.SyncFeedCreateRequest{
			URL:    "https://example.org/feed.xml",
			Fields: rules.fields(),
		},
	})
	require.Nil(t, resp.Error)
	for id, want := range rules.fields() {
		require.Equal(t, want, postFeed[id], "新建请求字段 %s 不匹配", id)
	}

	// 空串同样透传（清空远端规则），七个字段一个都不能少。
	handler2 := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/categories":
			w.Write([]byte(`[]`))
		case "/v1/feeds":
			postFeed = decodeBody(t, readBody(r))
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"feed_id":16}`))
		case "/v1/feeds/16":
			w.Write([]byte(ruleFeedJSON(16, "", ruleValues{})))
		}
	}
	p2, _ := newHarness(t, handler2)
	resp2 := dispatchSync(t, p2, plugin.SyncRequest{
		Op: plugin.SyncOpFeedCreate,
		FeedCreate: &plugin.SyncFeedCreateRequest{
			URL:    "https://example.org/feed.xml",
			Fields: ruleValues{}.fields(),
		},
	})
	require.Nil(t, resp2.Error)
	for _, id := range ruleFieldIDs {
		v, ok := postFeed[id]
		require.True(t, ok, "新建空规则也必须提交字段 %s", id)
		require.Equal(t, "", v, id)
	}
}

// ---- 更新 ----

// TestSyncFeed_UpdateTitleURL 局部更新标题与地址；未提分类则不提交 category_id。
func TestSyncFeed_UpdateTitleURL(t *testing.T) {
	var putBody map[string]any
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/feeds/1":
			putBody = decodeBody(t, readBody(r))
			w.Write([]byte(ruleFeedJSON(1, "News", ruleValues{})))
		}
	}
	p, _ := newHarness(t, handler)
	title := "New Title"
	url := "https://example.org/new.xml"
	resp := dispatchSync(t, p, plugin.SyncRequest{
		Op: plugin.SyncOpFeedUpdate,
		FeedUpdate: &plugin.SyncFeedUpdateRequest{
			FeedKey: "1",
			Title:   &title,
			URL:     &url,
		},
	})
	require.Nil(t, resp.Error)
	require.NotNil(t, resp.FeedUpdate)
	require.Equal(t, "New Title", putBody["title"])
	require.Equal(t, "https://example.org/new.xml", putBody["feed_url"])
	_, hasCat := putBody["category_id"]
	require.False(t, hasCat, "未提文件夹时不得提交 category_id")
}

// TestSyncFeed_UpdateFolder 移动到已有顶层分类：提交 category_id。
func TestSyncFeed_UpdateFolder(t *testing.T) {
	var putBody map[string]any
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/categories":
			w.Write([]byte(`[{"id":2,"title":"News"}]`))
		case "/v1/feeds/1":
			putBody = decodeBody(t, readBody(r))
			w.Write([]byte(ruleFeedJSON(1, "News", ruleValues{})))
		}
	}
	p, _ := newHarness(t, handler)
	folder := "News"
	resp := dispatchSync(t, p, plugin.SyncRequest{
		Op: plugin.SyncOpFeedUpdate,
		FeedUpdate: &plugin.SyncFeedUpdateRequest{
			FeedKey: "1",
			Folder:  &folder,
		},
	})
	require.Nil(t, resp.Error)
	require.EqualValues(t, 2, putBody["category_id"])
}

// TestSyncFeed_UpdateRulesClear 七项规则传空串即清空远端规则。
func TestSyncFeed_UpdateRulesClear(t *testing.T) {
	var putBody map[string]any
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/feeds/1":
			putBody = decodeBody(t, readBody(r))
			w.Write([]byte(ruleFeedJSON(1, "", ruleValues{})))
		}
	}
	p, _ := newHarness(t, handler)
	resp := dispatchSync(t, p, plugin.SyncRequest{
		Op: plugin.SyncOpFeedUpdate,
		FeedUpdate: &plugin.SyncFeedUpdateRequest{
			FeedKey: "1",
			Fields:  ruleValues{}.fields(),
		},
	})
	require.Nil(t, resp.Error)
	for _, id := range ruleFieldIDs {
		v, ok := putBody[id]
		require.True(t, ok, "更新必须提交字段 %s", id)
		require.Equal(t, "", v, id)
	}
}

// TestSyncFeed_UpdateRulesPassThrough 七项规则逐字回写且互不串字段。
func TestSyncFeed_UpdateRulesPassThrough(t *testing.T) {
	rules := ruleValues{
		ScraperRules:          "article",
		BlocklistRules:        "title=~\"BLOCK\"",
		KeeplistRules:         "title=~\"KEEP\"",
		RewriteRules:          "111",
		BlockFilterEntryRules: "EntryTitle='123'",
		KeepFilterEntryRules:  "EntryTitle='keep'",
		URLRewriteRules:       "add_image_title",
	}
	var putBody map[string]any
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/feeds/1":
			putBody = decodeBody(t, readBody(r))
			w.Write([]byte(ruleFeedJSON(1, "", rules)))
		}
	}
	p, _ := newHarness(t, handler)
	resp := dispatchSync(t, p, plugin.SyncRequest{
		Op: plugin.SyncOpFeedUpdate,
		FeedUpdate: &plugin.SyncFeedUpdateRequest{
			FeedKey: "1",
			Fields:  rules.fields(),
		},
	})
	require.Nil(t, resp.Error)
	require.NotNil(t, resp.FeedUpdate)
	for id, want := range rules.fields() {
		require.Equal(t, want, putBody[id], "更新请求字段 %s 不匹配", id)
	}
	// 回写后的 FeedUpdate.Fields 同样带齐七项，且值来自远端返回。
	require.Len(t, resp.FeedUpdate.Feed.Fields, 7)
	for id, want := range rules.fields() {
		require.Equal(t, want, resp.FeedUpdate.Feed.Fields[id], "返回字段 %s 不匹配", id)
	}
}

// TestSyncFeed_UpdateValidationErrors 参数校验全部转 invalid，不发上游请求。
func TestSyncFeed_UpdateValidationErrors(t *testing.T) {
	handler := func(w http.ResponseWriter, _ *http.Request) {
		t.Error("参数校验失败时不应发上游请求")
	}
	p, _ := newHarness(t, handler)

	blank := "   "
	cases := []struct {
		name string
		req  plugin.SyncFeedUpdateRequest
		want string
	}{
		{name: "空标题", req: plugin.SyncFeedUpdateRequest{FeedKey: "1", Title: &blank}, want: "标题不能为空"},
		{name: "非法地址", req: plugin.SyncFeedUpdateRequest{FeedKey: "1", URL: ptr("ftp://x")}, want: "http/https"},
		{name: "根目录拒绝", req: plugin.SyncFeedUpdateRequest{FeedKey: "1", Folder: ptr("")}, want: "无分类订阅"},
		{name: "非法 feedKey", req: plugin.SyncFeedUpdateRequest{FeedKey: "abc"}, want: "订阅 ID 非法"},
		{name: "未知字段", req: plugin.SyncFeedUpdateRequest{FeedKey: "1", Fields: map[string]string{"bogus": "x"}}, want: "未知订阅字段：bogus"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := dispatchSync(t, p, plugin.SyncRequest{Op: plugin.SyncOpFeedUpdate, FeedUpdate: &tc.req})
			require.NotNil(t, resp.Error)
			require.Equal(t, plugin.SyncErrorCodeInvalid, resp.Error.Code)
			require.Contains(t, resp.Error.Message, tc.want)
			require.False(t, resp.Error.Retryable)
		})
	}
}

// TestSyncFeed_CreateValidationErrors 新建参数校验：非法地址 / 未知字段。
func TestSyncFeed_CreateValidationErrors(t *testing.T) {
	handler := func(w http.ResponseWriter, _ *http.Request) {
		t.Error("参数校验失败时不应发上游请求")
	}
	p, _ := newHarness(t, handler)

	resp := dispatchSync(t, p, plugin.SyncRequest{
		Op:         plugin.SyncOpFeedCreate,
		FeedCreate: &plugin.SyncFeedCreateRequest{URL: "not-a-url"},
	})
	require.NotNil(t, resp.Error)
	require.Equal(t, plugin.SyncErrorCodeInvalid, resp.Error.Code)
	require.Contains(t, resp.Error.Message, "http/https")

	resp2 := dispatchSync(t, p, plugin.SyncRequest{
		Op:         plugin.SyncOpFeedCreate,
		FeedCreate: &plugin.SyncFeedCreateRequest{URL: "https://example.org/x", Fields: map[string]string{"bogus": "y"}},
	})
	require.NotNil(t, resp2.Error)
	require.Equal(t, plugin.SyncErrorCodeInvalid, resp2.Error.Code)
	require.Contains(t, resp2.Error.Message, "未知订阅字段：bogus")
}

// ---- 删除 ----

// TestSyncFeed_DeleteOK 204 → Deleted。
func TestSyncFeed_DeleteOK(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/feeds/1", r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	}
	p, _ := newHarness(t, handler)
	resp := dispatchSync(t, p, plugin.SyncRequest{
		Op:         plugin.SyncOpFeedDelete,
		FeedDelete: &plugin.SyncFeedDeleteRequest{FeedKey: "1"},
	})
	require.Nil(t, resp.Error)
	require.NotNil(t, resp.FeedDelete)
	require.True(t, resp.FeedDelete.Deleted)
	require.False(t, resp.FeedDelete.AlreadyGone)
}

// TestSyncFeed_DeleteAlreadyGone 404 → AlreadyGone，无 error。
func TestSyncFeed_DeleteAlreadyGone(t *testing.T) {
	handler := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error_message":"not found"}`))
	}
	p, _ := newHarness(t, handler)
	resp := dispatchSync(t, p, plugin.SyncRequest{
		Op:         plugin.SyncOpFeedDelete,
		FeedDelete: &plugin.SyncFeedDeleteRequest{FeedKey: "1"},
	})
	require.Nil(t, resp.Error)
	require.NotNil(t, resp.FeedDelete)
	require.True(t, resp.FeedDelete.AlreadyGone)
	require.False(t, resp.FeedDelete.Deleted)
}

// TestSyncFeed_DeleteUpstreamError 500 可重试；401 不可重试。
func TestSyncFeed_DeleteUpstreamError(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/feeds/1" {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error_message":"boom"}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error_message":"access denied"}`))
	}
	p, _ := newHarness(t, handler)

	resp := dispatchSync(t, p, plugin.SyncRequest{
		Op:         plugin.SyncOpFeedDelete,
		FeedDelete: &plugin.SyncFeedDeleteRequest{FeedKey: "1"},
	})
	require.NotNil(t, resp.Error)
	require.Equal(t, plugin.SyncErrorCodeUpstream, resp.Error.Code)
	require.True(t, resp.Error.Retryable)
	require.Equal(t, 500, resp.Error.UpstreamStatus)

	resp2 := dispatchSync(t, p, plugin.SyncRequest{
		Op:         plugin.SyncOpFeedDelete,
		FeedDelete: &plugin.SyncFeedDeleteRequest{FeedKey: "2"},
	})
	require.NotNil(t, resp2.Error)
	require.Equal(t, plugin.SyncErrorCodeUnauthorized, resp2.Error.Code)
	require.False(t, resp2.Error.Retryable)
}

// ---- 上游错误映射 ----

// TestSyncFeed_ErrorMapping 400 保留 Miniflux 原文；500 可重试；401 未授权；更新 404 未找到（delete 的 404 归 AlreadyGone）。
func TestSyncFeed_ErrorMapping(t *testing.T) {
	cases := []struct {
		name      string
		op        string
		status    int
		body      string
		wantCode  string
		wantRetry bool
		wantMsg   string
	}{
		{name: "非法正则 400", op: plugin.SyncOpFeedDelete, status: 400, body: `{"error_message":"regex: invalid pattern"}`, wantCode: plugin.SyncErrorCodeInvalid, wantMsg: "regex: invalid pattern"},
		{name: "重复 URL 400", op: plugin.SyncOpFeedDelete, status: 400, body: `{"error_message":"This feed already exists."}`, wantCode: plugin.SyncErrorCodeInvalid, wantMsg: "This feed already exists."},
		{name: "500 可重试", op: plugin.SyncOpFeedDelete, status: 500, body: `{"error_message":"internal"}`, wantCode: plugin.SyncErrorCodeUpstream, wantRetry: true, wantMsg: "internal"},
		{name: "401 未授权", op: plugin.SyncOpFeedDelete, status: 401, body: `{"error_message":"access unauthorized"}`, wantCode: plugin.SyncErrorCodeUnauthorized, wantMsg: "access unauthorized"},
		{name: "更新 404 未找到", op: plugin.SyncOpFeedUpdate, status: 404, body: `{"error_message":"feed not found"}`, wantCode: plugin.SyncErrorCodeNotFound, wantMsg: "feed not found"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}
			p, _ := newHarness(t, handler)
			req := plugin.SyncRequest{Op: tc.op}
			switch tc.op {
			case plugin.SyncOpFeedDelete:
				req.FeedDelete = &plugin.SyncFeedDeleteRequest{FeedKey: "1"}
			case plugin.SyncOpFeedUpdate:
				req.FeedUpdate = &plugin.SyncFeedUpdateRequest{FeedKey: "1"}
			}
			resp := dispatchSync(t, p, req)
			require.NotNil(t, resp.Error)
			require.Equal(t, tc.wantCode, resp.Error.Code)
			require.Equal(t, tc.wantRetry, resp.Error.Retryable)
			require.Contains(t, resp.Error.Message, tc.wantMsg)
			require.Equal(t, tc.status, resp.Error.UpstreamStatus)
		})
	}
}

// TestSyncFeed_MissingConfig 缺配置 → not_configured，不发请求。
func TestSyncFeed_MissingConfig(t *testing.T) {
	p := miniflux.New(nil, &fakeStore{})
	resp := dispatchSync(t, p, plugin.SyncRequest{
		Op:         plugin.SyncOpFeedDelete,
		FeedDelete: &plugin.SyncFeedDeleteRequest{FeedKey: "1"},
	})
	require.NotNil(t, resp.Error)
	require.Equal(t, plugin.SyncErrorCodeNotConfigured, resp.Error.Code)
	require.Contains(t, resp.Error.Message, "服务器地址")
}

// TestSyncFeed_ResponseShape 响应形状：Op 回显，Error 带 Code/Message/UpstreamStatus/Retryable。
func TestSyncFeed_ResponseShape(t *testing.T) {
	handler := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error_message":"denied"}`))
	}
	p, _ := newHarness(t, handler)
	resp := dispatchSync(t, p, plugin.SyncRequest{
		Op:         plugin.SyncOpFeedDelete,
		FeedDelete: &plugin.SyncFeedDeleteRequest{FeedKey: "1"},
	})
	require.Equal(t, plugin.SyncOpFeedDelete, resp.Op)
	require.NotNil(t, resp.Error)
	require.NotEmpty(t, resp.Error.Code)
	require.NotEmpty(t, resp.Error.Message)
	require.Equal(t, 401, resp.Error.UpstreamStatus)
	require.False(t, resp.Error.Retryable)
}

// ---- pull 规则字段回填 ----

// TestPull_FeedRuleFields mapFeeds 七项规则始终带空串并逐字回填远端值。
func TestPull_FeedRuleFields(t *testing.T) {
	rules := ruleValues{
		ScraperRules:          "body",
		BlocklistRules:        "block",
		KeeplistRules:         "keep",
		RewriteRules:          "111",
		BlockFilterEntryRules: "EntryTitle='123'",
		KeepFilterEntryRules:  "EntryTitle='keep'",
		URLRewriteRules:       "add_image_title",
	}
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/categories":
			w.Write([]byte(`[{"id":2,"title":"News"}]`))
		case "/v1/feeds":
			w.Write([]byte(`[` + ruleFeedJSON(1, "News", rules) + `]`))
		case "/v1/entries":
			w.Write([]byte(entriesResponse()))
		}
	}
	p, _ := newHarness(t, handler)
	res, err := p.Pull(context.Background(), "")
	require.NoError(t, err)
	require.Len(t, res.Feeds, 1)
	feed := res.Feeds[0]
	expectRuleFields(t, feed)
	for id, want := range rules.fields() {
		require.Equal(t, want, feed.Fields[id], "拉取字段 %s 不匹配", id)
	}
}

// TestPull_FeedRuleFieldsEmpty 远端规则为空时 Fields 七个 key 仍在、值为空串。
func TestPull_FeedRuleFieldsEmpty(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/categories":
			w.Write([]byte(`[]`))
		case "/v1/feeds":
			w.Write([]byte(`[` + ruleFeedJSON(1, "", ruleValues{}) + `]`))
		case "/v1/entries":
			w.Write([]byte(entriesResponse()))
		}
	}
	p, _ := newHarness(t, handler)
	res, err := p.Pull(context.Background(), "")
	require.NoError(t, err)
	require.Len(t, res.Feeds, 1)
	expectRuleFields(t, res.Feeds[0])
	for id, v := range res.Feeds[0].Fields {
		require.Equal(t, "", v, id)
	}
}

// TestPull_FeedRuleFieldsClearAndRefill 连续同步：远端填值→清空→再填值，七项 Fields 完整跟随，空值不会漏 key。
func TestPull_FeedRuleFieldsClearAndRefill(t *testing.T) {
	initial := ruleValues{
		ScraperRules:          "body",
		BlocklistRules:        "block",
		KeeplistRules:         "keep",
		RewriteRules:          "111",
		BlockFilterEntryRules: "EntryTitle='123'",
		KeepFilterEntryRules:  "EntryTitle='keep'",
		URLRewriteRules:       "add_image_title",
	}
	refilled := ruleValues{
		ScraperRules:          "new-body",
		BlocklistRules:        "new-block",
		KeeplistRules:         "new-keep",
		RewriteRules:          "new-rewrite",
		BlockFilterEntryRules: "EntryTitle='456'",
		KeepFilterEntryRules:  "EntryTitle='new-keep'",
		URLRewriteRules:       "new-urlrewrite",
	}
	current := initial
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/categories":
			w.Write([]byte(`[{"id":2,"title":"News"}]`))
		case "/v1/feeds":
			w.Write([]byte(`[` + ruleFeedJSON(1, "News", current) + `]`))
		case "/v1/entries":
			w.Write([]byte(entriesResponse()))
		}
	}
	p, _ := newHarness(t, handler)
	pull := func() plugin.SyncFeed {
		t.Helper()
		res, err := p.Pull(context.Background(), "")
		require.NoError(t, err)
		require.Len(t, res.Feeds, 1)
		return res.Feeds[0]
	}
	check := func(feed plugin.SyncFeed, want ruleValues) {
		t.Helper()
		expectRuleFields(t, feed)
		for id, value := range want.fields() {
			require.Equal(t, value, feed.Fields[id], "字段 %s 应被本次同步结果覆盖", id)
		}
	}
	check(pull(), initial)
	current = ruleValues{}
	check(pull(), ruleValues{})
	current = refilled
	check(pull(), refilled)
}

func ptr[T any](v T) *T { return &v }
