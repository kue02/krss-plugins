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
