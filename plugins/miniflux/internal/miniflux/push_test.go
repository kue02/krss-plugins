package miniflux_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"

	"github.com/kue02/krss-plugins/plugins/miniflux/internal/miniflux"
	"github.com/kue02/krss/sdk/plugin"

	"github.com/stretchr/testify/require"
)

func decodeBody(t *testing.T, body string) map[string]any {
	t.Helper()
	var m map[string]any
	require.NoError(t, json.Unmarshal([]byte(body), &m))
	return m
}

func idsOf(t *testing.T, body string) []string {
	t.Helper()
	m := decodeBody(t, body)
	raw, _ := m["entry_ids"].([]any)
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		out = append(out, itoa(int64(v.(float64))))
	}
	return out
}

// TestPush_BatchStatusAndStarred 2.3.2+：status 与 starred 各自批量，分块 ≤200。
func TestPush_BatchStatusAndStarred(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}
	p, calls := newHarness(t, handler)
	changes := []plugin.SyncChange{
		{EntryKey: "1", Action: plugin.SyncActionRead},
		{EntryKey: "2", Action: plugin.SyncActionRead},
		{EntryKey: "3", Action: plugin.SyncActionUnread},
		{EntryKey: "4", Action: plugin.SyncActionStar},
		{EntryKey: "5", Action: plugin.SyncActionUnstar},
	}
	res, err := p.Push(context.Background(), changes)
	require.NoError(t, err)
	require.Len(t, res.Accepted, 5)
	require.Empty(t, res.Failed)

	var statusCalls, starredCalls []fakeCall
	for _, c := range *calls {
		body := decodeBody(t, c.body)
		if _, ok := body["status"]; ok {
			statusCalls = append(statusCalls, c)
		} else {
			starredCalls = append(starredCalls, c)
		}
	}
	require.Len(t, statusCalls, 2, "read/unread 各一批")
	require.Len(t, starredCalls, 2, "star/unstar 各一批")

	// map 迭代顺序随机：按批次里的 status 聚合后再断言，不依赖调用顺序。
	statusIDs := map[string][]string{}
	for _, c := range statusCalls {
		body := decodeBody(t, c.body)
		status, ok := body["status"].(string)
		require.True(t, ok, "status 应为字符串")
		statusIDs[status] = append(statusIDs[status], idsOf(t, c.body)...)
	}
	require.ElementsMatch(t, []string{"1", "2"}, statusIDs["read"])
	require.ElementsMatch(t, []string{"3"}, statusIDs["unread"])
	starBodies := map[string]string{}
	for _, c := range starredCalls {
		body := decodeBody(t, c.body)
		starBodies[idsOf(t, c.body)[0]] = boolStr(body["starred"].(bool))
	}
	require.Equal(t, "true", starBodies["4"])
	require.Equal(t, "false", starBodies["5"])
}

