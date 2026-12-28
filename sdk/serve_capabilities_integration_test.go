package sdk

import (
	"context"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/model"
	"github.com/kue02/krss/sdk/plugin"
)

// TestServe_ExternalRoundTrip 走完整链路：SDK 起 Unix socket 服务 → RemoteClient 连上去 →
// 通过远端适配器调用 FeedIcon / MatchReadability / ExtractReadable / MatchOriginalSite / RenderOriginalSite。
// 证明外部插件实现这些扩展点后，宿主侧（remotePlugin）能像内置插件一样拿到结果。
func TestServe_ExternalRoundTrip(t *testing.T) {
	dir := t.TempDir()
	socket := filepath.Join(dir, "plugin.sock")
	const token = "roundtrip-token"

	t.Setenv("KRSS_PLUGIN_SOCKET", socket)
	t.Setenv("KRSS_PLUGIN_TOKEN", token)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error, 1)
	go func() { errCh <- Serve(ctx, realCapPlugin{}) }()

	client := plugin.NewRemoteClient(socket, token)
	require.Eventually(t, func() bool {
		return client.Ready(context.Background()) == nil
	}, 3*time.Second, 20*time.Millisecond, "插件 socket 应就绪")

	pl, err := client.Plugin(context.Background())
	require.NoError(t, err)

	iconProvider, ok := pl.(plugin.FeedIconProvider)
	require.True(t, ok)
	icon, err := iconProvider.FeedIcon(context.Background(), model.Feed{URL: "https://github.com/u.atom"})
	require.NoError(t, err)
	require.Equal(t, "https://avatars.githubusercontent.com/u/1?s=120", icon)

	extractor, ok := pl.(plugin.ReadabilityExtractor)
	require.True(t, ok)
	require.True(t, extractor.MatchReadability(context.Background(), &url.URL{Scheme: "https", Host: "mp.weixin.qq.com"}))
	require.False(t, extractor.MatchReadability(context.Background(), &url.URL{Scheme: "https", Host: "example.com"}))
	html, err := extractor.ExtractReadable(context.Background(), &url.URL{Host: "mp.weixin.qq.com"}, []byte("hello"))
	require.NoError(t, err)
	require.Contains(t, html, "hello")

	renderer, ok := pl.(plugin.OriginalSiteRenderer)
	require.True(t, ok)
	require.True(t, renderer.MatchOriginalSite(context.Background(), &url.URL{Scheme: "https", Host: "mp.weixin.qq.com"}))
	doc, err := renderer.RenderOriginalSite(context.Background(), &url.URL{Host: "mp.weixin.qq.com"}, []byte("world"))
	require.NoError(t, err)
	require.Contains(t, doc, "world")

	cancel()
	select {
	case <-errCh:
	case <-time.After(3 * time.Second):
		t.Fatal("Serve 未在取消后退出")
	}
}
