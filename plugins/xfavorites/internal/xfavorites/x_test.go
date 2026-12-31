package xfavorites

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/kue02/krss/sdk/plugin"
)

// fakeHost 测试用宿主通道：由 handle 函数按请求给出响应；凭证可注入。
type fakeHost struct {
	handle   func(req plugin.NetRequest) (plugin.NetResponse, error)
	values   map[string]string
	forAccount map[string]map[string]string
}

func (f *fakeHost) Net(_ context.Context, req plugin.NetRequest) (plugin.NetResponse, error) {
	if f.handle == nil {
		return plugin.NetResponse{}, errors.New("no handler")
	}
	return f.handle(req)
}

func (f *fakeHost) Credentials(_ context.Context, _ string) (map[string]string, error) {
	if f.values == nil {
		return map[string]string{}, nil
	}
	return f.values, nil
}

func (f *fakeHost) CredentialsForAccount(_ context.Context, _ string, accountID string) (map[string]string, error) {
	if f.forAccount != nil {
		if v, ok := f.forAccount[accountID]; ok {
			return v, nil
		}
	}
	return f.Credentials(context.Background(), "")
}

const validCookie = "auth_token=abc123; ct0=csrf-token-xyz"

func bookmarksPayload(cursor string, restID string) string {
	node := map[string]any{
		"rest_id": restID,
		"legacy": map[string]any{
			"full_text": "hello world, bookmarked tweet",
			"created_at": "Wed Dec 31 10:20:30 +0000 2026",
			"extended_entities": map[string]any{
				"media": []any{map[string]any{"media_url_https": "https://pbs.twimg.com/media/ABC.jpg"}},
			},
		},
		"core": map[string]any{
			"user_results": map[string]any{
				"result": map[string]any{
					"legacy": map[string]any{
						"name": "Alice", "screen_name": "alice", "profile_image_url_https": "https://pbs.twimg.com/avatar.png",
					},
				},
			},
		},
	}
	entries := []any{
		map[string]any{"content": map[string]any{"tweet_results": map[string]any{"result": node}}},
	}
	if cursor != "" {
		entries = append(entries, map[string]any{"content": map[string]any{
			"cursor": map[string]any{"cursorType": "Bottom", "value": cursor},
		}})
	}
	payload := map[string]any{
		"data": map[string]any{
			"bookmark_timeline_v2": map[string]any{
				"timeline": map[string]any{"instructions": []any{map[string]any{"entries": entries}}},
			},
		},
	}
	raw, _ := json.Marshal(payload)
	return string(raw)
}

func TestPullFavorites_ParsesPageAndCursor(t *testing.T) {
	var seenURL string
	p := New(&fakeHost{
		values: map[string]string{"cookie": validCookie},
		handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
			seenURL = req.URL
			return plugin.NetResponse{Status: 200, Body: bookmarksPayload("next-cursor-1", "1700000000000000001")}, nil
		},
	})

	list, err := p.PullFavorites(context.Background(), plugin.FavoritePullRequest{SourceID: "x"})
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	item := list.Items[0]
	require.Equal(t, "1700000000000000001", item.ID)
	require.Equal(t, "https://x.com/alice/status/1700000000000000001", item.URL)
	require.Equal(t, "Alice", item.Author)
	require.Equal(t, "https://x.com/alice", item.AuthorURL)
	require.Equal(t, "https://pbs.twimg.com/media/ABC.jpg", item.ImageURL)
	require.Equal(t, "next-cursor-1", list.NextCursor)
	require.False(t, list.Done)
	require.Contains(t, seenURL, "Bookmarks")
}

func TestPullFavorites_LastPageDone(t *testing.T) {
	p := New(&fakeHost{
		values: map[string]string{"cookie": validCookie},
		handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
			return plugin.NetResponse{Status: 200, Body: bookmarksPayload("", "1700000000000000001")}, nil
		},
	})
	list, err := p.PullFavorites(context.Background(), plugin.FavoritePullRequest{SourceID: "x"})
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	require.Empty(t, list.NextCursor)
	require.True(t, list.Done)
}

