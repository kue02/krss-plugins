package plugin

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/model"
)

// TestRemotePlugin_NoCapabilityIsZeroValued 适配器未自报能力时直接返回零值，不发 RPC（client 为 nil 也不 panic）。
func TestRemotePlugin_NoCapabilityIsZeroValued(t *testing.T) {
	p := &remotePlugin{}
	require.False(t, p.MatchReadability(context.Background(), &url.URL{Host: "mp.weixin.qq.com"}))
	require.False(t, p.MatchOriginalSite(context.Background(), &url.URL{Host: "mp.weixin.qq.com"}))
	icon, err := p.FeedIcon(context.Background(), model.Feed{})
	require.NoError(t, err)
	require.Equal(t, "", icon)
	html, err := p.ExtractReadable(context.Background(), nil, []byte("x"))
	require.NoError(t, err)
	require.Equal(t, "", html)
	rendered, err := p.RenderOriginalSite(context.Background(), nil, []byte("x"))
	require.NoError(t, err)
	require.Equal(t, "", rendered)
}

// TestRemotePlugin_MatchPropagatesContext 证明 MatchReadability / MatchOriginalSite 把调用方 ctx 透传到 RPC。
//
// 服务端故意慢响应（600ms 后才回 {"match":true}）：调用方用 100ms 超时的 ctx，
//   - 若 ctx 透传，客户端在 ~100ms 就放弃、返回 false；http.NewRequestWithContext 会随 ctx 取消而中止请求；
//   - 若实现仍用 context.Background 兜底，客户端会一直等到服务端 600ms 回包并返回 true。
//
// 断言 false + 耗时 < 400ms，两者同时成立才能证明 ctx 真的到了 RPC 层。
func TestRemotePlugin_MatchPropagatesContext(t *testing.T) {
	cases := []struct {
		name string
		path string
		call func(context.Context, *remotePlugin) bool
	}{
		{"readability", "/readability/match", func(ctx context.Context, p *remotePlugin) bool {
			return p.MatchReadability(ctx, &url.URL{Host: "mp.weixin.qq.com"})
		}},
		{"original-site", "/original-site/match", func(ctx context.Context, p *remotePlugin) bool {
			return p.MatchOriginalSite(ctx, &url.URL{Host: "mp.weixin.qq.com"})
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// macOS 的 Unix socket 路径上限约 104 字节，t.TempDir() 带着超长测试名会 bind 失败，
			// 这里用 /tmp 下的短目录。
			dir, err := os.MkdirTemp("/tmp", "krss-sock")
			require.NoError(t, err)
			defer os.RemoveAll(dir)
			socket := filepath.Join(dir, "p.sock")
			ln, err := net.Listen("unix", socket)
			require.NoError(t, err)

			entered := make(chan struct{}, 1)
			mux := http.NewServeMux()
			mux.HandleFunc(tc.path, func(w http.ResponseWriter, r *http.Request) {
				select {
				case entered <- struct{}{}:
				default:
				}
				time.Sleep(600 * time.Millisecond)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"match":true}`))
			})
			srv := &http.Server{Handler: mux}
			go func() { _ = srv.Serve(ln) }()
			defer srv.Close()

			client := NewRemoteClient(socket, "tok")
			defer client.Close()
			p := &remotePlugin{
				client: client,
				caps:   map[string]bool{"readability": true, "original-site": true},
			}

			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			start := time.Now()
			match := tc.call(ctx, p)
			elapsed := time.Since(start)

			require.False(t, match, "ctx 到期后命中判定应回退 false，而不是等慢响应回 true")
			require.Less(t, elapsed, 400*time.Millisecond, "应在 ctx 到期后立即返回；若等满 600ms 说明 ctx 没有透传到 RPC")

			select {
			case <-entered:
			case <-time.After(time.Second):
				t.Fatal("RPC 请求未到达服务端，测试无效")
			}
		})
	}
}
