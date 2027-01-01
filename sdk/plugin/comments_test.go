package plugin

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// commentFixture 一个最小评论插件：CommentProvider 全部方法由可控的 page / err 兜底。
type commentFixture struct {
	meta      Meta
	providers []CommentProviderInfo
	page      CommentPage
	err       error
}

func (p *commentFixture) Meta() Meta                          { return p.meta }
func (p *commentFixture) Actions() []Action                   { return nil }
func (p *commentFixture) SettingsSections() []SettingsSection { return nil }
func (p *commentFixture) EntryProcessors() []EntryProcessor   { return nil }
func (p *commentFixture) FetchClassifiers() []FetchClassifier { return nil }

func (p *commentFixture) CommentProviders() []CommentProviderInfo { return p.providers }
func (p *commentFixture) ListComments(_ context.Context, _ CommentListRequest) (CommentPage, error) {
	return p.page, p.err
}
func (p *commentFixture) ListCommentReplies(_ context.Context, _ CommentRepliesRequest) (CommentPage, error) {
	return p.page, p.err
}

func TestAsCommentError(t *testing.T) {
	// nil → nil
	require.Nil(t, AsCommentError(nil))

	// 已是 *CommentError 原样返回（不丢 kind / retryable）
	ce := NewCommentError(CommentErrorAuth, "login required", false)
	require.Same(t, ce, AsCommentError(ce))

	// 普通 error → unknown
	got := AsCommentError(ErrCapabilityUnknown)
	require.Equal(t, CommentErrorUnknown, got.Kind)
	require.False(t, got.Retryable)
	require.NotEmpty(t, got.Message)
}

func TestNewCommentError_空kind回落unknown(t *testing.T) {
	got := NewCommentError("", "boom", true)
	require.Equal(t, CommentErrorUnknown, got.Kind)
	require.True(t, got.Retryable)
}

func TestCapabilityWords_计数与权限词对齐(t *testing.T) {
	words := CapabilityWords()
	require.Len(t, words, 16, "能力词数量与既有契约一致；新增词需同步进 capabilityWords")
	for _, w := range words {
		require.True(t, IsValidPermission(w), "能力词必须同时是合法权限词: %s", w)
	}
	require.Contains(t, words, PermissionCommentsProvider)
	require.Contains(t, words, PermissionEntryCardDecorate)
}

func TestCommentProvider_自动登记能力(t *testing.T) {
	fx := &commentFixture{
		meta:      Meta{ID: "fx", Permissions: []string{PermissionCommentsProvider}},
		providers: []CommentProviderInfo{{ID: "fx", Label: "X", Hosts: []string{"bilibili.com"}}},
		page: CommentPage{
			Items:   []CommentItem{{ID: "c1", Author: CommentAuthor{Name: "a"}, Content: "hi"}},
			HasMore: true,
			Sort:    CommentSortHot,
		},
	}

	host, err := NewCapabilityHost(context.Background(), fx, "fx")
	require.NoError(t, err)
	require.Contains(t, host.Keys(), PermissionCommentsProvider)

	// list 往返：出参 {page}，Items 非 null。
	listRaw, _ := json.Marshal(map[string]any{"op": "list", "list": CommentListRequest{Target: CommentTarget{URL: "https://www.bilibili.com/x"}}})
	res, err := host.Dispatch(context.Background(), CapabilityRequest{Key: PermissionCommentsProvider, Payload: listRaw})
	require.NoError(t, err)
	var out struct {
		Page  *CommentPage  `json:"page"`
		Error *CommentError `json:"error"`
	}
	require.NoError(t, json.Unmarshal(res.Payload, &out))
	require.Nil(t, out.Error)
	require.NotNil(t, out.Page)
	require.Len(t, out.Page.Items, 1)
	require.True(t, out.Page.HasMore)
	require.Equal(t, CommentSortHot, out.Page.Sort)

	// replies 往返。
	repliesRaw, _ := json.Marshal(map[string]any{"op": "replies", "replies": CommentRepliesRequest{RootID: "c1"}})
	res, err = host.Dispatch(context.Background(), CapabilityRequest{Key: PermissionCommentsProvider, Payload: repliesRaw})
	require.NoError(t, err)
	out = struct {
		Page  *CommentPage  `json:"page"`
		Error *CommentError `json:"error"`
	}{}
	require.NoError(t, json.Unmarshal(res.Payload, &out))
	require.NotNil(t, out.Page)
}

func TestCommentProvider_错误归类进payload不丢kind(t *testing.T) {
	fx := &commentFixture{
		meta:      Meta{ID: "fx"},
		providers: []CommentProviderInfo{{ID: "fx", Label: "X"}},
		err:       NewCommentError(CommentErrorAuth, "未登录", false),
	}
	host, err := NewCapabilityHost(context.Background(), fx, "fx")
	require.NoError(t, err)

	listRaw, _ := json.Marshal(map[string]any{"op": "list", "list": CommentListRequest{}})
	res, err := host.Dispatch(context.Background(), CapabilityRequest{Key: PermissionCommentsProvider, Payload: listRaw})
	// Go error 恒 nil：错误归类走 payload.error。
	require.NoError(t, err)
	var out struct {
		Page  *CommentPage  `json:"page"`
		Error *CommentError `json:"error"`
	}
	require.NoError(t, json.Unmarshal(res.Payload, &out))
	require.Nil(t, out.Page)
	require.NotNil(t, out.Error)
	require.Equal(t, CommentErrorAuth, out.Error.Kind)
	require.Equal(t, "未登录", out.Error.Message)
	require.False(t, out.Error.Retryable)
}

