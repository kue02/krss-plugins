package plugin

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestRemoteClient_DeliverLifecycleToleratesLegacy404 旧版 SDK 没有 /lifecycle 端点（404）：
// 宿主派发生命周期钩子时应视为「插件未实现」而成功，不刷 warning；其他错误仍照常返回。
func TestRemoteClient_DeliverLifecycleToleratesLegacy404(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "krss-lifecycle")
	require.NoError(t, err)
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "p.sock")
	ln, err := net.Listen("unix", socket)
	require.NoError(t, err)

	status := http.StatusNotFound
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != RouteLifecycle {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
	})}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	client := NewRemoteClient(socket, "tok")
	defer client.Close()
	p := &remotePlugin{client: client}
	ev := LifecycleEvent{Event: LifecycleEventEnable, PluginID: "demo", ToVersion: "1.0.0"}

	// 404（旧 SDK 没这个路由）：静默视为 no-op。
	require.NoError(t, p.HandleLifecycle(context.Background(), ev))

	// 其他非 2xx：照常报错，由宿主记 warning。
	status = http.StatusInternalServerError
	err = p.HandleLifecycle(context.Background(), ev)
	require.Error(t, err)
	require.Contains(t, err.Error(), "boom")
}
