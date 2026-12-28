package deepl_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/kue02/krss-plugins/plugins/deepl/internal/deepl"
	"github.com/kue02/krss/sdk/model"
	"github.com/kue02/krss/sdk/plugin"
	"github.com/stretchr/testify/require"
)

type fakeStore struct {
	mu     sync.Mutex
	values map[string]string
}

func (s *fakeStore) Get(_ context.Context, key string) (*model.Setting, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.values[key]
	if !ok {
		return nil, nil
	}
	return &model.Setting{Key: key, Value: value}, nil
}

func (s *fakeStore) Set(_ context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.values == nil {
		s.values = map[string]string{}
	}
	s.values[key] = value
	return nil
}

func (s *fakeStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.values, key)
	return nil
}

func newStore(apiKey, plan string) *fakeStore {
	return &fakeStore{values: map[string]string{
		"plugin.deepl.api_key": apiKey,
		"plugin.deepl.plan":    plan,
	}}
}

type capturedRequest struct {
	path   string
	auth   string
	text   []string
	target string
	source string
}

func fakeDeepL(t *testing.T, status int, body string) (*httptest.Server, *[]capturedRequest) {
	t.Helper()
	var mu sync.Mutex
	var calls []capturedRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Text       []string `json:"text"`
			TargetLang string   `json:"target_lang"`
			SourceLang string   `json:"source_lang"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		mu.Lock()
		calls = append(calls, capturedRequest{
			path: r.URL.Path, auth: r.Header.Get("Authorization"),
			text: payload.Text, target: payload.TargetLang, source: payload.SourceLang,
		})
		mu.Unlock()
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func TestTranslate_RequestBodyAndResult(t *testing.T) {
	srv, calls := fakeDeepL(t, http.StatusOK, `{"translations":[{"detected_source_language":"EN","text":"你好"},{"detected_source_language":"EN","text":"世界"}]}`)
	deepl.Configure(srv.Client(), newStore("key-123", "free"))
	deepl.SetAPIEndpoints(srv.URL+"/v2/translate", "")
	t.Cleanup(func() { deepl.SetAPIEndpoints("", "") })

	invoker := plugin.NewCapabilityHost
	_ = invoker
	// 通过能力派发调用 translate.text（与宿主经 RPC 调用的形态一致）。
	host := capabilityHost(t)
	raw, err := json.Marshal(plugin.TranslateRequest{ProviderID: "deepl", Texts: []string{"Hello", " ", "World"}, TargetLang: "zh-CN"})
	require.NoError(t, err)
	result, err := host.Dispatch(context.Background(), plugin.CapabilityRequest{Key: plugin.PermissionTranslateText, Payload: raw})
	require.NoError(t, err)
	var out plugin.TranslateResponse
	require.NoError(t, json.Unmarshal(result.Payload, &out))
	require.Equal(t, []string{"你好", "", "世界"}, out.Texts, "空行保留在原位置")

	require.Len(t, *calls, 1)
	require.Equal(t, "DeepL-Auth-Key key-123", (*calls)[0].auth)
	require.Equal(t, []string{"Hello", "World"}, (*calls)[0].text, "空文本不送给 DeepL")
	require.Equal(t, "ZH-HANS", (*calls)[0].target)
	require.Equal(t, "/v2/translate", (*calls)[0].path)
}

func TestTranslate_ProPlanUsesProEndpointAndChunks(t *testing.T) {
	var mu sync.Mutex
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Text []string `json:"text"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		mu.Lock()
		calls++
		mu.Unlock()
		translations := make([]map[string]string, len(payload.Text))
		for i, text := range payload.Text {
			translations[i] = map[string]string{"text": "T:" + text}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"translations": translations})
	}))
	defer srv.Close()
	deepl.Configure(srv.Client(), newStore("pro-key", "pro"))
	deepl.SetAPIEndpoints("", srv.URL+"/v2/translate")
	t.Cleanup(func() { deepl.SetAPIEndpoints("", "") })

	texts := make([]string, 0, 51)
	for i := 0; i < 51; i++ {
		texts = append(texts, "line")
	}
	out, err := deepl.Translate(context.Background(), plugin.TranslateRequest{Texts: texts, TargetLang: "en", SourceLang: "zh-CN"})
	require.NoError(t, err)
	require.Len(t, out.Texts, 51)
	require.Equal(t, "T:line", out.Texts[50])
	require.Equal(t, 2, calls, "51 条按 50 条上限拆成两次请求")
}