func TestPullFavorites_PageCapTruncated(t *testing.T) {
	calls := 0
	p := New(&fakeHost{
		values: map[string]string{"cookie": validCookie},
		handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
			calls++
			restID := fmt.Sprintf("170000000000000%04d", calls)
			return plugin.NetResponse{Status: 200, Body: bookmarksPayload("next-cursor", restID)}, nil
		},
	})
	list, err := p.PullFavorites(context.Background(), plugin.FavoritePullRequest{SourceID: "x"})
	require.NoError(t, err)
	// 达到 25 页上限即停止，置 Truncated，保留游标供下一轮续拉。
	require.Equal(t, bookmarkPagesCap, calls)
	require.Len(t, list.Items, bookmarkPagesCap)
	require.True(t, list.Truncated)
	require.False(t, list.Done)
	require.Equal(t, "next-cursor", list.NextCursor)
}

func TestPullFavorites_MissingCookie(t *testing.T) {
	p := New(&fakeHost{values: map[string]string{}})
	_, err := p.PullFavorites(context.Background(), plugin.FavoritePullRequest{SourceID: "x"})
	require.Error(t, err)
	fe := plugin.AsFavoriteError(err)
	require.Equal(t, plugin.FavoriteErrorLoginRequired, fe.Code)
}

func TestPullFavorites_MissingCt0(t *testing.T) {
	p := New(&fakeHost{values: map[string]string{"cookie": "auth_token=abc"}})
	_, err := p.PullFavorites(context.Background(), plugin.FavoritePullRequest{SourceID: "x"})
	require.Error(t, err)
	require.Equal(t, plugin.FavoriteErrorLoginRequired, plugin.AsFavoriteError(err).Code)
}

func TestPullFavorites_LoginRequiredStatus(t *testing.T) {
	p := New(&fakeHost{
		values: map[string]string{"cookie": validCookie},
		handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
			return plugin.NetResponse{Status: 401, Body: "unauthorized"}, nil
		},
	})
	_, err := p.PullFavorites(context.Background(), plugin.FavoritePullRequest{SourceID: "x"})
	require.Equal(t, plugin.FavoriteErrorLoginRequired, plugin.AsFavoriteError(err).Code)
}

func TestPullFavorites_RateLimited(t *testing.T) {
	p := New(&fakeHost{
		values: map[string]string{"cookie": validCookie},
		handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
			return plugin.NetResponse{Status: 429, Body: "slow down"}, nil
		},
	})
	_, err := p.PullFavorites(context.Background(), plugin.FavoritePullRequest{SourceID: "x"})
	require.Equal(t, plugin.FavoriteErrorRateLimited, plugin.AsFavoriteError(err).Code)
}

func TestRemoveFavorite_Success(t *testing.T) {
	var req plugin.NetRequest
	p := New(&fakeHost{
		values: map[string]string{"cookie": validCookie},
		handle: func(r plugin.NetRequest) (plugin.NetResponse, error) {
			req = r
			return plugin.NetResponse{Status: 200, Body: `{"data":{"bookmark_timeline_v2":{}}}`}, nil
		},
	})
	err := p.RemoveFavorite(context.Background(), "x", plugin.FavoriteRef{
		SourceID: "x", ItemID: "1700000000000000001", Meta: `{"tweetId":"1700000000000000001"}`,
	})
	require.NoError(t, err)
	require.Equal(t, "POST", req.Method)
	require.Contains(t, req.Body, "1700000000000000001")
}

func TestRemoveFavorite_FallbackToMeta(t *testing.T) {
	p := New(&fakeHost{
		values: map[string]string{"cookie": validCookie},
		handle: func(r plugin.NetRequest) (plugin.NetResponse, error) {
			return plugin.NetResponse{Status: 200, Body: "{}"}, nil
		},
	})
	err := p.RemoveFavorite(context.Background(), "x", plugin.FavoriteRef{
		SourceID: "x", Meta: `{"tweetId":"999888777"}`,
	})
	require.NoError(t, err)
}

func TestRemoveFavorite_MissingID(t *testing.T) {
	p := New(&fakeHost{values: map[string]string{"cookie": validCookie}})
	err := p.RemoveFavorite(context.Background(), "x", plugin.FavoriteRef{SourceID: "x"})
	require.Equal(t, plugin.FavoriteErrorOther, plugin.AsFavoriteError(err).Code)
}

func TestFavoriteSources_Declared(t *testing.T) {
	p := New(&fakeHost{})
	sources := p.FavoriteSources()
	require.Len(t, sources, 1)
	require.Equal(t, "x", sources[0].ID)
	require.Equal(t, "x", sources[0].CredentialSite)
	require.Equal(t, 30, sources[0].Order)
}
