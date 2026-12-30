package model

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func boolPtr(v bool) *bool    { return &v }
func strPtr(v string) *string { return &v }

func TestFeedIconBadgeOverrides_Normalize(t *testing.T) {
	require.Nil(t, (*FeedIconBadgeOverrides)(nil).Normalize())
	require.Nil(t, (&FeedIconBadgeOverrides{}).Normalize())
	require.Nil(t, (&FeedIconBadgeOverrides{
		Scope:      strPtr("bogus"),
		Visibility: map[string]string{"": "show", "view": "bogus"},
	}).Normalize())

	got := (&FeedIconBadgeOverrides{
		Enabled: boolPtr(false),
		Scope:   strPtr(FeedBadgeScopeBoth),
		Visibility: map[string]string{
			"view":          FeedBadgeVisibilityHide,
			"icon":          FeedBadgeVisibilityShow,
			"sync:miniflux": "bogus",
			"":              "hide",
		},
	}).Normalize()
	require.NotNil(t, got)
	require.NotNil(t, got.Enabled)
	require.False(t, *got.Enabled)
	require.NotNil(t, got.Scope)
	require.Equal(t, FeedBadgeScopeBoth, *got.Scope)
	require.Equal(t, map[string]string{
		"view": FeedBadgeVisibilityHide,
		"icon": FeedBadgeVisibilityShow,
	}, got.Visibility)
}

func TestIsValidFeedBadgeScope(t *testing.T) {
	require.True(t, IsValidFeedBadgeScope(FeedBadgeScopeSidebar))
	require.True(t, IsValidFeedBadgeScope(FeedBadgeScopeEntries))
	require.True(t, IsValidFeedBadgeScope(FeedBadgeScopeBoth))
	require.False(t, IsValidFeedBadgeScope("all"))
	require.False(t, IsValidFeedBadgeScope(""))
}

func TestFeedBadgeContext_ExcludesSensitiveFeedFields(t *testing.T) {
	siteURL := "https://example.com"
	proxyPass := "proxy-secret-password"
	feed := Feed{
		ID:           42,
		Title:        "GitHub Releases",
		URL:          "https://github.com/kue02/krss/releases.atom",
		SiteURL:      &siteURL,
		Description:  strPtr("private description"),
		Type:         "article",
		SourceType:   "rss",
		ProxyConfig:  &ProxyOverrideConfig{Password: proxyPass},
		MCPConfig:    strPtr(`{"token":"mcp-secret-token"}`),
		SyncFields:   map[string]string{"token": "sync-secret-token"},
		ErrorMessage: strPtr("secret error detail"),
	}

	ctx := feed.BadgeContext()
	raw, err := json.Marshal(ctx)
	require.NoError(t, err)
	text := string(raw)
	require.Contains(t, text, `"id":42`)
	require.Contains(t, text, `"title":"GitHub Releases"`)
	require.Contains(t, text, `"url":"https://github.com/kue02/krss/releases.atom"`)
	require.Contains(t, text, `"siteUrl":"https://example.com"`)
	require.Contains(t, text, `"type":"article"`)
	require.Contains(t, text, `"sourceType":"rss"`)
	require.NotContains(t, text, "proxy-secret-password")
	require.NotContains(t, text, "mcp-secret-token")
	require.NotContains(t, text, "sync-secret-token")
	require.NotContains(t, text, "private description")
	require.NotContains(t, text, "proxyConfig")
	require.NotContains(t, text, "mcpConfig")
	require.NotContains(t, text, "syncFields")
}
