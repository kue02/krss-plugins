package plugin_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/plugin"
)

func TestIconName_Miniflux(t *testing.T) {
	require.True(t, plugin.IsIconName("miniflux"), "SDK 图标白名单必须包含内置的 Miniflux 品牌图标")
	require.False(t, plugin.IsIconName("not-a-brand-icon"))
}

func TestSyncIconContract_JSONRoundTrip(t *testing.T) {
	req := plugin.SyncRequest{
		Op:         plugin.SyncOpPull,
		IconHashes: map[string]string{"f1": "0123456789abcdef"},
	}
	raw, err := json.Marshal(req)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"iconHashes"`)
	var gotReq plugin.SyncRequest
	require.NoError(t, json.Unmarshal(raw, &gotReq))
	require.Equal(t, "0123456789abcdef", gotReq.IconHashes["f1"])

	feed := plugin.SyncFeed{
		Key:          "f1",
		URL:          "https://example.com/feed.xml",
		IconHash:     "0123456789abcdef",
		IconMimeType: "image/x-icon",
		IconData:     "AAABAA==",
	}
	raw, err = json.Marshal(feed)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"iconHash"`)
	require.Contains(t, string(raw), `"iconMimeType"`)
	require.Contains(t, string(raw), `"iconData"`)
	var gotFeed plugin.SyncFeed
	require.NoError(t, json.Unmarshal(raw, &gotFeed))
	require.Equal(t, feed.IconHash, gotFeed.IconHash)
	require.Equal(t, feed.IconMimeType, gotFeed.IconMimeType)
	require.Equal(t, feed.IconData, gotFeed.IconData)
}