func TestCommentProvider_非法op回落unsupported(t *testing.T) {
	fx := &commentFixture{meta: Meta{ID: "fx"}}
	host, err := NewCapabilityHost(context.Background(), fx, "fx")
	require.NoError(t, err)

	raw, _ := json.Marshal(map[string]any{"op": "nope"})
	res, err := host.Dispatch(context.Background(), CapabilityRequest{Key: PermissionCommentsProvider, Payload: raw})
	require.NoError(t, err)
	var out struct {
		Error *CommentError `json:"error"`
	}
	require.NoError(t, json.Unmarshal(res.Payload, &out))
	require.NotNil(t, out.Error)
	require.Equal(t, CommentErrorUnsupported, out.Error.Kind)
}

func TestRegistryCommentProviders_枚举与查找(t *testing.T) {
	a := &commentFixture{meta: Meta{ID: "a"}, providers: []CommentProviderInfo{{ID: "a", Label: "A", Hosts: []string{"zhihu.com"}}}}
	b := &commentFixture{meta: Meta{ID: "b"}, providers: []CommentProviderInfo{{ID: "b", Label: "B", Hosts: []string{"youtube.com"}}}}

	r := NewRegistry()
	require.NoError(t, r.Register(a))
	require.NoError(t, r.Register(b))
	require.True(t, r.SetEnabled("b", false))

	// 枚举只列已启用，按 pluginID 排序。
	named := r.CommentProviders()
	require.Len(t, named, 1)
	require.Equal(t, "a", named[0].PluginID)

	// Lookup 不管启停：停用的 b 仍能查到。
	provider, info, ok := r.LookupCommentProvider("b", "b")
	require.True(t, ok)
	require.NotNil(t, provider)
	require.Equal(t, "B", info.Label)

	_, _, ok = r.LookupCommentProvider("ghost", "b")
	require.False(t, ok)
	_, _, ok = r.LookupCommentProvider("a", "nope")
	require.False(t, ok)
}

// --- 外部轨适配器往返 ---

func TestRemoteCommentProvider_RoundTrip(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/meta", func(w http.ResponseWriter, _ *http.Request) {
		testWriteJSON(w, metaResponse{
			ID: "fake-external",
			CommentProviders: []CommentProviderInfo{
				{ID: "x", Label: "X", Hosts: []string{"bilibili.com", "b23.tv"}, Sorts: []string{CommentSortHot, CommentSortNew}},
			},
		})
	})
	mux.HandleFunc(RouteCapabilities, func(w http.ResponseWriter, r *http.Request) {
		key := testLastSegment(r.URL.Path)
		if key != PermissionCommentsProvider {
			testWriteError(w, http.StatusNotFound, ErrCapabilityUnknown)
			return
		}
		var req CapabilityRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		var inner struct {
			Op string `json:"op"`
		}
		if len(req.Payload) > 0 {
			_ = json.Unmarshal(req.Payload, &inner)
		}
		switch inner.Op {
		case "list", "replies":
			testWriteJSON(w, map[string]any{"payload": map[string]any{"page": CommentPage{
				Items:   []CommentItem{{ID: "c1", Author: CommentAuthor{Name: "u"}, Content: "hi"}},
				HasMore: true,
			}}})
		default:
			testWriteJSON(w, map[string]any{"payload": map[string]any{"error": CommentError{Kind: CommentErrorRisk, Message: "风控", Retryable: true}}})
		}
	})
	env := startExtPlugin(t, mux)

	infos := env.p.CommentProviders()
	require.Len(t, infos, 1)
	require.Equal(t, "x", infos[0].ID)

	page, err := env.p.ListComments(context.Background(), CommentListRequest{Target: CommentTarget{URL: "https://www.bilibili.com/x"}})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.True(t, page.HasMore)

	page, err = env.p.ListCommentReplies(context.Background(), CommentRepliesRequest{RootID: "c1"})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
}

func TestRemoteCommentProvider_错误kind保留(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/meta", func(w http.ResponseWriter, _ *http.Request) {
		testWriteJSON(w, metaResponse{ID: "fake-external"})
	})
	mux.HandleFunc(RouteCapabilities, func(w http.ResponseWriter, _ *http.Request) {
		testWriteJSON(w, map[string]any{"payload": map[string]any{"error": CommentError{Kind: CommentErrorAuth, Message: "未登录", Retryable: false}}})
	})
	env := startExtPlugin(t, mux)

	_, err := env.p.ListComments(context.Background(), CommentListRequest{})
	require.Error(t, err)
	ce := AsCommentError(err)
	require.Equal(t, CommentErrorAuth, ce.Kind)
	require.Equal(t, "未登录", ce.Message)
	require.False(t, ce.Retryable)
}

func TestRemoteCommentProvider_404归类unsupported(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/meta", func(w http.ResponseWriter, _ *http.Request) {
		testWriteJSON(w, metaResponse{ID: "fake-external"})
	})
	mux.HandleFunc(RouteCapabilities, func(w http.ResponseWriter, _ *http.Request) {
		testWriteError(w, http.StatusNotFound, ErrCapabilityUnknown)
	})
	env := startExtPlugin(t, mux)

	_, err := env.p.ListComments(context.Background(), CommentListRequest{})
	require.Error(t, err)
	ce := AsCommentError(err)
	require.Equal(t, CommentErrorUnsupported, ce.Kind)
}

func TestRemoteCommentProvider_传输故障归类network(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/meta", func(w http.ResponseWriter, _ *http.Request) {
		testWriteJSON(w, metaResponse{ID: "fake-external"})
	})
	env := startExtPlugin(t, mux)
	// 关掉假插件进程，再发调用 ⇒ 连接失败 / 传输错误。
	env.srv.Close()
	_, err := env.p.ListComments(context.Background(), CommentListRequest{})
	require.Error(t, err)
	ce := AsCommentError(err)
	require.Equal(t, CommentErrorNetwork, ce.Kind)
}