// TestPush_LegacyStarredFallback 旧版批量 starred 400 → 逐条 GET + bookmark toggle；已对齐则幂等成功。
func TestPush_LegacyStarredFallback(t *testing.T) {
	bookmarked := map[int64]bool{}
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/entries":
			// 旧版不识别 starred 字段 → 400，触发逐条回退
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error_message":"unsupported field starred"}`))
		case "/v1/entries/4": // 远端 false，目标 star → 不一致，toggle
			w.Write([]byte(entryJSON(4, 1, "unread", "x", "https://example.org/4", "", "", "2026-12-01T10:00:00Z", false, "[]")))
		case "/v1/entries/5": // 远端 true，目标 unstar → 不一致，toggle
			w.Write([]byte(entryJSON(5, 1, "read", "y", "https://example.org/5", "", "", "2026-12-01T10:00:00Z", true, "[]")))
		case "/v1/entries/6": // 远端 false，目标 unstar → 已对齐，幂等成功不 toggle
			w.Write([]byte(entryJSON(6, 1, "unread", "z", "https://example.org/6", "", "", "2026-12-01T10:00:00Z", false, "[]")))
		case "/v1/entries/4/bookmark":
			bookmarked[4] = true
			w.WriteHeader(http.StatusNoContent)
		case "/v1/entries/5/bookmark":
			bookmarked[5] = true
			w.WriteHeader(http.StatusNoContent)
		case "/v1/entries/6/bookmark":
			t.Error("entry6 已是目标星标态，不该 toggle")
		}
	}
	p, calls := newHarness(t, handler)
	changes := []plugin.SyncChange{
		{EntryKey: "4", Action: plugin.SyncActionStar},
		{EntryKey: "5", Action: plugin.SyncActionUnstar},
		{EntryKey: "6", Action: plugin.SyncActionUnstar},
	}
	res, err := p.Push(context.Background(), changes)
	require.NoError(t, err)
	require.Len(t, res.Accepted, 3)
	require.Empty(t, res.Failed)
	require.True(t, bookmarked[4], "entry4 远端 false、目标 star，应 toggle 一次")
	require.True(t, bookmarked[5], "entry5 远端 true、目标 unstar，应 toggle 一次")
	require.False(t, bookmarked[6], "entry6 已对齐，不该 toggle")
	// 批量 starred 只试了一次（400 后记住旧版，不再重试批量）
	batchStarred := 0
	for _, c := range *calls {
		if c.path == "/v1/entries" {
			batchStarred++
		}
	}
	require.Equal(t, 1, batchStarred, "旧版只试一次批量 starred")
}

// TestPush_RetryClassification 失败分类：401/403 不可重试；5xx/429 可重试；404 已删除不可重试；Code 与分类对齐。
func TestPush_RetryClassification(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		retryable  bool
		wantMsg    string
		wantCode   string
		fallback44 bool
	}{
		{name: "401 token 无效", status: 401, retryable: false, wantMsg: "Token 无效", wantCode: plugin.SyncErrorCodeUnauthorized},
		{name: "403 无权", status: 403, retryable: false, wantMsg: "无权", wantCode: plugin.SyncErrorCodeUnauthorized},
		{name: "500 可重试", status: 500, retryable: true, wantCode: plugin.SyncErrorCodeUpstream},
		{name: "429 可重试", status: 429, retryable: true, wantCode: plugin.SyncErrorCodeUpstream},
		{name: "404 批量条目不存在", status: 404, retryable: false, wantCode: plugin.SyncErrorCodeNotFound},
		{name: "404 回退分支已删除", status: 404, retryable: false, wantMsg: "已被远端删除", wantCode: plugin.SyncErrorCodeNotFound, fallback44: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := func(w http.ResponseWriter, r *http.Request) {
				if tc.fallback44 {
					// 批量 starred 400 触发回退；逐条 GET 404 = 远端已删除
					if r.URL.Path == "/v1/entries" {
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					w.WriteHeader(http.StatusNotFound)
					return
				}
				w.WriteHeader(tc.status)
			}
			p, _ := newHarness(t, handler)
			res, err := p.Push(context.Background(), []plugin.SyncChange{
				{EntryKey: "4", Action: plugin.SyncActionStar},
			})
			require.NoError(t, err)
			require.Len(t, res.Failed, 1)
			require.Empty(t, res.Accepted)
			require.Equal(t, tc.retryable, res.Failed[0].Retryable)
			require.Equal(t, tc.wantCode, res.Failed[0].Code)
			if tc.wantMsg != "" {
				require.Contains(t, res.Failed[0].Error, tc.wantMsg)
			}
		})
	}
}

// TestPush_TransportErrorRetryable 网络层错误整批可重试。
func TestPush_TransportErrorRetryable(t *testing.T) {
	p := miniflux.New(errDoer{}, &fakeStore{values: map[string]string{
		"plugin.miniflux.serverUrl": "https://reader.example.org",
		"plugin.miniflux.apiToken":  "token",
	}})
	res, err := p.Push(context.Background(), []plugin.SyncChange{
		{EntryKey: "1", Action: plugin.SyncActionRead},
	})
	require.NoError(t, err)
	require.Len(t, res.Failed, 1)
	require.True(t, res.Failed[0].Retryable)
	require.Equal(t, plugin.SyncErrorCodeUpstream, res.Failed[0].Code)
}