func TestTranslate_LanguageCodeMapping(t *testing.T) {
	srv, calls := fakeDeepL(t, http.StatusOK, `{"translations":[{"text":"ok"}]}`)
	deepl.Configure(srv.Client(), newStore("key", "free"))
	deepl.SetAPIEndpoints(srv.URL+"/v2/translate", "")
	t.Cleanup(func() { deepl.SetAPIEndpoints("", "") })

	cases := []struct {
		target, source         string
		wantTarget, wantSource string
	}{
		{"zh-CN", "", "ZH-HANS", ""},
		{"zh-TW", "en-GB", "ZH-HANT", "EN"},
		{"en-GB", "zh-CN", "EN-GB", "ZH"},
		{"en-US", "en", "EN-US", "EN"},
		{"pt-BR", "pt-PT", "PT-BR", "PT"},
		{"pt-PT", "", "PT-PT", ""},
		{"pt", "pt", "PT-BR", "PT"},
		{"no", "nb", "NB", "NB"},
		{"ja", "fr", "JA", "FR"},
	}
	for _, tc := range cases {
		_, err := deepl.Translate(context.Background(), plugin.TranslateRequest{
			Texts: []string{"hello"}, TargetLang: tc.target, SourceLang: tc.source,
		})
		require.NoError(t, err, "target=%s source=%s", tc.target, tc.source)
		got := (*calls)[len(*calls)-1]
		require.Equal(t, tc.wantTarget, got.target, "target %s", tc.target)
		require.Equal(t, tc.wantSource, got.source, "source %s", tc.source)
	}
}

func TestTranslate_Errors(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   string
	}{
		{http.StatusForbidden, `{"message":"Forbidden"}`, "API Key 无效或无权限"},
		{456, `{"message":"Quota exceeded"}`, "配额已用尽"},
		{http.StatusTooManyRequests, `{}`, "请求过于频繁"},
		{http.StatusBadGateway, `bad gateway`, "HTTP 502"},
	}
	for _, tc := range cases {
		srv, _ := fakeDeepL(t, tc.status, tc.body)
		deepl.Configure(srv.Client(), newStore("key", "free"))
		deepl.SetAPIEndpoints(srv.URL+"/v2/translate", "")
		_, err := deepl.Translate(context.Background(), plugin.TranslateRequest{Texts: []string{"hello"}, TargetLang: "zh-CN"})
		require.Error(t, err)
		require.Contains(t, err.Error(), tc.want, "HTTP %d 的错误要能看懂", tc.status)
	}
	deepl.SetAPIEndpoints("", "")
}

func TestTranslate_RequiresAPIKey(t *testing.T) {
	deepl.Configure(http.DefaultClient, newStore("", "free"))
	_, err := deepl.Translate(context.Background(), plugin.TranslateRequest{Texts: []string{"hello"}, TargetLang: "zh-CN"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "未配置")
}

func TestProvidersAndCapabilities(t *testing.T) {
	p := deepl.New()
	prov, ok := p.(plugin.ProviderProvider)
	require.True(t, ok)
	descs := prov.Providers()
	require.Len(t, descs, 1)
	require.Equal(t, plugin.ProviderKindTranslate, descs[0].Kind)
	require.Equal(t, "deepl", descs[0].ID)

	host := capabilityHost(t)
	require.Equal(t, []string{plugin.PermissionTranslateText}, host.Keys())
}

func TestTestAction(t *testing.T) {
	srv, _ := fakeDeepL(t, http.StatusOK, `{"translations":[{"text":"你好，世界！"}]}`)
	deepl.Configure(srv.Client(), newStore("key", "free"))
	deepl.SetAPIEndpoints(srv.URL+"/v2/translate", "")
	defer deepl.SetAPIEndpoints("", "")

	action := deepl.New().Actions()[0]
	require.Equal(t, "translate.test", action.ID())
	inv, ok := action.(plugin.Invoker)
	require.True(t, ok)
	res, err := inv.Invoke(context.Background(), plugin.InvokeRequest{Params: map[string]any{"text": "Hello, world!"}})
	require.NoError(t, err)
	require.Equal(t, "inline", res.Kind)
	require.Contains(t, res.Message, "你好，世界！")
}

func capabilityHost(t *testing.T) *plugin.CapabilityHost {
	t.Helper()
	host, err := plugin.NewCapabilityHost(context.Background(), deepl.New(), "deepl")
	require.NoError(t, err)
	return host
}
