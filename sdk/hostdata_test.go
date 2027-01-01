package sdk_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk"
	"github.com/kue02/krss/sdk/plugin"
)

func TestHostHostData_UsesPluginTokenAndQuery(t *testing.T) {
	var lastPath, lastQuery, lastToken, lastMethod string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery, lastToken, lastMethod = r.URL.Path, r.URL.RawQuery, r.Header.Get("X-Krss-Plugin-Token"), r.Method
		switch r.URL.Path {
		case "/api/plugins/share-links/host/feeds":
			_ = json.NewEncoder(w).Encode(plugin.HostFeedsResponse{Feeds: []plugin.HostFeed{{ID: "1", Title: "Feed"}}})
		case "/api/plugins/share-links/host/folders":
			_ = json.NewEncoder(w).Encode(plugin.HostFoldersResponse{Folders: []plugin.HostFolder{{ID: "2", Name: "Tech"}}})
		case "/api/plugins/share-links/host/filters":
			_ = json.NewEncoder(w).Encode(plugin.HostFiltersResponse{Filters: []plugin.HostFilter{{ID: "3", Name: "Smart", Kind: "view", Enabled: true}}})
		case "/api/plugins/share-links/host/entries":
			_ = json.NewEncoder(w).Encode(plugin.HostEntriesResponse{Entries: []plugin.HostEntry{{ID: "4", FeedID: "1", Title: "Entry"}}})
		case "/api/plugins/share-links/host/semantic-search":
			_ = json.NewEncoder(w).Encode(plugin.HostSemanticSearchResponse{
				Query: "猫", Mode: "semantic", Total: 1,
				Hits: []plugin.HostSemanticHit{{Entry: plugin.HostEntry{ID: "4", Title: "猫咪"}, Similarity: 0.87}},
			})
		case "/api/plugins/share-links/host/entries/4/similar":
			_ = json.NewEncoder(w).Encode(plugin.HostSimilarResponse{
				EntryID: "4", Hits: []plugin.HostSemanticHit{{Entry: plugin.HostEntry{ID: "5"}, Similarity: 0.66}},
			})
		case "/api/plugins/share-links/host/embedding-status":
			_ = json.NewEncoder(w).Encode(plugin.HostEmbeddingStatus{
				Configured: true, Ready: true, Source: "ai", Model: "fake-embed", Dim: 4, Embedded: 12, Pending: 0,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("KRSS_PLUGIN_API", server.URL)
	t.Setenv("KRSS_PLUGIN_TOKEN", "host-token-abc")
	t.Setenv("KRSS_PLUGIN_ID", "share-links")

	host := sdk.NewHost()
	ctx := context.Background()

	feeds, err := host.HostFeeds(ctx)
	require.NoError(t, err)
	require.Len(t, feeds, 1)
	require.Equal(t, "/api/plugins/share-links/host/feeds", lastPath)
	require.Equal(t, "host-token-abc", lastToken)
	require.Equal(t, http.MethodGet, lastMethod)
	require.Equal(t, "", lastQuery)

	folders, err := host.HostFolders(ctx)
	require.NoError(t, err)
	require.Equal(t, "Tech", folders[0].Name)
	require.Equal(t, "/api/plugins/share-links/host/folders", lastPath)

	filters, err := host.HostFilters(ctx)
	require.NoError(t, err)
	require.Equal(t, plugin.HostFilter{ID: "3", Name: "Smart", Kind: "view", Enabled: true}, filters[0])

	entries, err := host.HostEntries(ctx, plugin.HostEntriesQuery{
		View: "article", FolderID: "2", FilterID: "3", FeedIDs: []string{"1", " 2 ", ""}, Limit: 20,
	})
	require.NoError(t, err)
	require.Equal(t, "Entry", entries[0].Title)
	require.Equal(t, "/api/plugins/share-links/host/entries", lastPath)
	require.Equal(t, "feedIds=1%2C2&filterId=3&folderId=2&limit=20&view=article", lastQuery)

	search, err := host.HostSemanticSearch(ctx, plugin.HostSemanticSearchQuery{
		Query: "猫", Limit: 5, Offset: 10, FeedID: "1", UnreadOnly: true, StarredOnly: true,
	})
	require.NoError(t, err)
	require.Equal(t, "/api/plugins/share-links/host/semantic-search", lastPath)
	require.Equal(t, "feedId=1&limit=5&offset=10&q=%E7%8C%AB&starredOnly=true&unreadOnly=true", lastQuery)
	require.Equal(t, "semantic", search.Mode)
	require.Len(t, search.Hits, 1)
	require.InDelta(t, 0.87, search.Hits[0].Similarity, 1e-9)

	similar, err := host.HostSimilarEntries(ctx, plugin.HostSimilarQuery{EntryID: "4", Limit: 3})
	require.NoError(t, err)
	require.Equal(t, "/api/plugins/share-links/host/entries/4/similar", lastPath)
	require.Equal(t, "limit=3", lastQuery)
	require.Len(t, similar.Hits, 1)
	require.Equal(t, "5", similar.Hits[0].Entry.ID)

	status, err := host.HostEmbeddingStatus(ctx)
	require.NoError(t, err)
	require.Equal(t, "/api/plugins/share-links/host/embedding-status", lastPath)
	require.True(t, status.Configured)
	require.True(t, status.Ready)
	require.Equal(t, 12, status.Embedded)
	require.Equal(t, 4, status.Dim)
}

func TestHostHostData_ErrorMappingAndUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "plugin capability not granted: feeds:read"})
	}))
	defer server.Close()
	t.Setenv("KRSS_PLUGIN_API", server.URL)
	t.Setenv("KRSS_PLUGIN_TOKEN", "tok")
	t.Setenv("KRSS_PLUGIN_ID", "share-links")

	_, err := sdk.NewHost().HostFeeds(context.Background())
	var hostErr *sdk.HostError
	require.True(t, errors.As(err, &hostErr))
	require.Equal(t, http.StatusForbidden, hostErr.Status)
	require.Contains(t, hostErr.Reason, "feeds:read")
	require.Equal(t, "host/feeds", hostErr.Op)

	t.Setenv("KRSS_PLUGIN_API", "")
	t.Setenv("KRSS_PLUGIN_TOKEN", "")
	t.Setenv("KRSS_PLUGIN_ID", "")
	host := sdk.NewHost()
	require.False(t, host.Usable())
	_, err = host.HostEntries(context.Background(), plugin.HostEntriesQuery{View: "article"})
	require.Error(t, err)
}

