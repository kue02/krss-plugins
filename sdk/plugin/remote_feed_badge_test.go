package plugin

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/model"
)

func TestRemotePlugin_FeedBadgesSendsLeanContext(t *testing.T) {
	var body struct {
		Feed map[string]any `json:"feed"`
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/meta", func(w http.ResponseWriter, _ *http.Request) {
		testWriteJSON(w, metaResponse{ID: "gh", Capabilities: []string{"feed-badges"}})
	})
	mux.HandleFunc(RouteFeedBadges, func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		testWriteJSON(w, map[string]any{"badges": []map[string]any{{"id": "repo", "label": "仓库有更新", "description": "刚刚推送了代码", "revision": "abc123"}}})
	})
	env := startExtPlugin(t, mux)

	hits, err := env.p.FeedBadges(context.Background(), model.FeedBadgeContext{
		ID:         7,
		Title:      "GitHub",
		URL:        "https://github.com/kue02/krss",
		SiteURL:    strPtr("https://github.com"),
		Type:       "article",
		SourceType: "rss",
	})
	require.NoError(t, err)
	require.Equal(t, []FeedBadgeHit{{ID: "repo", Label: "仓库有更新", Description: "刚刚推送了代码", Revision: "abc123"}}, hits)

	require.Equal(t, float64(7), body.Feed["id"])
	require.Equal(t, "GitHub", body.Feed["title"])
	require.Equal(t, "https://github.com/kue02/krss", body.Feed["url"])
	require.Equal(t, "https://github.com", body.Feed["siteUrl"])
	require.Equal(t, "article", body.Feed["type"])
	require.Equal(t, "rss", body.Feed["sourceType"])
	for _, key := range []string{"proxyConfig", "mcpConfig", "syncFields", "iconBadgeOverrides", "description", "errorMessage"} {
		_, exists := body.Feed[key]
		require.False(t, exists, "feed-badges RPC 不应携带 %s", key)
	}
}

// 旧版插件兼容分支：只返回 badgeIds 时回落为只有 ID 的命中项。
func TestRemotePlugin_FeedBadgesFallbackToBadgeIDs(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/meta", func(w http.ResponseWriter, _ *http.Request) {
		testWriteJSON(w, metaResponse{ID: "gh", Capabilities: []string{"feed-badges"}})
	})
	mux.HandleFunc(RouteFeedBadges, func(w http.ResponseWriter, _ *http.Request) {
		testWriteJSON(w, map[string]any{"badgeIds": []string{"repo", "star"}})
	})
	env := startExtPlugin(t, mux)

	hits, err := env.p.FeedBadges(context.Background(), model.FeedBadgeContext{ID: 7, URL: "https://github.com/kue02/krss"})
	require.NoError(t, err)
	require.Equal(t, []FeedBadgeHit{{ID: "repo"}, {ID: "star"}}, hits)
}

// 同时返回 badges 与 badgeIds 时以新版 badges 为准，badgeIds 被忽略。
func TestRemotePlugin_FeedBadgesPrefersBadgesOverBadgeIDs(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/meta", func(w http.ResponseWriter, _ *http.Request) {
		testWriteJSON(w, metaResponse{ID: "gh", Capabilities: []string{"feed-badges"}})
	})
	mux.HandleFunc(RouteFeedBadges, func(w http.ResponseWriter, _ *http.Request) {
		testWriteJSON(w, map[string]any{
			"badges":   []map[string]any{{"id": "repo", "label": "仓库有更新", "description": "刚刚推送了代码", "revision": "abc123"}},
			"badgeIds": []string{"star", "ignored"},
		})
	})
	env := startExtPlugin(t, mux)

	hits, err := env.p.FeedBadges(context.Background(), model.FeedBadgeContext{ID: 7, URL: "https://github.com/kue02/krss"})
	require.NoError(t, err)
	require.Equal(t, []FeedBadgeHit{{ID: "repo", Label: "仓库有更新", Description: "刚刚推送了代码", Revision: "abc123"}}, hits)
}
