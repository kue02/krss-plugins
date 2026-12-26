package rsshub

// RSSHub 地址改写（rsshub.ts 移植）与 settings.schema 两个动作的单元测试。
// 用可注入的假 feeds + 假 store 覆盖 rewrite / preview / apply（含冲突 review）的纯逻辑。

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/kue02/krss/sdk/model"
	"github.com/kue02/krss/sdk/plugin"

	"github.com/stretchr/testify/require"
)

func TestRewriteRssHubURL(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		base      string
		accessKey string
		want      string
	}{
		{
			name: "公共实例换到自有实例（无 key）",
			raw:  "https://rsshub.app/twitter/user/x",
			base: "https://rsshub.example.com",
			want: "https://rsshub.example.com/twitter/user/x",
		},
		{
			name:      "写入 access_key 为 key 参数",
			raw:       "https://rsshub.app/twitter/user/x",
			base:      "https://rsshub.example.com",
			accessKey: "k1",
			want:      "https://rsshub.example.com/twitter/user/x?key=k1",
		},
		{
			name: "保留原查询参数并追加 key",
			raw:  "https://rsshub.app/twitter/user/x?filter=abc&limit=10",
			base: "https://rsshub.example.com",
			// key 为空、原查询无 key ⇒ 保持原样
			want: "https://rsshub.example.com/twitter/user/x?filter=abc&limit=10",
		},
		{
			name:      "有 key 且原查询有多参数 → 末尾追加",
			raw:       "https://rsshub.app/twitter/user/x?filter=abc&limit=10",
			base:      "https://rsshub.example.com",
			accessKey: "k1",
			want:      "https://rsshub.example.com/twitter/user/x?filter=abc&limit=10&key=k1",
		},
		{
			name: "access_key 为空 → 清掉已有的 key（保留其余参数）",
			raw:  "https://rsshub.app/x?key=old&a=1",
			base: "https://rsshub.example.com",
			want: "https://rsshub.example.com/x?a=1",
		},
		{
			name: "目标实例带路径前缀 → 拼在前面",
			raw:  "https://rsshub.app/twitter/user/x",
			base: "https://example.com/rsshub",
			want: "https://example.com/rsshub/twitter/user/x",
		},
		{
			name: "目标实例末段斜杠被去掉",
			raw:  "https://rsshub.app/twitter/user/x",
			base: "https://rsshub.example.com/",
			want: "https://rsshub.example.com/twitter/user/x",
		},
		{
			name: "不是 RSSHub 地址 → 原样（返回空串）",
			raw:  "https://blog.example.com/feed.xml",
			base: "https://rsshub.example.com",
			want: "",
		},
		{
			name: "base 为空 → 返回空串",
			raw:  "https://rsshub.app/twitter/user/x",
			base: "",
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, rewriteRssHubURL(tc.raw, tc.base, tc.accessKey, nil))
		})
	}
}

func TestIsRssHubURL(t *testing.T) {
	require.True(t, isRssHubURL("https://rsshub.app/x", nil))
	require.True(t, isRssHubURL("https://my-rsshub.example.com/x", nil))
	require.True(t, isRssHubURL("https://myhub.example.com/x", []string{"https://myhub.example.com"}))
	require.False(t, isRssHubURL("https://blog.example.com/feed.xml", nil))
	require.False(t, isRssHubURL("not-a-url", nil))
}

// settingsActionInvoker 从 Plugin.Actions() 取指定 id 的动作并断言它实现 plugin.Invoker。
func settingsActionInvoker(t *testing.T, id string) plugin.Invoker {
	t.Helper()
	for _, action := range (Plugin{}).Actions() {
		if action.ID() != id {
			continue
		}
		invoker, ok := action.(plugin.Invoker)
		require.True(t, ok, "%s 要实现 plugin.Invoker", id)
		return invoker
	}
	require.FailNowf(t, "缺少动作", "rsshub 插件没有 %s", id)
	return nil
}

// withInstance 设置全局 store 的实例地址 / access_key，测试后还原。
func withInstance(t *testing.T, base, accessKey string) {
	t.Helper()
	old := store
	values := map[string]string{"plugin.rsshub.base_url": base}
	if accessKey != "" {
		values["plugin.rsshub.access_key"] = accessKey
	}
	store = newFakeStore(values)
	t.Cleanup(func() { store = old })
}

func TestPreviewAction_OnlyRewritesRssHubFeeds(t *testing.T) {
	withInstance(t, "https://rsshub.example.com", "")
	feeds := []model.Feed{
		{ID: 1, Title: "路由A", URL: "https://rsshub.app/twitter/user/x"},
		{ID: 2, Title: "普通源", URL: "https://blog.example.com/feed.xml"},
	}

	result, err := settingsActionInvoker(t, "instance.preview").Invoke(context.Background(), plugin.InvokeRequest{Feeds: feeds})
	require.NoError(t, err)
	require.Equal(t, "preview", result.Kind)

	var payload previewPayload
	require.NoError(t, json.Unmarshal(result.Payload, &payload))
	require.Equal(t, "预览改写", payload.Title)
	require.Len(t, payload.Rows, 1, "只列出真正会变化的 RSSHub 订阅")
	require.Equal(t, "1", payload.Rows[0].ID)
	require.Equal(t, "路由A", payload.Rows[0].Label)
	require.Equal(t, "add", payload.Rows[0].Status)
	require.Contains(t, payload.Rows[0].Detail, "→ https://rsshub.example.com/twitter/user/x")
}

