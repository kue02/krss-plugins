package miniflux_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/kue02/krss/sdk/plugin"

	"github.com/stretchr/testify/require"
)

// ---- 图标测试夹具与辅助 ----

type iconFixture struct {
	iconID     int64
	ext        string
	iconBytes  []byte
	iconStatus int
	iconCalls  int
}

func iconHandler(fx *iconFixture) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/categories":
			w.Write([]byte(`[{"id":2,"title":"News"}]`))
		case "/v1/feeds":
			w.Write([]byte(`[` + feedJSON(1, fx.iconID, fx.ext) + `]`))
		case "/v1/feeds/1/icon":
			fx.iconCalls++
			status := fx.iconStatus
			if status == 0 {
				status = http.StatusOK
			}
			if status != http.StatusOK {
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"error_message":"boom"}`))
				return
			}
			w.Write([]byte(iconBody(fx.iconBytes)))
		case "/v1/entries":
			w.Write([]byte(entriesResponse(unreadEntry(1))))
		}
	}
}

// feedJSON 拼一条带图标引用的订阅；iconID<=0 时 icon 为 null。
func feedJSON(id, iconID int64, ext string) string {
	icon := "null"
	if iconID > 0 {
		icon = `{"feed_id":` + itoa(id) + `,"icon_id":` + itoa(iconID) + `,"external_icon_id":` + jsonStr(ext) + `}`
	}
	return `{"id":` + itoa(id) + `,"feed_url":"https://example.org/feed.xml","site_url":"https://example.org/","title":"Example","category":{"id":2,"title":"News"},"icon":` + icon + `}`
}

func iconBody(b []byte) string {
	return `{"id":1,"mime_type":"image/png","data":"image/png;base64,` + base64.StdEncoding.EncodeToString(b) + `"}`
}

func iconHashOf(b []byte) string {
	sum := sha256.Sum256(b)
	return fmt.Sprintf("%x", sum[:8])
}

func readCachedMeta(t *testing.T, d *fakeData, key string) (sig, hash string) {
	t.Helper()
	v, ok, err := d.Get(context.Background(), "feed-icons", key)
	require.NoError(t, err)
	if !ok {
		return "", ""
	}
	var m struct {
		Sig  string `json:"sig"`
		Hash string `json:"hash"`
	}
	require.NoError(t, json.Unmarshal([]byte(v), &m))
	return m.Sig, m.Hash
}

// TestIcon_FirstRoundFetchAndCache 首次：拉图标、带 IconData/MIME/Hash，并写缓存元数据；条目正常返回。
func TestIcon_FirstRoundFetchAndCache(t *testing.T) {
	b1 := []byte("icon-bytes-v1")
	fx := &iconFixture{iconID: 1, ext: "ext-a", iconBytes: b1}
	p, _, d := newHarnessData(t, iconHandler(fx))

	res, err := p.Pull(context.Background(), "")
	require.NoError(t, err)
	require.Len(t, res.Feeds, 1)
	require.Len(t, res.Entries, 1, "图标拉取不应阻断条目返回")

	feed := res.Feeds[0]
	require.Equal(t, iconHashOf(b1), feed.IconHash)
	require.Equal(t, "image/png", feed.IconMimeType)
	require.Equal(t, base64.StdEncoding.EncodeToString(b1), feed.IconData)
	require.Equal(t, 1, fx.iconCalls)

	sig, h := readCachedMeta(t, d, "1")
	require.Equal(t, "1:ext-a", sig)
	require.Equal(t, iconHashOf(b1), h)
}

// TestIcon_ReuseWhenHostHoldsSameHash 同签名且宿主已持有同一指纹：不再请求 /icon，只带 IconHash、不带 data。
func TestIcon_ReuseWhenHostHoldsSameHash(t *testing.T) {
	b1 := []byte("icon-bytes-v1")
	fx := &iconFixture{iconID: 1, ext: "ext-a", iconBytes: b1}
	p, _, d := newHarnessData(t, iconHandler(fx))

	ctx := context.Background()
	res1, err := p.Pull(ctx, "")
	require.NoError(t, err)
	require.Equal(t, iconHashOf(b1), res1.Feeds[0].IconHash)
	require.Equal(t, 1, fx.iconCalls)

	// 第二轮：宿主声明持有同一指纹。
	res2, err := p.Pull(ctx, "", map[string]string{"1": iconHashOf(b1)})
	require.NoError(t, err)
	require.Equal(t, 1, fx.iconCalls, "宿主已持有同一指纹时不应重复拉图标")
	feed := res2.Feeds[0]
	require.Equal(t, iconHashOf(b1), feed.IconHash)
	require.Empty(t, feed.IconData, "已持有指纹时不带 IconData")
	require.Empty(t, feed.IconMimeType)

	sig, h := readCachedMeta(t, d, "1")
	require.Equal(t, "1:ext-a", sig)
	require.Equal(t, iconHashOf(b1), h)
}

// TestIcon_RefetchOnSignatureChange 签名变化：重新拉取并带新数据，缓存更新为新签名/指纹。
func TestIcon_RefetchOnSignatureChange(t *testing.T) {
	b1 := []byte("icon-bytes-v1")
	b2 := []byte("icon-bytes-v2")
	fx := &iconFixture{iconID: 1, ext: "ext-a", iconBytes: b1}
	p, _, d := newHarnessData(t, iconHandler(fx))

	ctx := context.Background()
	_, err := p.Pull(ctx, "")
	require.NoError(t, err)

	// 远端换了图标引用与字节。
	fx.iconID, fx.ext, fx.iconBytes = 2, "ext-b", b2
	res2, err := p.Pull(ctx, "", map[string]string{"1": iconHashOf(b1)})
	require.NoError(t, err)
	require.Equal(t, 2, fx.iconCalls, "签名变化必须重拉图标")
	feed := res2.Feeds[0]
	require.Equal(t, iconHashOf(b2), feed.IconHash)
	require.Equal(t, base64.StdEncoding.EncodeToString(b2), feed.IconData)

	sig, h := readCachedMeta(t, d, "1")
	require.Equal(t, "2:ext-b", sig)
	require.Equal(t, iconHashOf(b2), h)
}

// TestIcon_RefetchWhenHostHashMissingOrDifferent 宿主缺图标（无 key / 指纹不一致）：同签名也重拉并带 data。
func TestIcon_RefetchWhenHostHashMissingOrDifferent(t *testing.T) {
	b1 := []byte("icon-bytes-v1")
	fx := &iconFixture{iconID: 1, ext: "ext-a", iconBytes: b1}
	p, _, _ := newHarnessData(t, iconHandler(fx))

	ctx := context.Background()
	_, err := p.Pull(ctx, "")
	require.NoError(t, err)

	// 宿主侧缺失：IconHashes 不传。
	res2, err := p.Pull(ctx, "", nil)
	require.NoError(t, err)
	require.Equal(t, 2, fx.iconCalls)
	require.NotEmpty(t, res2.Feeds[0].IconData)

	// 宿主侧指纹不一致（清缓存/换库）。
	res3, err := p.Pull(ctx, "", map[string]string{"1": "deadbeefdeadbeef"})
	require.NoError(t, err)
	require.Equal(t, 3, fx.iconCalls)
	require.Equal(t, iconHashOf(b1), res3.Feeds[0].IconHash)
	require.NotEmpty(t, res3.Feeds[0].IconData)
}

// TestIcon_FetchFailureDoesNotBlock 图标接口 500 / 无效图片：不阻断 Pull，订阅与条目正常返回；
// 首次失败 IconHash 留空且不写成功缓存。
func TestIcon_FetchFailureDoesNotBlock(t *testing.T) {
	t.Run("500 首次失败留空", func(t *testing.T) {
		fx := &iconFixture{iconID: 1, ext: "ext-a", iconBytes: []byte("x"), iconStatus: http.StatusInternalServerError}
		p, _, d := newHarnessData(t, iconHandler(fx))

		res, err := p.Pull(context.Background(), "")
		require.NoError(t, err)
		require.Len(t, res.Feeds, 1)
		require.Len(t, res.Entries, 1, "图标失败不应阻断条目返回")
		require.Empty(t, res.Feeds[0].IconHash)
		require.Empty(t, res.Feeds[0].IconData)
		require.Equal(t, 1, fx.iconCalls)
		_, h := readCachedMeta(t, d, "1")
		require.Empty(t, h, "失败不应写成功缓存")
	})

	t.Run("无效 base64 不崩溃", func(t *testing.T) {
		handler := func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/categories":
				w.Write([]byte(`[{"id":2,"title":"News"}]`))
			case "/v1/feeds":
				w.Write([]byte(`[` + feedJSON(1, 1, "ext-a") + `]`))
			case "/v1/feeds/1/icon":
				w.Write([]byte(`{"id":1,"mime_type":"image/png","data":"@@@not-base64@@@"}`))
			case "/v1/entries":
				w.Write([]byte(entriesResponse(unreadEntry(1))))
			}
		}
		p, _, d := newHarnessData(t, handler)
		res, err := p.Pull(context.Background(), "")
		require.NoError(t, err)
		require.Len(t, res.Feeds, 1)
		require.Empty(t, res.Feeds[0].IconHash)
		_, h := readCachedMeta(t, d, "1")
		require.Empty(t, h)
	})
}

// TestIcon_FailureFallbackOldHash 图标获取失败但此前成功过：回填旧指纹、不带 data，保留现有远端图标。
func TestIcon_FailureFallbackOldHash(t *testing.T) {
	b1 := []byte("icon-bytes-v1")
	fx := &iconFixture{iconID: 1, ext: "ext-a", iconBytes: b1, iconStatus: http.StatusInternalServerError}
	p, _, d := newHarnessData(t, iconHandler(fx))

	// 预置一份成功缓存（模拟上一轮拉取成功）。
	meta, _ := json.Marshal(map[string]string{"sig": "1:ext-a", "hash": iconHashOf(b1)})
	require.NoError(t, d.Put(context.Background(), "feed-icons", "1", string(meta)))

	res, err := p.Pull(context.Background(), "")
	require.NoError(t, err)
	require.Equal(t, iconHashOf(b1), res.Feeds[0].IconHash, "失败时回填旧指纹")
	require.Empty(t, res.Feeds[0].IconData)
	require.Len(t, res.Entries, 1)
}

// TestIcon_RemovedIconClearsCache 远端图标被移除（icon_id=0）：清缓存、IconHash 留空，且不请求 /icon。
func TestIcon_RemovedIconClearsCache(t *testing.T) {
	fx := &iconFixture{iconID: 0, ext: "", iconBytes: nil}
	p, _, d := newHarnessData(t, iconHandler(fx))

	meta, _ := json.Marshal(map[string]string{"sig": "1:ext-a", "hash": "oldhasholdhash"})
	require.NoError(t, d.Put(context.Background(), "feed-icons", "1", string(meta)))

	res, err := p.Pull(context.Background(), "")
	require.NoError(t, err)
	require.Empty(t, res.Feeds[0].IconHash)
	require.Zero(t, fx.iconCalls, "无图标引用不应请求图标端点")

	sig, h := readCachedMeta(t, d, "1")
	require.Empty(t, sig)
	require.Empty(t, h, "移除图标必须清掉缓存")
}

// TestIcon_PlainFeedNoIconRequest 订阅 JSON 根本没有 icon 字段：不请求 /icon，IconHash 留空。
func TestIcon_PlainFeedNoIconRequest(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/categories":
			w.Write([]byte(`[{"id":2,"title":"News"}]`))
		case "/v1/feeds":
			w.Write([]byte(`[{"id":1,"feed_url":"https://example.org/feed.xml","site_url":"https://example.org/","title":"Example","category":{"id":2,"title":"News"}}]`))
		case "/v1/entries":
			w.Write([]byte(entriesResponse(unreadEntry(1))))
		}
	}
	p, calls, _ := newHarnessData(t, handler)

	res, err := p.Pull(context.Background(), "")
	require.NoError(t, err)
	require.Empty(t, res.Feeds[0].IconHash)

	for _, c := range *calls {
		require.NotContains(t, c.path, "/icon", "无 icon 字段的订阅不应触发图标请求")
	}
}

// TestIcon_HandleSyncPassesIconHashes handleSync 把 SyncRequest.IconHashes 传进 fetch：
// 第二轮声明持有同一指纹后不再重拉；并校验 IconHashes 序列化往返。
func TestIcon_HandleSyncPassesIconHashes(t *testing.T) {
	// 契约序列化往返。
	req := plugin.SyncRequest{Op: plugin.SyncOpPull, IconHashes: map[string]string{"1": "abc123"}}
	raw, err := json.Marshal(req)
	require.NoError(t, err)
	var back plugin.SyncRequest
	require.NoError(t, json.Unmarshal(raw, &back))
	require.Equal(t, "abc123", back.IconHashes["1"])

	b1 := []byte("icon-bytes-v1")
	fx := &iconFixture{iconID: 1, ext: "ext-a", iconBytes: b1}
	p, _, _ := newHarnessData(t, iconHandler(fx))
	ctx := context.Background()
	host, err := plugin.NewCapabilityHost(ctx, p, "miniflux")
	require.NoError(t, err)

	// 首轮：不带 IconHashes，拉图标带 data。
	payload1, _ := json.Marshal(plugin.SyncRequest{Op: plugin.SyncOpPull})
	res1, err := host.Dispatch(ctx, plugin.CapabilityRequest{
		Key:     plugin.CapabilityKeySyncSource,
		Payload: payload1,
	})
	require.NoError(t, err)
	var out1 plugin.SyncResponse
	require.NoError(t, json.Unmarshal(res1.Payload, &out1))
	require.Equal(t, iconHashOf(b1), out1.Pull.Feeds[0].IconHash)
	require.NotEmpty(t, out1.Pull.Feeds[0].IconData)
	require.Equal(t, 1, fx.iconCalls)

	// 第二轮：带上宿主持有的指纹，不应重拉。
	payload2, _ := json.Marshal(plugin.SyncRequest{
		Op:         plugin.SyncOpPull,
		IconHashes: map[string]string{"1": iconHashOf(b1)},
	})
	res2, err := host.Dispatch(ctx, plugin.CapabilityRequest{
		Key:     plugin.CapabilityKeySyncSource,
		Payload: payload2,
	})
	require.NoError(t, err)
	var out2 plugin.SyncResponse
	require.NoError(t, json.Unmarshal(res2.Payload, &out2))
	require.Equal(t, iconHashOf(b1), out2.Pull.Feeds[0].IconHash)
	require.Empty(t, out2.Pull.Feeds[0].IconData)
	require.Equal(t, 1, fx.iconCalls)
}
