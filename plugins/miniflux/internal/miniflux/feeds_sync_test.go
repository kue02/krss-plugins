package miniflux_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/kue02/krss-plugins/plugins/miniflux/internal/miniflux"
	"github.com/kue02/krss/sdk/plugin"

	"github.com/stretchr/testify/require"
)

// dispatchFeeds 经宿主能力派发通道发 op=feeds 请求，解码 SyncResponse；返回 Dispatch 错误。
func dispatchFeeds(t *testing.T, p *miniflux.Plugin, iconHashes map[string]string) (plugin.SyncResponse, error) {
	t.Helper()
	ctx := context.Background()
	host, err := plugin.NewCapabilityHost(ctx, p, "miniflux")
	require.NoError(t, err)
	payload, _ := json.Marshal(plugin.SyncRequest{Op: plugin.SyncOpFeeds, IconHashes: iconHashes})
	res, err := host.Dispatch(ctx, plugin.CapabilityRequest{
		Key:     plugin.CapabilityKeySyncSource,
		Payload: payload,
	})
	var out plugin.SyncResponse
	if len(res.Payload) > 0 {
		_ = json.Unmarshal(res.Payload, &out)
	}
	return out, err
}

// hasPath 在已记录的上游调用里查找指定路径。
func hasPath(calls *[]fakeCall, path string) bool {
	for _, c := range *calls {
		if c.path == path {
			return true
		}
	}
	return false
}

// TestFeedsOp_ReturnsFullFeedList 完整订阅清单：两条订阅的 key/url/标题/文件夹与七项规则字段正确；
// 只命中 categories 与 feeds 端点，不调用 entries、不请求图标。
func TestFeedsOp_ReturnsFullFeedList(t *testing.T) {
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
			w.Write([]byte(`[` + ruleFeedJSON(1, "News", rules) + `,` + ruleFeedJSON(2, "", ruleValues{}) + `]`))
		default:
			t.Errorf("op=feeds 不应命中上游端点 %s", r.URL.Path)
		}
	}
	p, calls := newHarness(t, handler)

	out, err := dispatchFeeds(t, p, nil)
	require.NoError(t, err)
	require.Equal(t, plugin.SyncOpFeeds, out.Op)
	require.NotNil(t, out.Feeds)
	require.Len(t, out.Feeds.Feeds, 2)

	first := out.Feeds.Feeds[0]
	require.Equal(t, "1", first.Key)
	require.Equal(t, "https://example.org/feed.xml", first.URL)
	require.Equal(t, "https://example.org/", first.SiteURL)
	require.Equal(t, "Example", first.Title)
	require.Equal(t, "News", first.Folder)
	expectRuleFields(t, first)
	for id, want := range rules.fields() {
		require.Equal(t, want, first.Fields[id], "字段 %s 不匹配", id)
	}

	second := out.Feeds.Feeds[1]
	require.Equal(t, "2", second.Key)
	require.Equal(t, "", second.Folder, "无分类订阅文件夹为空串")
	expectRuleFields(t, second)

	require.True(t, hasPath(calls, "/v1/categories"), "必须拉分类")
	require.True(t, hasPath(calls, "/v1/feeds"), "必须拉订阅清单")
	require.False(t, hasPath(calls, "/v1/entries"), "轻量 op 不得调用 entries 端点")
	for _, c := range *calls {
		require.NotContains(t, c.path, "/icon", "本用例订阅无图标引用，不应请求图标端点")
	}
}

// TestFeedsOp_IconEnrich 图标 enrich 复用首轮逻辑：首次拉图标并带 data；宿主持有同一指纹时不重复拉取。
func TestFeedsOp_IconEnrich(t *testing.T) {
	b1 := []byte("icon-bytes-v1")
	fx := &iconFixture{iconID: 1, ext: "ext-a", iconBytes: b1}
	p, _, _ := newHarnessData(t, iconHandler(fx))

	out, err := dispatchFeeds(t, p, nil)
	require.NoError(t, err)
	require.NotNil(t, out.Feeds)
	require.Len(t, out.Feeds.Feeds, 1)
	feed := out.Feeds.Feeds[0]
	require.Equal(t, iconHashOf(b1), feed.IconHash)
	require.Equal(t, "image/png", feed.IconMimeType)
	require.Equal(t, base64.StdEncoding.EncodeToString(b1), feed.IconData)
	require.Equal(t, 1, fx.iconCalls)

	out2, err := dispatchFeeds(t, p, map[string]string{"1": iconHashOf(b1)})
	require.NoError(t, err)
	require.Equal(t, 1, fx.iconCalls, "宿主已持有同一指纹时不应重复拉图标")
	require.Equal(t, iconHashOf(b1), out2.Feeds.Feeds[0].IconHash)
	require.Empty(t, out2.Feeds.Feeds[0].IconData)
}

// TestFeedsOp_CategoriesFailure 分类拉取失败直接返回 RPC error，不返回空清单。
func TestFeedsOp_CategoriesFailure(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/categories" {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error_message":"boom"}`))
			return
		}
		w.Write([]byte(`[]`))
	}
	p, calls := newHarness(t, handler)

	out, err := dispatchFeeds(t, p, nil)
	require.Error(t, err)
	require.Nil(t, out.Feeds, "失败时不得返回订阅清单")
	require.True(t, hasPath(calls, "/v1/categories"))
	require.False(t, hasPath(calls, "/v1/feeds"), "分类失败后不应继续拉订阅")
}

// TestFeedsOp_FeedsFailure 订阅拉取失败直接返回 RPC error，不退化空清单。
func TestFeedsOp_FeedsFailure(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/feeds" {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error_message":"boom"}`))
			return
		}
		w.Write([]byte(`[]`))
	}
	p, calls := newHarness(t, handler)

	out, err := dispatchFeeds(t, p, nil)
	require.Error(t, err)
	require.Nil(t, out.Feeds)
	require.False(t, hasPath(calls, "/v1/entries"))
}

// TestFeedsOp_EmptyListExplicitArray 远端无订阅：返回显式空数组 []，序列化后不是 null / 缺省。
func TestFeedsOp_EmptyListExplicitArray(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/categories", "/v1/feeds":
			w.Write([]byte(`[]`))
		default:
			t.Errorf("op=feeds 不应命中 %s", r.URL.Path)
		}
	}
	p, _ := newHarness(t, handler)

	out, err := dispatchFeeds(t, p, nil)
	require.NoError(t, err)
	require.NotNil(t, out.Feeds)
	require.NotNil(t, out.Feeds.Feeds, "空清单必须是非 nil 切片")
	require.Len(t, out.Feeds.Feeds, 0)

	raw, err := json.Marshal(out)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"feeds":[]`, "序列化必须是显式空数组，不能是 null")
}

// TestFeedsOp_MissingConfig 缺配置报错，不发上游请求。
func TestFeedsOp_MissingConfig(t *testing.T) {
	p := miniflux.New(nil, &fakeStore{})
	out, err := dispatchFeeds(t, p, nil)
	require.Error(t, err)
	require.Nil(t, out.Feeds)
}
