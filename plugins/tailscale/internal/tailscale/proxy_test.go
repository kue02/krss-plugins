package tailscale

import (
	"bufio"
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
	// 上游写完首块并 flush 后挂住连接：首块必须在 handler 结束前就经代理到达客户端，
	// 以此验证 FlushInterval=-1 不缓冲；用真实 server/client，避免与响应记录器并发读写。
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		_, _ = w.Write([]byte("event: hello\n\n"))
		flusher.Flush()
		<-release
	}))
	defer upstream.Close()

	proxy, err := newProxy(upstream.URL)
	require.NoError(t, err)
	proxyServer := httptest.NewServer(proxy)
	defer proxyServer.Close()

	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(proxyServer.URL + "/stream")
	require.NoError(t, err)
	defer resp.Body.Close()

	reader := bufio.NewReader(resp.Body)
	line, err := reader.ReadString('\n')
	require.NoError(t, err)
	require.Contains(t, line, "event: hello")
	close(release)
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
