package youdao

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

func okResp(body string) plugin.NetResponse {
	return plugin.NetResponse{Status: http.StatusOK, Body: body, Encoding: "text"}
}

func respJSON(translation []string, errorCode any) string {
	raw, _ := json.Marshal(map[string]any{"translation": translation, "errorCode": errorCode})
	return string(raw)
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

func TestTranslate_空串原样回填(t *testing.T) {
	net := &fakeNet{handle: func(plugin.NetRequest) (plugin.NetResponse, error) {
		return okResp(respJSON([]string{"你好"}, 0)), nil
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
		require.Contains(t, req.URL, "aidemo.youdao.com/trans")
		require.Contains(t, req.URL, "to=zh-CHS")
		require.Contains(t, req.URL, "q=hello")
		require.Equal(t, "https://fanyi.youdao.com/", req.Headers["Referer"])
		require.NotEmpty(t, req.Headers["User-Agent"])
		require.Equal(t, int64(7), req.FeedID)
		return okResp(respJSON([]string{"你好"}, 0)), nil
	}}
	p := New(net)

	out, err := p.Translate(context.Background(), plugin.TranslateRequest{
		Texts:      []string{"hello"},
		TargetLang: "zh-CN",
		FeedID:     7,
	})
	require.NoError(t, err)
	require.Equal(t, []string{"你好"}, out.Texts)
}

func TestTranslate_逐条保持顺序(t *testing.T) {
	net := &fakeNet{handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
		switch {
		case strings.Contains(req.URL, "q=hello"):
			return okResp(respJSON([]string{"你好"}, 0)), nil
		case strings.Contains(req.URL, "q=world"):
			return okResp(respJSON([]string{"世界"}, 0)), nil
		default:
			return okResp(respJSON([]string{"其它"}, 0)), nil
		}
	}}
	p := New(net)

	out, err := p.Translate(context.Background(), plugin.TranslateRequest{
		Texts:      []string{"hello", "world", "foo"},
		TargetLang: "zh-CN",
	})
	require.NoError(t, err)
	require.Equal(t, []string{"你好", "世界", "其它"}, out.Texts)
	require.Len(t, net.Calls(), 3)
}

func TestTranslate_上游要求登录时给出可读原因(t *testing.T) {
	net := &fakeNet{handle: func(plugin.NetRequest) (plugin.NetResponse, error) {
		return okResp(`{"code":401,"msg":"not login"}`), nil
	}}
	p := New(net)

	_, err := p.Translate(context.Background(), plugin.TranslateRequest{Texts: []string{"hello"}})
	require.Error(t, err)
	require.Contains(t, err.Error(), "401")
	require.Contains(t, err.Error(), "not login")
	require.NotContains(t, err.Error(), "空译文")
}

func TestTranslate_限流errorCode411报错(t *testing.T) {
	net := &fakeNet{handle: func(plugin.NetRequest) (plugin.NetResponse, error) {
		return okResp(respJSON(nil, 411)), nil
	}}
	p := New(net)

	_, err := p.Translate(context.Background(), plugin.TranslateRequest{Texts: []string{"hello"}})
	require.Error(t, err)
	require.Contains(t, err.Error(), "411")
}

func TestTranslate_errorCode为字符串(t *testing.T) {
	net := &fakeNet{handle: func(plugin.NetRequest) (plugin.NetResponse, error) {
		return okResp(respJSON([]string{"你好"}, "0")), nil
	}}
	p := New(net)

	out, err := p.Translate(context.Background(), plugin.TranslateRequest{Texts: []string{"hello"}})
	require.NoError(t, err)
	require.Equal(t, []string{"你好"}, out.Texts)
}

func TestTranslate_非200报错(t *testing.T) {
	net := &fakeNet{handle: func(plugin.NetRequest) (plugin.NetResponse, error) {
		return plugin.NetResponse{Status: http.StatusServiceUnavailable, Body: "busy"}, nil
	}}
	p := New(net)

	_, err := p.Translate(context.Background(), plugin.TranslateRequest{Texts: []string{"hello"}})
	require.Error(t, err)
	require.Contains(t, err.Error(), "HTTP 503")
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
		t.Fatal("不应发起请求")
		return plugin.NetResponse{}, nil
	}}
	p := New(net)

	_, err := p.Translate(context.Background(), plugin.TranslateRequest{
		ProviderID: "google",
		Texts:      []string{"hello"},
	})
	require.Error(t, err)
}

func TestMeta_与Manifest一致(t *testing.T) {
	p := New(nil)
	m := p.Meta()
	require.Equal(t, "youdao-translate", m.ID)
	require.Equal(t, "0.0.1", m.Version)
	require.Equal(t, "0.1.8", m.SDKVersion)
	require.Equal(t, "1.4.9-dev.55", m.MinHostVersion)
	require.Contains(t, m.Permissions, plugin.PermissionTranslateText)
	require.Contains(t, m.Permissions, plugin.PermissionNetwork)
	require.Equal(t, []string{"aidemo.youdao.com"}, m.Network.Hosts)

	providers := p.Providers()
	require.Len(t, providers, 1)
	require.Equal(t, "youdao", providers[0].ID)
	require.Equal(t, "有道翻译（FREE）", providers[0].Label)
}