func TestApplyAction_NoDecisionsWithConflict_ReturnsReview(t *testing.T) {
	withInstance(t, "https://rsshub.example.com", "")
	feeds := []model.Feed{
		{ID: 1, Title: "待改写", URL: "https://rsshub.app/twitter/user/x"},
		{ID: 2, Title: "已存在目标", URL: "https://rsshub.example.com/twitter/user/x"},
		{ID: 3, Title: "无冲突", URL: "https://rsshub.app/twitter/user/y"},
	}

	// 首轮点「换到该实例」不带 decisions：有冲突 ⇒ 返回 review 对话框。
	// FeedStats 用宿主注入的条数/星标，detail 按 settings.rsshub_merge_line 展示。
	stats := map[string]plugin.FeedStat{
		"1": {Entries: 3, Starred: 5},
		"2": {Entries: 7, Starred: 9},
	}
	result, err := settingsActionInvoker(t, "instance.apply").Invoke(context.Background(), plugin.InvokeRequest{Feeds: feeds, FeedStats: stats})
	require.NoError(t, err)
	require.Equal(t, "review", result.Kind)

	var payload reviewPayload
	require.NoError(t, json.Unmarshal(result.Payload, &payload))
	require.Equal(t, "换链接后与已有订阅重复", payload.Title)
	require.Equal(t, "instance.apply", payload.SubmitAction)
	require.Len(t, payload.Rows, 1, "只有冲突项进对话框")
	require.Equal(t, "1", payload.Rows[0].ID)
	require.Equal(t, "待改写（3 条 / 5 星标）→ 并入 已存在目标（7 条 / 9 星标）", payload.Rows[0].Detail,
		"detail 依 merge_line 语义带源/目标条数与星标数")
	require.Len(t, payload.Rows[0].Actions, 2)
	require.Equal(t, "merge", payload.Rows[0].Actions[0].ID)
	require.Equal(t, "skip", payload.Rows[0].Actions[1].ID)

	// 取不到 FeedStats 时按 0 展示，不 panic。
	noStats, err := settingsActionInvoker(t, "instance.apply").Invoke(context.Background(), plugin.InvokeRequest{Feeds: feeds})
	require.NoError(t, err)
	var payloadZero reviewPayload
	require.NoError(t, json.Unmarshal(noStats.Payload, &payloadZero))
	require.Equal(t, "待改写（0 条 / 0 星标）→ 并入 已存在目标（0 条 / 0 星标）", payloadZero.Rows[0].Detail)
}

func TestApplyAction_NoDecisionsNoConflict_DirectHostOps(t *testing.T) {
	withInstance(t, "https://rsshub.example.com", "")
	feeds := []model.Feed{
		{ID: 3, Title: "无冲突", URL: "https://rsshub.app/twitter/user/y"},
	}
	result, err := settingsActionInvoker(t, "instance.apply").Invoke(context.Background(), plugin.InvokeRequest{Feeds: feeds})
	require.NoError(t, err)
	require.Equal(t, "hostOps", result.Kind)

	var payload hostOpsPayload
	require.NoError(t, json.Unmarshal(result.Payload, &payload))
	require.Len(t, payload.Ops, 1)
	require.Equal(t, "feed.updateUrl", payload.Ops[0].Op)
	require.Equal(t, int64(3), payload.Ops[0].FeedID)
	require.Equal(t, "https://rsshub.example.com/twitter/user/y", payload.Ops[0].URL)
}

func TestApplyAction_MergeAndUpdate(t *testing.T) {
	withInstance(t, "https://rsshub.example.com", "")
	feeds := []model.Feed{
		{ID: 1, Title: "待改写", URL: "https://rsshub.app/twitter/user/x"},
		{ID: 2, Title: "已存在目标", URL: "https://rsshub.example.com/twitter/user/x"},
		{ID: 3, Title: "无冲突", URL: "https://rsshub.app/twitter/user/y"},
	}
	params := map[string]any{
		"decisions": []any{map[string]any{"id": "1", "action": "merge"}},
	}

	result, err := settingsActionInvoker(t, "instance.apply").Invoke(context.Background(), plugin.InvokeRequest{Feeds: feeds, Params: params})
	require.NoError(t, err)
	require.Equal(t, "hostOps", result.Kind)

	var payload hostOpsPayload
	require.NoError(t, json.Unmarshal(result.Payload, &payload))
	require.Len(t, payload.Ops, 2, "一条 merge + 一条 updateUrl")

	ops := map[string]hostOp{}
	for _, op := range payload.Ops {
		ops[op.Op] = op
	}
	merge, ok := ops["feed.merge"]
	require.True(t, ok)
	require.Equal(t, int64(1), merge.SourceFeedID)
	require.Equal(t, int64(2), merge.TargetFeedID, "target 从当前 Feeds 按改写后 URL 找到")

	update, ok := ops["feed.updateUrl"]
	require.True(t, ok)
	require.Equal(t, int64(3), update.FeedID)
	require.Equal(t, "https://rsshub.example.com/twitter/user/y", update.URL)
}

