package google

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/kue02/krss/sdk/plugin"
	"github.com/stretchr/testify/require"
)

// fakeNet 记录每次请求并按可替换的 handler 返回响应；不访问真实网络。
type fakeNet struct {
	mu     sync.Mutex
	calls  []plugin.NetRequest
	handle func(req plugin.NetRequest) (plugin.NetResponse, error)
}

func (f *fakeNet) Net(_ context.Context, req plugin.NetRequest) (plugin.NetResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, req)
	return f.handle(req)
}

func (f *fakeNet) Calls() []plugin.NetRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]plugin.NetRequest(nil), f.calls...)
}

// gtxBody 拼一个 gtx 嵌套数组响应：segments 每条对应一个译文片段。
func gtxBody(segments ...string) string {
	pieces := make([][]json.RawMessage, len(segments))
	for i, seg := range segments {
		raw, _ := json.Marshal(seg)
		pieces[i] = []json.RawMessage{raw}
	}
	outer := []json.RawMessage{mustJSON(pieces)}
	body, _ := json.Marshal(outer)
	return string(body)
}

func mustJSON(v any) json.RawMessage {
	raw, _ := json.Marshal(v)
	return raw
}

func okResp(body string) plugin.NetResponse {
	return plugin.NetResponse{Status: http.StatusOK, Body: body, Encoding: "text"}
}

func TestTranslate_空文本返回空数组(t *testing.T) {
	net := &fakeNet{handle: func(plugin.NetRequest) (plugin.NetResponse, error) {
		t.Fatal("空文本不应发起请求")
		return plugin.NetResponse{}, nil
	}}
	p := New(net)

	out, err := p.Translate(context.Background(), plugin.TranslateRequest{TargetLang: "zh-CN"})
	require.NoError(t, err)
	require.Equal(t, []string{}, out.Texts)
}

func TestTranslate_空串原样回填不发请求(t *testing.T) {
	net := &fakeNet{handle: func(plugin.NetRequest) (plugin.NetResponse, error) {
		return okResp(gtxBody("你好")), nil
	}}
	p := New(net)

	out, err := p.Translate(context.Background(), plugin.TranslateRequest{
		Texts:      []string{"", "hello", ""},
		TargetLang: "zh-CN",
	})
	require.NoError(t, err)
	require.Equal(t, []string{"", "你好", ""}, out.Texts)
	require.Len(t, net.Calls(), 1)
}

func TestTranslate_单条翻译(t *testing.T) {
	net := &fakeNet{handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
		require.Equal(t, http.MethodGet, req.Method)
		require.Contains(t, req.URL, "translate.googleapis.com/translate_a/single")
		require.Contains(t, req.URL, "tl=zh-CN")
		require.Contains(t, req.URL, "q=hello")
		require.Equal(t, "application/json", req.Headers["Accept"])
		require.Equal(t, int64(42), req.FeedID)
		return okResp(gtxBody("你好")), nil
	}}
	p := New(net)

	out, err := p.Translate(context.Background(), plugin.TranslateRequest{
		Texts:      []string{"hello"},
		TargetLang: "zh-CN",
		FeedID:     42,
	})
	require.NoError(t, err)
	require.Equal(t, []string{"你好"}, out.Texts)
}

func TestTranslate_锚点批量成功(t *testing.T) {
	net := &fakeNet{handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
		require.Contains(t, req.URL, "q=")
		return okResp(gtxBody("[0] 你好\n[1] 世界")), nil
	}}
	p := New(net)

	out, err := p.Translate(context.Background(), plugin.TranslateRequest{
		Texts:      []string{"hello", "world"},
		TargetLang: "zh-CN",
	})
	require.NoError(t, err)
	require.Equal(t, []string{"你好", "世界"}, out.Texts)
	require.Len(t, net.Calls(), 1)
}

func TestTranslate_锚点解析失败回退逐句(t *testing.T) {
	var mu sync.Mutex
	call := 0
	net := &fakeNet{handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
		mu.Lock()
		call++
		n := call
		mu.Unlock()
		if n == 1 {
			// 批量返回未被锚点包裹的纯文本，解析失败。
			return okResp(gtxBody("你好 世界")), nil
		}
		if strings.Contains(req.URL, "q=hello") {
			return okResp(gtxBody("你好")), nil
		}
		return okResp(gtxBody("世界")), nil
	}}
	p := New(net)

	out, err := p.Translate(context.Background(), plugin.TranslateRequest{
		Texts:      []string{"hello", "world"},
		TargetLang: "zh-CN",
	})
	require.NoError(t, err)
	require.Equal(t, []string{"你好", "世界"}, out.Texts)
	require.Len(t, net.Calls(), 3)
}

func TestTranslate_非200返回带状态码错误(t *testing.T) {
	net := &fakeNet{handle: func(plugin.NetRequest) (plugin.NetResponse, error) {
		return plugin.NetResponse{Status: http.StatusBadGateway, Body: "boom"}, nil
	}}
	p := New(net)

	_, err := p.Translate(context.Background(), plugin.TranslateRequest{Texts: []string{"hello"}})
	require.Error(t, err)
	require.Contains(t, err.Error(), "HTTP 502")
}

func TestTranslate_截断视为失败(t *testing.T) {
	net := &fakeNet{handle: func(plugin.NetRequest) (plugin.NetResponse, error) {
		return plugin.NetResponse{Status: http.StatusOK, Body: "partial", Truncated: true}, nil
	}}
	p := New(net)

	_, err := p.Translate(context.Background(), plugin.TranslateRequest{Texts: []string{"hello"}})
	require.Error(t, err)
	require.Contains(t, err.Error(), "截断")
}

func TestTranslate_ProviderID不匹配报错(t *testing.T) {
	net := &fakeNet{handle: func(plugin.NetRequest) (plugin.NetResponse, error) {
		t.Fatal("ProviderID 不匹配不应发起请求")
		return plugin.NetResponse{}, nil
	}}
	p := New(net)

	_, err := p.Translate(context.Background(), plugin.TranslateRequest{
		ProviderID: "other",
		Texts:      []string{"hello"},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "other")
}

func TestMeta_与Manifest一致(t *testing.T) {
	p := New(nil)
	m := p.Meta()
	require.Equal(t, "google-translate", m.ID)
	require.Equal(t, "0.0.1", m.Version)
	require.Equal(t, "0.1.8", m.SDKVersion)
	require.Equal(t, "1.4.9-dev.55", m.MinHostVersion)
	require.Equal(t, plugin.TransportHTTP, m.Transport)
	require.Contains(t, m.Permissions, plugin.PermissionTranslateText)
	require.Contains(t, m.Permissions, plugin.PermissionNetwork)
	require.Equal(t, []string{"translate.googleapis.com"}, m.Network.Hosts)

	providers := p.Providers()
	require.Len(t, providers, 1)
	require.Equal(t, plugin.ProviderKindTranslate, providers[0].Kind)
	require.Equal(t, "google", providers[0].ID)
	require.Equal(t, "Google 翻译（FREE）", providers[0].Label)
}
