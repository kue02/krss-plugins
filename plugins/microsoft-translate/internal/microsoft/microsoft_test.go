package microsoft

import (
	"context"
	"encoding/json"
	"net/http"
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

// respBody 拼微软翻译响应：每条译文一个 translations 条目。
func respBody(texts ...string) string {
	arr := make([]map[string]any, len(texts))
	for i, text := range texts {
		arr[i] = map[string]any{"translations": []map[string]string{{"text": text}}}
	}
	raw, _ := json.Marshal(arr)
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
		return okResp(respBody("你好")), nil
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

func TestTranslate_单条翻译并反转义(t *testing.T) {
	net := &fakeNet{handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
		require.Equal(t, http.MethodPost, req.Method)
		require.Contains(t, req.URL, "edge.microsoft.com/translate/translatetext")
		require.Contains(t, req.URL, "to=zh-Hans")
		require.Equal(t, "application/json", req.Headers["Accept"])
		require.Equal(t, "application/json", req.Headers["Content-Type"])
		require.NotEmpty(t, req.Headers["User-Agent"])
		require.Equal(t, int64(9), req.FeedID)

		var body []string
		require.NoError(t, json.Unmarshal([]byte(req.Body), &body))
		require.Equal(t, []string{"hello"}, body)
		return okResp(respBody("AT&amp;T")), nil
	}}
	p := New(net)

	out, err := p.Translate(context.Background(), plugin.TranslateRequest{
		Texts:      []string{"hello"},
		TargetLang: "zh-CN",
		FeedID:     9,
	})
	require.NoError(t, err)
	require.Equal(t, []string{"AT&T"}, out.Texts)
}

func TestTranslate_批量保持顺序(t *testing.T) {
	net := &fakeNet{handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
		var body []string
		require.NoError(t, json.Unmarshal([]byte(req.Body), &body))
		require.Equal(t, []string{"hello", "world"}, body)
		return okResp(respBody("你好", "世界")), nil
	}}
	p := New(net)

	out, err := p.Translate(context.Background(), plugin.TranslateRequest{
		Texts:      []string{"hello", "world"},
		TargetLang: "zh-TW",
	})
	require.NoError(t, err)
	require.Equal(t, []string{"你好", "世界"}, out.Texts)
	require.Len(t, net.Calls(), 1)
}

func TestTranslate_译文条数不匹配报错(t *testing.T) {
	net := &fakeNet{handle: func(plugin.NetRequest) (plugin.NetResponse, error) {
		return okResp(respBody("你好")), nil
	}}
	p := New(net)

	_, err := p.Translate(context.Background(), plugin.TranslateRequest{Texts: []string{"hello", "world"}})
	require.Error(t, err)
	require.Contains(t, err.Error(), "期望 2 条")
}

func TestTranslate_空译文报错(t *testing.T) {
	net := &fakeNet{handle: func(plugin.NetRequest) (plugin.NetResponse, error) {
		return okResp(`[{"translations":[{"text":"  "}]},{"translations":[{"text":"世界"}]}]`), nil
	}}
	p := New(net)

	_, err := p.Translate(context.Background(), plugin.TranslateRequest{Texts: []string{"hello", "world"}})
	require.Error(t, err)
	require.Contains(t, err.Error(), "第 0 条")
}

func TestTranslate_非200报错(t *testing.T) {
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
	require.Equal(t, "microsoft-translate", m.ID)
	require.Equal(t, "0.0.1", m.Version)
	require.Equal(t, "0.1.8", m.SDKVersion)
	require.Equal(t, "1.4.9-dev.55", m.MinHostVersion)
	require.Contains(t, m.Permissions, plugin.PermissionTranslateText)
	require.Contains(t, m.Permissions, plugin.PermissionNetwork)
	require.Equal(t, []string{"edge.microsoft.com"}, m.Network.Hosts)

	providers := p.Providers()
	require.Len(t, providers, 1)
	require.Equal(t, "microsoft", providers[0].ID)
	require.Equal(t, "微软翻译（FREE）", providers[0].Label)
}
