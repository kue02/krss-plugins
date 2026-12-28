package tailscale

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestProxy_HostProtoHeadersPassthrough(t *testing.T) {
	var got struct {
		host   string
		path   string
		custom string
		xproto string
		xhost  string
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.host = r.Host
		got.path = r.URL.Path
		got.custom = r.Header.Get("X-Custom")
		got.xproto = r.Header.Get("X-Forwarded-Proto")
		got.xhost = r.Header.Get("X-Forwarded-Host")
		w.Header().Set("Set-Cookie", "krss-session=abc123; Path=/; HttpOnly")
		_, _ = w.Write([]byte("ok"))
	}))
	defer upstream.Close()

	proxy, err := newProxy(upstream.URL)
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodGet, "/feed?x=1", nil)
	req.Host = "krss.ts.net"
	req.Header.Set("X-Custom", "hello")
	rec := httptest.NewRecorder()
	proxy.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "krss.ts.net", got.host, "原始 Host 必须保留")
	require.Equal(t, "/feed", got.path)
	require.Equal(t, "hello", got.custom)
	require.Equal(t, "https", got.xproto, "X-Forwarded-Proto 必须置 https")
	require.Equal(t, "krss.ts.net", got.xhost)
	require.Contains(t, rec.Header().Get("Set-Cookie"), "krss-session=abc123", "Set-Cookie 原样回传")
}

func TestProxy_SSEFlushedImmediately(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		_, _ = w.Write([]byte("event: hello\n\n"))
		flusher.Flush()
	}))
	defer upstream.Close()

	proxy, err := newProxy(upstream.URL)
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodGet, "/stream", nil)
	rec := httptest.NewRecorder()

	// 代理 handler 在另一个 goroutine 跑：SSE 不应缓冲到响应结束才吐出。
	done := make(chan struct{})
	go func() { proxy.ServeHTTP(rec, req); close(done) }()

	// 首块必须在短时间内到达（FlushInterval=-1 不缓冲）。
	require.Eventually(t, func() bool {
		return rec.Body.String() != ""
	}, 2*time.Second, 10*time.Millisecond)
	require.Contains(t, rec.Body.String(), "event: hello")
}

func TestProxy_UpgradeHeadersForwarded(t *testing.T) {
	var upgrade, conn string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrade = r.Header.Get("Upgrade")
		conn = r.Header.Get("Connection")
		w.WriteHeader(http.StatusSwitchingProtocols)
	}))
	defer upstream.Close()

	proxy, err := newProxy(upstream.URL)
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodGet, "/ws", nil)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	rec := httptest.NewRecorder()
	proxy.ServeHTTP(rec, req)

	require.Equal(t, "websocket", upgrade, "Upgrade 头必须透传到上游")
	require.Equal(t, "Upgrade", conn)
}

func TestProxy_InvalidUpstream(t *testing.T) {
	_, err := newProxy("://bad-url")
	require.Error(t, err)
}

func TestProxy_UpstreamUnreachable(t *testing.T) {
	proxy, err := newProxy("http://127.0.0.1:1")
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	proxy.ServeHTTP(rec, req)
	require.GreaterOrEqual(t, rec.Code, http.StatusBadGateway)
}