// TestPush_InvalidEntryKey 非法 ID / 未知动作不可重试。
func TestPush_InvalidEntryKey(t *testing.T) {
	p, _ := newHarness(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	res, err := p.Push(context.Background(), []plugin.SyncChange{
		{EntryKey: "not-a-number", Action: plugin.SyncActionRead},
		{EntryKey: "7", Action: "explode"},
	})
	require.NoError(t, err)
	require.Len(t, res.Failed, 2)
	for _, f := range res.Failed {
		require.False(t, f.Retryable)
		require.Equal(t, plugin.SyncErrorCodeInvalid, f.Code)
	}
}

type errDoer struct{}

func (errDoer) Net(context.Context, plugin.NetRequest) (plugin.NetResponse, error) {
	return plugin.NetResponse{}, errors.New("network down")
}

// TestPush_LegacyStarredFallback422 旧版批量 starred 返回 422 同样触发逐条回退（不只 400）。
func TestPush_LegacyStarredFallback422(t *testing.T) {
	bookmarked := map[int64]bool{}
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/entries":
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"error_message":"unsupported field starred"}`))
		case "/v1/entries/7": // 远端 false，目标 star → 不一致，toggle
			w.Write([]byte(entryJSON(7, 1, "unread", "x", "https://example.org/7", "", "", "2026-12-01T10:00:00Z", false, "[]")))
		case "/v1/entries/7/bookmark":
			bookmarked[7] = true
			w.WriteHeader(http.StatusNoContent)
		}
	}
	p, _ := newHarness(t, handler)
	res, err := p.Push(context.Background(), []plugin.SyncChange{
		{EntryKey: "7", Action: plugin.SyncActionStar},
	})
	require.NoError(t, err)
	require.Len(t, res.Accepted, 1)
	require.Empty(t, res.Failed)
	require.True(t, bookmarked[7], "422 后应逐条 toggle")
}

// TestPush_StatusChunkOver200 单组 >200 条目按 200 分两块提交。
func TestPush_StatusChunkOver200(t *testing.T) {
	handler := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}
	p, calls := newHarness(t, handler)
	changes := make([]plugin.SyncChange, 201)
	for i := range changes {
		changes[i] = plugin.SyncChange{EntryKey: itoa(int64(i + 1)), Action: plugin.SyncActionRead}
	}
	res, err := p.Push(context.Background(), changes)
	require.NoError(t, err)
	require.Len(t, res.Accepted, 201)
	require.Empty(t, res.Failed)

	var statusCalls []fakeCall
	for _, c := range *calls {
		if _, ok := decodeBody(t, c.body)["status"]; ok {
			statusCalls = append(statusCalls, c)
		}
	}
	require.Len(t, statusCalls, 2, "201 条应拆两块")
	require.Len(t, idsOf(t, statusCalls[0].body), 200)
	require.Len(t, idsOf(t, statusCalls[1].body), 1)
}

// TestPush_AcceptedAndFailedCoexist 同一 Push 内部分成功、部分失败，按条目归类不吞失败。
func TestPush_AcceptedAndFailedCoexist(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		body := decodeBody(t, readBody(r))
		if body["status"] == "read" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error_message":"upstream boom"}`))
	}
	p, _ := newHarness(t, handler)
	res, err := p.Push(context.Background(), []plugin.SyncChange{
		{EntryKey: "1", Action: plugin.SyncActionRead},
		{EntryKey: "2", Action: plugin.SyncActionUnread},
	})
	require.NoError(t, err)
	require.Len(t, res.Accepted, 1)
	require.Len(t, res.Failed, 1)
	require.Equal(t, "1", res.Accepted[0].EntryKey)
	require.Equal(t, "2", res.Failed[0].EntryKey)
	require.True(t, res.Failed[0].Retryable, "5xx 应可重试")
	require.Equal(t, plugin.SyncErrorCodeUpstream, res.Failed[0].Code)
}

func readBody(r *http.Request) string {
	if r.Body == nil {
		return ""
	}
	defer r.Body.Close()
	body, _ := io.ReadAll(r.Body)
	return string(body)
}
