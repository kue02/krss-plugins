package plugin

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// fakePlugin 假插件进程的行为：每个请求先睡 delay 再答。
type fakePlugin struct {
	// delay 每个请求（含 /ready、设置、动作直调）先睡多久再答；0 = 不睡。
	delay time.Duration
	// capDelay 能力派发（/capabilities/<key>）先睡多久再答；0 = 跟 delay 一样。
	capDelay time.Duration
	// streamOverLimit 动作直调改流式写「超过 96MiB 上限」的响应体。
	streamOverLimit bool
}

// startFakePlugin 起一个 Unix socket + http.Server 的假插件，返回 socket 路径。
// 只实现本文件用到的三条路由：/ready、RouteSettings、动作直调；其余 404。
func startFakePlugin(t *testing.T, p fakePlugin) string {
	t.Helper()
	// macOS 的 Unix socket 路径上限约 104 字节，用 /tmp 下的短目录。
	dir, err := os.MkdirTemp("/tmp", "krss-sock")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "p.sock")
	ln, err := net.Listen("unix", socket)
	require.NoError(t, err)

	invokePath := ActionPath("act", ActionModeInvoke)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		delay := p.delay
		if p.capDelay > 0 && strings.HasPrefix(r.URL.Path, "/capabilities/") {
			delay = p.capDelay
		}
		if delay > 0 {
			time.Sleep(delay)
		}
		switch r.URL.Path {
		case CapabilityPath(CapabilityKeySyncSource):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"payload":null}`))
		case CapabilityPath(PermissionFavoritesSync):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"payload":{}}`))
		case CapabilityPath(PermissionThemeWrite):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"payload":null}`))
		case "/ready":
			w.WriteHeader(http.StatusOK)
		case RouteSettings:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"values":{"k":"v"}}`))
		case invokePath:
			w.Header().Set("Content-Type", "application/json")
			if p.streamOverLimit {
				// 流式写 maxPluginResponseBytes + 1MiB（不整块分配，避免测试自己吃掉内存）。
				chunk := bytes.Repeat([]byte("a"), 1<<20)
				for written := 0; written <= maxPluginResponseBytes; written += len(chunk) {
					if _, err := w.Write(chunk); err != nil {
						return
					}
				}
				return
			}
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	srv := &http.Server{Handler: handler}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return socket
}

// TestInvokeAction_UsesLongBudget 动作直调走长预算：插件 300ms 才答，快预算只有 80ms，
// 直调照样成功；同一个 client 的就绪探针与设置读写仍走快预算（插件卡死要能快速判出来）。
func TestInvokeAction_UsesLongBudget(t *testing.T) {
	socket := startFakePlugin(t, fakePlugin{delay: 300 * time.Millisecond})
	client := newRemoteClient(socket, "tok", 80*time.Millisecond, 5*time.Second)
	defer client.Close()

	result, err := client.invokeAction(context.Background(), "act", InvokeRequest{})
	require.NoError(t, err, "动作直调必须走长预算：插件 300ms 才答，快预算 80ms 不该把它掐掉")
	require.Equal(t, InvokeResult{}, result)

	err = client.Ready(context.Background())
	require.ErrorIs(t, err, ErrTransport, "就绪探针必须仍走快预算")

	_, err = client.GetSettings(context.Background())
	require.ErrorIs(t, err, ErrTransport, "设置读写必须仍走快预算")
}

// TestInvokeAction_StillBounded 长预算不是「全局无超时」：直调预算给 80ms、插件 300ms 才答，
// 直调照样判超时，不会无限等下去。
func TestInvokeAction_StillBounded(t *testing.T) {
	socket := startFakePlugin(t, fakePlugin{delay: 300 * time.Millisecond})
	client := newRemoteClient(socket, "tok", 5*time.Second, 80*time.Millisecond)
	defer client.Close()

	_, err := client.invokeAction(context.Background(), "act", InvokeRequest{})
	require.ErrorIs(t, err, ErrTransport, "动作直调仍然必须有界：预算到了就判超时")
}

// TestProductionBudgets 生产构造出来的两档预算：快 15s / 直调 5 分钟，且共用同一个 Transport
// （连接复用与 Close 行为不变）。
func TestProductionBudgets(t *testing.T) {
	require.Equal(t, 15*time.Second, remoteRequestTimeout)
	require.Equal(t, 5*time.Minute, remoteActionInvokeTimeout)

	client := NewRemoteClient(filepath.Join(t.TempDir(), "krss-not-listening.sock"), "tok")
	defer client.Close()
	require.Equal(t, remoteRequestTimeout, client.http.Timeout)
	require.Equal(t, remoteActionInvokeTimeout, client.httpInvoke.Timeout)
	require.Same(t, client.http.Transport, client.httpInvoke.Transport, "两个 client 必须共用同一个 Transport")
}

// TestInvokeAction_OverLimitStillErrors 动作直调放成长预算之后，96MiB 响应上限仍然报错，
// 且不返回被截断的半截结果（readLimited「超限即错」的语义不变）。
func TestInvokeAction_OverLimitStillErrors(t *testing.T) {
	socket := startFakePlugin(t, fakePlugin{streamOverLimit: true})
	client := NewRemoteClient(socket, "tok")
	defer client.Close()

	result, err := client.invokeAction(context.Background(), "act", InvokeRequest{})
	require.Error(t, err)
	require.ErrorIs(t, err, errResponseTooLarge)
	require.Contains(t, err.Error(), "响应超过上限")
	require.Equal(t, InvokeResult{}, result, "超限时不能把截断后的半截数据当成功结果")
}

// TestDispatchCapability_SyncSourceUsesLongBudget sync.source 能力派发走 5 分钟长预算，
// 其它能力仍走 15s 快预算（与动作直调同一档，插件卡死仍要能快速判出别的 RPC）。
func TestDispatchCapability_SyncSourceUsesLongBudget(t *testing.T) {
	socket := startFakePlugin(t, fakePlugin{delay: 20 * time.Millisecond, capDelay: 300 * time.Millisecond})
	client := newRemoteClient(socket, "tok", 80*time.Millisecond, 5*time.Second)
	defer client.Close()
	p := &remotePlugin{client: client}

	_, err := p.DispatchCapability(context.Background(), CapabilityRequest{Key: CapabilityKeySyncSource, Payload: []byte(`{"op":"pull"}`)})
	require.NoError(t, err, "sync.source 必须走长预算：快速预算 80ms 不该把它掐掉")

	_, err = p.DispatchCapability(context.Background(), CapabilityRequest{Key: PermissionThemeWrite})
	require.ErrorIs(t, err, ErrTransport, "非 sync.source 能力必须仍走快预算")
}

// TestFavoriteCapability_UsesLongBudget 收藏来源能力（favorites.sync）同样走长预算：
// 一页 100 个仓库补最新 release 可能超过快预算 15s；插件 300ms 才答、快预算 80ms 仍应成功。
func TestFavoriteCapability_UsesLongBudget(t *testing.T) {
	socket := startFakePlugin(t, fakePlugin{delay: 20 * time.Millisecond, capDelay: 300 * time.Millisecond})
	client := newRemoteClient(socket, "tok", 80*time.Millisecond, 5*time.Second)
	defer client.Close()
	p := &remotePlugin{client: client}

	_, err := p.PullFavorites(context.Background(), FavoritePullRequest{SourceID: "stars"})
	require.NoError(t, err, "favorites.sync 必须走长预算：快速预算 80ms 不该把批量补全掐掉")
}