func TestApplyAction_SkipConflict(t *testing.T) {
	withInstance(t, "https://rsshub.example.com", "")
	feeds := []model.Feed{
		{ID: 1, Title: "待改写", URL: "https://rsshub.app/twitter/user/x"},
		{ID: 2, Title: "已存在目标", URL: "https://rsshub.example.com/twitter/user/x"},
	}
	params := map[string]any{
		"decisions": []any{map[string]any{"id": "1", "action": "skip"}},
	}

	result, err := settingsActionInvoker(t, "instance.apply").Invoke(context.Background(), plugin.InvokeRequest{Feeds: feeds, Params: params})
	require.NoError(t, err)

	var payload hostOpsPayload
	require.NoError(t, json.Unmarshal(result.Payload, &payload))
	require.Empty(t, payload.Ops, "skip 的冲突项不产生任何 op")
	require.Contains(t, result.Message, "已跳过 1 条冲突项")
}

func TestActions_RequireBaseURL(t *testing.T) {
	withInstance(t, "", "")
	for _, id := range []string{"instance.preview", "instance.apply"} {
		_, err := settingsActionInvoker(t, id).Invoke(context.Background(), plugin.InvokeRequest{})
		require.Error(t, err, "%s 没填实例地址要报错", id)
		require.Contains(t, err.Error(), "请先填写 RSSHub 实例地址")
	}
}

// ---- url.rewrite 地址改写 hook ----

func invokeUrlRewrite(t *testing.T, raw string) urlRewritePayload {
	t.Helper()
	result, err := settingsActionInvoker(t, "url.rewrite").Invoke(context.Background(), plugin.InvokeRequest{
		Params: map[string]any{"url": raw},
	})
	require.NoError(t, err)
	require.Equal(t, "urlRewrite", result.Kind)
	var payload urlRewritePayload
	require.NoError(t, json.Unmarshal(result.Payload, &payload))
	return payload
}

func TestUrlRewriteAction_RewritesPublicInstance(t *testing.T) {
	withInstance(t, "https://rsshub.example.com", "k1")

	payload := invokeUrlRewrite(t, "https://rsshub.app/twitter/user/x")
	require.True(t, payload.Changed)
	require.Equal(t, "https://rsshub.example.com/twitter/user/x?key=k1", payload.URL)
}

func TestUrlRewriteAction_RewritesRsshubHost(t *testing.T) {
	withInstance(t, "https://rsshub.example.com", "")

	payload := invokeUrlRewrite(t, "https://my-rsshub.elsewhere.dev/twitter/user/x")
	require.True(t, payload.Changed)
	require.Equal(t, "https://rsshub.example.com/twitter/user/x", payload.URL)
}

func TestUrlRewriteAction_ClearsExistingKeyWhenNoAccessKey(t *testing.T) {
	withInstance(t, "https://rsshub.example.com", "")

	payload := invokeUrlRewrite(t, "https://rsshub.app/x?key=old&a=1")
	require.True(t, payload.Changed)
	require.Equal(t, "https://rsshub.example.com/x?a=1", payload.URL)
}

func TestUrlRewriteAction_NonRssHubURLKept(t *testing.T) {
	withInstance(t, "https://rsshub.example.com", "k1")

	payload := invokeUrlRewrite(t, "https://sspai.com/feed")
	require.False(t, payload.Changed)
	require.Empty(t, payload.URL)
}

func TestUrlRewriteAction_InvalidURLKept(t *testing.T) {
	withInstance(t, "https://rsshub.example.com", "k1")

	payload := invokeUrlRewrite(t, "not-a-url")
	require.False(t, payload.Changed)
	require.Empty(t, payload.URL)
}

func TestUrlRewriteAction_NoBaseURLKept(t *testing.T) {
	withInstance(t, "", "")

	payload := invokeUrlRewrite(t, "https://rsshub.app/twitter/user/x")
	require.False(t, payload.Changed)
	require.Empty(t, payload.URL)
}

func TestUrlRewriteAction_AlreadyTargetInstanceKept(t *testing.T) {
	withInstance(t, "https://rsshub.example.com", "")

	payload := invokeUrlRewrite(t, "https://rsshub.example.com/twitter/user/x")
	require.False(t, payload.Changed)
	require.Empty(t, payload.URL)
}

func TestUrlRewriteAction_MissingURLKept(t *testing.T) {
	withInstance(t, "https://rsshub.example.com", "k1")

	result, err := settingsActionInvoker(t, "url.rewrite").Invoke(context.Background(), plugin.InvokeRequest{})
	require.NoError(t, err)
	require.Equal(t, "urlRewrite", result.Kind)
	var payload urlRewritePayload
	require.NoError(t, json.Unmarshal(result.Payload, &payload))
	require.False(t, payload.Changed)
	require.Empty(t, payload.URL)
}
