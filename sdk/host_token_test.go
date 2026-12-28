package sdk_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk"
	"github.com/kue02/krss/sdk/plugin"
)

// TestSDKToHost_EveryRequestCarriesPluginToken 插件 → 宿主的**每个**出站请求都带
// X-Krss-Plugin-Token：数据通道（sdk/data.go 的 do()）四个方法与宿主代抓（sdk/host.go 的 Net()）。
//
// backend/cmd/plugins/vscode-theme-store/main_test.go 的假宿主按「带不带令牌」区分 SDK 请求与
// 本机端口探针（dc6206cf）：漏一处令牌，那次调用就被当成探针静默放过去，「插件打错路径」就检不出来了。
func TestSDKToHost_EveryRequestCarriesPluginToken(t *testing.T) {
	const token = "spawn-token-1"
	type seenRequest struct {
		method string
		path   string
		token  string
	}
	var mu sync.Mutex
	var seen []seenRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, seenRequest{method: r.Method, path: r.URL.Path, token: r.Header.Get("X-Krss-Plugin-Token")})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && r.URL.Path == "/api/plugins/annotate/data/annotations" {
			_ = json.NewEncoder(w).Encode(map[string]any{"values": map[string]string{}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"key": "k", "value": "v"})
	}))
	defer server.Close()

	t.Setenv("KRSS_PLUGIN_API", server.URL)
	t.Setenv("KRSS_PLUGIN_TOKEN", token)
	t.Setenv("KRSS_PLUGIN_ID", "annotate")

	data := sdk.NewData()
	host := sdk.NewHost()
	require.True(t, data.Usable())
	require.True(t, host.Usable())
	ctx := context.Background()

	cases := []struct {
		name   string
		method string
		path   string
		call   func()
	}{
		{"Data.Put", http.MethodPut, "/api/plugins/annotate/data/annotations/k1", func() {
			_ = data.Put(ctx, "annotations", "k1", "v")
		}},
		{"Data.Get", http.MethodGet, "/api/plugins/annotate/data/annotations/k1", func() {
			_, _, _ = data.Get(ctx, "annotations", "k1")
		}},
		{"Data.List", http.MethodGet, "/api/plugins/annotate/data/annotations", func() {
			_, _ = data.List(ctx, "annotations", "")
		}},
		{"Data.Delete", http.MethodDelete, "/api/plugins/annotate/data/annotations/k1", func() {
			_ = data.Delete(ctx, "annotations", "k1")
		}},
		{"Host.Net", http.MethodPost, "/api/plugins/annotate/net", func() {
			_, _ = host.Net(ctx, plugin.NetRequest{URL: "https://example.com", Method: http.MethodGet})
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mu.Lock()
			before := len(seen)
			mu.Unlock()

			tc.call()

			mu.Lock()
			defer mu.Unlock()
			require.Len(t, seen, before+1, "这次调用应当恰好发出一个请求")
			got := seen[before]
			require.Equal(t, tc.method, got.method)
			require.Equal(t, tc.path, got.path)
			require.Equal(t, token, got.token, "出站请求必须带 X-Krss-Plugin-Token")
		})
	}

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, seen, len(cases), "每个方法恰好一个请求，没有多余的发包")
	for _, got := range seen {
		require.NotEmpty(t, got.token, "任何一个出站请求都不能漏令牌：%s %s", got.method, got.path)
	}
}