func TestHostRecommendationAndTagsHostData(t *testing.T) {
	var got []string
	var lastBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.RequestURI())
		require.Equal(t, "tok", r.Header.Get("X-Krss-Plugin-Token"))
		if r.Method == http.MethodPost {
			lastBody = map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&lastBody)
		}
		switch r.URL.Path {
		case "/api/plugins/demo/host/tags":
			_ = json.NewEncoder(w).Encode(map[string]any{"tags": []plugin.HostTag{{ID: "7", Name: "科技", Slug: "tech", Type: "topic", RefCount: 3, Status: "active", Preference: "focus"}}})
		case "/api/plugins/demo/host/entries/42/tags":
			_ = json.NewEncoder(w).Encode(map[string]any{"tags": []plugin.HostEntryTag{{Tag: plugin.HostTag{ID: "7", Name: "科技"}, Source: "jev", Confidence: 0.8}}})
		case "/api/plugins/demo/host/recommend-preferences":
			_ = json.NewEncoder(w).Encode(plugin.HostRecommendPreferences{DailySourceCap: 5, ExplorationEnabled: true, SessionStableMinute: 30, TopicLevels: map[string]string{"科技": "more"}})
		case "/api/plugins/demo/host/entries/impressions":
			_ = json.NewEncoder(w).Encode(map[string]any{"recorded": 2})
		case "/api/plugins/demo/host/entries/42/dwell":
			_ = json.NewEncoder(w).Encode(map[string]any{"recorded": true})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("KRSS_PLUGIN_API", server.URL)
	t.Setenv("KRSS_PLUGIN_TOKEN", "tok")
	t.Setenv("KRSS_PLUGIN_ID", "demo")
	host := sdk.NewHost()
	ctx := context.Background()

	tags, err := host.HostTags(ctx, true)
	require.NoError(t, err)
	require.Equal(t, "科技", tags[0].Name)
	require.Equal(t, "focus", tags[0].Preference)

	entryTags, err := host.HostEntryTags(ctx, "42")
	require.NoError(t, err)
	require.Equal(t, "jev", entryTags[0].Source)
	require.InDelta(t, 0.8, entryTags[0].Confidence, 1e-9)

	prefs, err := host.HostRecommendPreferences(ctx)
	require.NoError(t, err)
	require.Equal(t, 30, prefs.SessionStableMinute)
	require.Equal(t, "more", prefs.TopicLevels["科技"])

	recorded, err := host.HostRecordImpressions(ctx, []string{"42", "43"})
	require.NoError(t, err)
	require.Equal(t, 2, recorded)
	require.Equal(t, []any{"42", "43"}, lastBody["entryIds"])

	require.NoError(t, host.HostRecordDwell(ctx, "42", 5000))
	require.Equal(t, float64(5000), lastBody["dwellMs"])

	require.Equal(t, []string{
		"GET /api/plugins/demo/host/tags?includeCandidates=true",
		"GET /api/plugins/demo/host/entries/42/tags",
		"GET /api/plugins/demo/host/recommend-preferences",
		"POST /api/plugins/demo/host/entries/impressions",
		"POST /api/plugins/demo/host/entries/42/dwell",
	}, got)
}
