package plugin

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/model"
)

// seenRequest 假插件服务器收到的一次请求（只留断言要用的三样）。
type seenRequest struct {
	method string
	path   string
	token  string
}

// TestRemoteClient_EveryRequestCarriesPluginToken 宿主 → 插件的**每个**出站请求都带
// X-Krss-Plugin-Token：do()（remote.go）与 UIAsset()（自己发的那次 GET）两条发包路径都要覆盖。
//
// 这条不变量被两处依赖：插件侧服务端按令牌认人（漏一处，这次 RPC 就成了陌生人的请求），
// 测试侧的假宿主也按「带不带令牌」区分 SDK 请求与本机端口探针（dc6206cf）。
// 这里把 RemoteClient / remotePlugin 的每个出站方法都打一遍假插件服务器，逐个断言令牌，
// 顺带钉住每个方法打的路由没跑偏。
func TestRemoteClient_EveryRequestCarriesPluginToken(t *testing.T) {
	// macOS 的 Unix socket 路径上限约 104 字节，用 /tmp 下的短目录。
	dir, err := os.MkdirTemp("/tmp", "krss-sock")
	require.NoError(t, err)
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "p.sock")
	ln, err := net.Listen("unix", socket)
	require.NoError(t, err)

	var mu sync.Mutex
	var seen []seenRequest
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, seenRequest{method: r.Method, path: r.URL.Path, token: r.Header.Get("X-Krss-Plugin-Token")})
		mu.Unlock()
		switch {
		case r.URL.Path == RouteMeta:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"fake"}`))
		case strings.HasPrefix(r.URL.Path, RouteUI):
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html></html>"))
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{}`))
		}
	})
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	const token = "spawn-token-1"
	client := NewRemoteClient(socket, token)
	defer client.Close()
	remote := &remotePlugin{
		client: client,
		caps:   map[string]bool{"feed-icon": true, "readability": true, "original-site": true},
	}
	ctx := context.Background()
	page := &url.URL{Scheme: "https", Host: "example.com"}

	cases := []struct {
		name   string
		method string
		path   string
		call   func()
	}{
		{"Ready", http.MethodGet, RouteReady, func() { _ = client.Ready(ctx) }},
		{"Plugin", http.MethodGet, RouteMeta, func() { _, _ = client.Plugin(ctx) }},
		{"UIAsset", http.MethodGet, UIAssetPath("index.html"), func() { _, _ = client.UIAsset(ctx, "index.html") }},
		{"GetSettings", http.MethodGet, RouteSettings, func() { _, _ = client.GetSettings(ctx) }},
		{"PutSettings", http.MethodPut, RouteSettings, func() {
			_, _ = client.PutSettings(ctx, map[string]string{"k": "v"})
		}},
		{"TestAction", http.MethodPost, ActionPath("act", ActionModeTest), func() { _ = client.TestAction(ctx, "act") }},
		{"executeAction", http.MethodPost, ActionPath("act", ActionModeExecute), func() {
			_ = client.executeAction(ctx, "act", ActionRequest{})
		}},
		{"invokeAction", http.MethodPost, ActionPath("act", ActionModeInvoke), func() {
			_, _ = client.invokeAction(ctx, "act", InvokeRequest{})
		}},
		{"processEntry", http.MethodPost, EntryProcessorPath("ep"), func() {
			_, _ = client.processEntry(ctx, "ep", model.Feed{}, model.Entry{})
		}},
		{"classify", http.MethodPost, FetchClassifierPath("fc"), func() {
			_ = client.classify(ctx, "fc", model.Feed{}, 500, nil, nil)
		}},
		{"decorate", http.MethodPost, RouteDecorate, func() { _, _ = client.decorate(ctx, DecorateRequest{}) }},
		{"capability", http.MethodPost, CapabilityPath("key"), func() {
			_, _ = client.capability(ctx, "key", CapabilityRequest{Key: "key"})
		}},
		{"FeedIcon", http.MethodPost, RouteFeedIcon, func() { _, _ = remote.FeedIcon(ctx, model.Feed{}) }},
		{"MatchReadability", http.MethodPost, RouteReadabilityMatch, func() { _ = remote.MatchReadability(ctx, page) }},
		{"ExtractReadable", http.MethodPost, RouteReadabilityExtract, func() {
			_, _ = remote.ExtractReadable(ctx, page, []byte("x"))
		}},
		{"MatchOriginalSite", http.MethodPost, RouteOriginalSiteMatch, func() { _ = remote.MatchOriginalSite(ctx, page) }},
		{"RenderOriginalSite", http.MethodPost, RouteOriginalSiteRender, func() {
			_, _ = remote.RenderOriginalSite(ctx, page, []byte("x"))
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
