package bilibili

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

func chatResp(content, finishReason string) string {
	raw, _ := json.Marshal(map[string]any{
		"choices": []map[string]any{
			{"message": map[string]string{"content": content}, "finish_reason": finishReason},
		},
	})
	return string(raw)
}

func decodeBody(t *testing.T, body string) map[string]any {
	t.Helper()
	var out map[string]any
	require.NoError(t, json.Unmarshal([]byte(body), &out))
	return out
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
		return okResp(chatResp("你好", "stop")), nil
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
		require.Equal(t, http.MethodPost, req.Method)
		require.Contains(t, req.URL, "index-translate.bilibili.com/v1/chat/completions")
		require.Equal(t, "application/json", req.Headers["Accept"])
		require.Equal(t, int64(3), req.FeedID)
		body := decodeBody(t, req.Body)
		require.Equal(t, model, body["model"])
		require.Equal(t, false, body["chat_template_kwargs"].(map[string]any)["enable_thinking"])
		messages := body["messages"].([]any)
		require.Len(t, messages, 1)
		require.Equal(t, "user", messages[0].(map[string]any)["role"])
		return okResp(chatResp("你好", "stop")), nil
	}}
	p := New(net)

	out, err := p.Translate(context.Background(), plugin.TranslateRequest{
		Texts:      []string{"hello"},
		TargetLang: "zh-CN",
		FeedID:     3,
	})
	require.NoError(t, err)
	require.Equal(t, []string{"你好"}, out.Texts)
}

func TestTranslate_批量JSON翻译(t *testing.T) {
	net := &fakeNet{handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
		body := decodeBody(t, req.Body)
		messages := body["messages"].([]any)
		require.Len(t, messages, 2)
		require.Equal(t, "system", messages[0].(map[string]any)["role"])
		require.Equal(t, "user", messages[1].(map[string]any)["role"])
		return okResp(chatResp(`{"translations":["你好","世界"]}`, "stop")), nil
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

func TestTranslate_代码围栏JSON兜底(t *testing.T) {
	net := &fakeNet{handle: func(plugin.NetRequest) (plugin.NetResponse, error) {
		return okResp(chatResp("```json\n{\"translations\":[\"你好\",\"世界\"]}\n```", "stop")), nil
	}}
	p := New(net)

	out, err := p.Translate(context.Background(), plugin.TranslateRequest{Texts: []string{"hello", "world"}})
	require.NoError(t, err)
	require.Equal(t, []string{"你好", "世界"}, out.Texts)
}

func TestTranslate_编号行兜底(t *testing.T) {
	net := &fakeNet{handle: func(plugin.NetRequest) (plugin.NetResponse, error) {
		return okResp(chatResp("[0] 你好\n[1] 世界", "stop")), nil
	}}
	p := New(net)

	out, err := p.Translate(context.Background(), plugin.TranslateRequest{Texts: []string{"hello", "world"}})
	require.NoError(t, err)
	require.Equal(t, []string{"你好", "世界"}, out.Texts)
}

func TestTranslate_length截断视为失败(t *testing.T) {
	net := &fakeNet{handle: func(plugin.NetRequest) (plugin.NetResponse, error) {
		return okResp(chatResp("未完", "length")), nil
	}}
	p := New(net)

	_, err := p.Translate(context.Background(), plugin.TranslateRequest{Texts: []string{"hello"}})
	require.Error(t, err)
	require.Contains(t, err.Error(), "不完整")
}

func TestTranslate_think残留视为失败(t *testing.T) {
	net := &fakeNet{handle: func(plugin.NetRequest) (plugin.NetResponse, error) {
		return okResp(chatResp("<think>thinking</think>你好", "stop")), nil
	}}
	p := New(net)

	out, err := p.Translate(context.Background(), plugin.TranslateRequest{Texts: []string{"hello"}})
	require.NoError(t, err)
	require.Equal(t, []string{"你好"}, out.Texts)
}

func TestTranslate_think标签残留视为失败(t *testing.T) {
	net := &fakeNet{handle: func(plugin.NetRequest) (plugin.NetResponse, error) {
		return okResp(chatResp("还有</think>标签", "stop")), nil
	}}
	p := New(net)

	_, err := p.Translate(context.Background(), plugin.TranslateRequest{Texts: []string{"hello"}})
	require.Error(t, err)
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

func TestSplitTextsByBudget(t *testing.T) {
	texts := []string{"a", strings.Repeat("字", 700), "b", "c"}
	groups := splitTextsByBudget(texts, 10, 700)
	require.Len(t, groups, 3)
	require.Equal(t, []string{"a"}, groups[0])
	require.Len(t, groups[1], 1)
	require.Equal(t, []string{"b", "c"}, groups[2])
}

func TestLangDisplayName(t *testing.T) {
	require.Equal(t, "简体中文", langDisplayName(""))
	require.Equal(t, "简体中文", langDisplayName("zh-CN"))
	require.Equal(t, "繁體中文", langDisplayName("zh-TW"))
	require.Equal(t, "English", langDisplayName("en"))
	require.Equal(t, "ja-JP", langDisplayName("ja-JP"))
	require.Equal(t, "xx", langDisplayName("xx"))
}

func TestMeta_与Manifest一致(t *testing.T) {
	p := New(nil)
	m := p.Meta()
	require.Equal(t, "bilibili-translate", m.ID)
	require.Equal(t, "0.0.1", m.Version)
	require.Equal(t, "0.1.8", m.SDKVersion)
	require.Equal(t, "1.4.9-dev.55", m.MinHostVersion)
	require.Contains(t, m.Permissions, plugin.PermissionTranslateText)
	require.Contains(t, m.Permissions, plugin.PermissionNetwork)
	require.Equal(t, []string{"index-translate.bilibili.com"}, m.Network.Hosts)

	providers := p.Providers()
	require.Len(t, providers, 1)
	require.Equal(t, "bilibili", providers[0].ID)
	require.Equal(t, "B 站翻译（FREE）", providers[0].Label)
}
