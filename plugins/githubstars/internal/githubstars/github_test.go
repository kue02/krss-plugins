package githubstars

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/kue02/krss/sdk/plugin"
)

type fakeHost struct {
	handle func(req plugin.NetRequest) (plugin.NetResponse, error)
	values map[string]string
}

func (f *fakeHost) Net(_ context.Context, req plugin.NetRequest) (plugin.NetResponse, error) {
	if f.handle == nil {
		return plugin.NetResponse{}, errors.New("no handler")
	}
	return f.handle(req)
}
func (f *fakeHost) Credentials(_ context.Context, _ string) (map[string]string, error) {
	return f.values, nil
}
func (f *fakeHost) CredentialsForAccount(_ context.Context, _ string, _ string) (map[string]string, error) {
	return f.values, nil
}

const starRepo = `[{
  "id": 987,
  "name": "krss",
  "full_name": "kue02/krss",
  "html_url": "https://github.com/kue02/krss",
  "description": "Krss 阅读器",
  "language": "Go",
  "stargazers_count": 42,
  "license": { "spdx_id": "MIT", "name": "MIT" },
  "owner": { "login": "kue02", "html_url": "https://github.com/kue02", "avatar_url": "https://avat.githubusercontent.com/u/1.png" },
  "pushed_at": "2026-12-30T12:00:00Z"
}]`

func TestParseLogin(t *testing.T) {
	cases := map[string]string{
		"https://github.com/kue02": "kue02",
		"github.com/kue02/krss":   "kue02",
		"@kue02":                   "kue02",
		"kue02":                    "kue02",
	}
	for in, want := range cases {
		got, err := parseLogin(in)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	_, err := parseLogin("not a valid login!")
	require.Error(t, err)
}

func TestRepoToItem(t *testing.T) {
	var repos []ghRepo
	require.NoError(t, json.Unmarshal([]byte(starRepo), &repos))
	item, err := repoToItem(repos[0])
	require.NoError(t, err)
	require.Equal(t, "kue02/krss", item.ID)
	require.Equal(t, "https://github.com/kue02/krss", item.URL)
	require.Equal(t, "kue02", item.Author)
	require.Equal(t, "Go", item.Stats.Language)
	require.Equal(t, 42, item.Stats.Stars)
	require.Equal(t, "MIT", item.Stats.License)
	require.Contains(t, item.Meta, "krss")
}

func TestPullFavorites_WithToken(t *testing.T) {
	var req plugin.NetRequest
	p := New(&fakeHost{
		values: map[string]string{"token": "ghp_test"},
		handle: func(r plugin.NetRequest) (plugin.NetResponse, error) {
			req = r
			return plugin.NetResponse{Status: 200, Body: starRepo}, nil
		},
	})
	list, err := p.PullFavorites(context.Background(), plugin.FavoritePullRequest{SourceID: sourceID})
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	require.True(t, list.Done)
	require.Contains(t, req.URL, "/user/starred")
	require.Equal(t, "Bearer ghp_test", req.Headers["authorization"])
}

func TestPullFavorites_MissingToken(t *testing.T) {
	p := New(&fakeHost{values: map[string]string{}})
	_, err := p.PullFavorites(context.Background(), plugin.FavoritePullRequest{SourceID: sourceID})
	require.Equal(t, plugin.FavoriteErrorLoginRequired, plugin.AsFavoriteError(err).Code)
}

func TestPullFavorites_RateLimited(t *testing.T) {
	p := New(&fakeHost{
		values: map[string]string{"token": "ghp_test"},
		handle: func(plugin.NetRequest) (plugin.NetResponse, error) {
			return plugin.NetResponse{Status: 429, Body: "rate limit"}, nil
		},
	})
	_, err := p.PullFavorites(context.Background(), plugin.FavoritePullRequest{SourceID: sourceID})
	require.Equal(t, plugin.FavoriteErrorRateLimited, plugin.AsFavoriteError(err).Code)
}

func TestRemoveFavorite_Success(t *testing.T) {
	var req plugin.NetRequest
	p := New(&fakeHost{
		values: map[string]string{"token": "ghp_test"},
		handle: func(r plugin.NetRequest) (plugin.NetResponse, error) {
			req = r
			return plugin.NetResponse{Status: 204, Body: ""}, nil
		},
	})
	err := p.RemoveFavorite(context.Background(), sourceID, plugin.FavoriteRef{
		SourceID: sourceID, ItemID: "kue02/krss",
	})
	require.NoError(t, err)
	require.Equal(t, "DELETE", req.Method)
	require.Contains(t, req.URL, "/user/starred/kue02/krss")
}

func TestRemoveFavorite_FallbackMeta(t *testing.T) {
	var req plugin.NetRequest
	p := New(&fakeHost{
		values: map[string]string{"token": "ghp_test"},
		handle: func(r plugin.NetRequest) (plugin.NetResponse, error) {
			req = r
			return plugin.NetResponse{Status: 204, Body: ""}, nil
		},
	})
	err := p.RemoveFavorite(context.Background(), sourceID, plugin.FavoriteRef{
		SourceID: sourceID, Meta: `{"repo":"kue02/krss"}`,
	})
	require.NoError(t, err)
	require.Contains(t, req.URL, "/user/starred/kue02/krss")
}

func TestRemoveFavorite_MissingID(t *testing.T) {
	p := New(&fakeHost{values: map[string]string{"token": "ghp_test"}})
	err := p.RemoveFavorite(context.Background(), sourceID, plugin.FavoriteRef{SourceID: sourceID})
	require.Equal(t, plugin.FavoriteErrorOther, plugin.AsFavoriteError(err).Code)
}

func TestParsePublicAccount(t *testing.T) {
	p := New(&fakeHost{})
	spec, err := p.ParseFavoritePublicAccount(context.Background(), sourceID, "https://github.com/kue02", "Kue")
	require.NoError(t, err)
	require.Equal(t, "github:kue02", spec.ID)
	require.Equal(t, "kue02", spec.UID)
	require.Equal(t, "Kue", spec.Label)
	require.Equal(t, []string{"starred"}, spec.Routes)
}

func TestFetchPublicAccount(t *testing.T) {
	var req plugin.NetRequest
	p := New(&fakeHost{
		values: map[string]string{},
		handle: func(r plugin.NetRequest) (plugin.NetResponse, error) {
			req = r
			return plugin.NetResponse{Status: 200, Body: starRepo}, nil
		},
	})
	list, err := p.FetchFavoritePublicAccount(context.Background(), sourceID, plugin.FavoritePublicAccountSpec{UID: "kue02"})
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	require.Contains(t, req.URL, "/users/kue02/starred")
}

func TestClassify(t *testing.T) {
	require.Equal(t, plugin.FavoriteErrorLoginRequired, classify(401, "bad token").Code)
	require.Equal(t, plugin.FavoriteErrorNotFound, classify(404, "missing").Code)
	require.Equal(t, plugin.FavoriteErrorRateLimited, classify(429, "slow").Code)
	require.Equal(t, plugin.FavoriteErrorOther, classify(500, "boom").Code)
	require.Nil(t, classify(200, ""))
}
