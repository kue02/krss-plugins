package sdk

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/plugin"
)

// raPlugin 实现 RemoteAccessProvider 的测试插件（其余能力继承 uiTestPlugin）。
type raPlugin struct{ uiTestPlugin }

func (raPlugin) ID() string { return "ra" }

func (raPlugin) RemoteAccess(_ context.Context) plugin.RemoteAccessStatus {
	return plugin.RemoteAccessStatus{
		State:   plugin.RemoteAccessStateRunning,
		Message: "隧道已运行",
		Endpoints: []plugin.RemoteAccessEndpoint{{
			Label: "临时隧道", URL: "https://demo.trycloudflare.com", Kind: plugin.RemoteAccessKindPublic,
		}},
	}
}

func raGet(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("X-Krss-Plugin-Token", capTestToken)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRemoteAccess_Meta与状态路由(t *testing.T) {
	h := newCapHandler(t, raPlugin{})

	// /meta 自报 remote-access 能力与 remoteAccess 标志。
	metaRec := raGet(t, h, "/meta")
	require.Equal(t, http.StatusOK, metaRec.Code)
	var meta struct {
		Capabilities []string `json:"capabilities"`
		RemoteAccess bool     `json:"remoteAccess"`
	}
	require.NoError(t, json.Unmarshal(metaRec.Body.Bytes(), &meta))
	require.Contains(t, meta.Capabilities, "remote-access")
	require.True(t, meta.RemoteAccess)

	// /remote-access 返回插件状态快照。
	rec := raGet(t, h, "/remote-access")
	require.Equal(t, http.StatusOK, rec.Code)
	var st plugin.RemoteAccessStatus
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &st))
	require.Equal(t, plugin.RemoteAccessStateRunning, st.State)
	require.Equal(t, "隧道已运行", st.Message)
	require.Len(t, st.Endpoints, 1)
	require.Equal(t, "https://demo.trycloudflare.com", st.Endpoints[0].URL)
}

func TestRemoteAccess_未实现返回404且meta不声明(t *testing.T) {
	h := newCapHandler(t, uiTestPlugin{})

	rec := raGet(t, h, "/remote-access")
	require.Equal(t, http.StatusNotFound, rec.Code)

	metaRec := raGet(t, h, "/meta")
	var meta struct {
		Capabilities []string `json:"capabilities"`
		RemoteAccess bool     `json:"remoteAccess"`
	}
	require.NoError(t, json.Unmarshal(metaRec.Body.Bytes(), &meta))
	require.NotContains(t, meta.Capabilities, "remote-access")
	require.False(t, meta.RemoteAccess)
}

func TestRemoteAccess_非GET方法405(t *testing.T) {
	h := newCapHandler(t, raPlugin{})
	req := httptest.NewRequest(http.MethodPost, "/remote-access", nil)
	req.Header.Set("X-Krss-Plugin-Token", capTestToken)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusMethodNotAllowed, rec.Code)
}

// 外部插件适配器走 socket 往返：RemoteClient.Plugin 拿到的 remotePlugin 实现 RemoteAccessProvider。
func TestRemoteAccess_外部适配器往返(t *testing.T) {
	dir, err := os.MkdirTemp("", "ra")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "p.sock")
	ln, err := net.Listen("unix", sock)
	require.NoError(t, err)
	srv := &server{plugin: raPlugin{}, token: capTestToken, store: newFileSettings(sock)}
	httpSrv := &http.Server{Handler: auth(capTestToken, srv.routes())}
	go func() { _ = httpSrv.Serve(ln) }()
	defer func() { _ = httpSrv.Close() }()

	client := plugin.NewRemoteClient(sock, capTestToken)
	p, err := client.Plugin(context.Background())
	require.NoError(t, err)
	provider, ok := p.(plugin.RemoteAccessProvider)
	require.True(t, ok, "remotePlugin 必须实现 RemoteAccessProvider")
	st := provider.RemoteAccess(context.Background())
	require.Equal(t, plugin.RemoteAccessStateRunning, st.State)
	require.Len(t, st.Endpoints, 1)
}