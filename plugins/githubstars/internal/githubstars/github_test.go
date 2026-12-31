package githubstars

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/model"
	"github.com/kue02/krss/sdk/plugin"
)

// fakeHost 测试用宿主通道。
type fakeHost struct {
	handle func(req plugin.NetRequest) (plugin.NetResponse, error)
	values map[string]string
	calls  []plugin.NetRequest
}

func (f *fakeHost) Net(_ context.Context, req plugin.NetRequest) (plugin.NetResponse, error) {
	f.calls = append(f.calls, req)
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

// fakeData 内存 KV 存储（替代 sdk.Data）。
type fakeData struct {
	store map[string]string
}

func (d *fakeData) Get(_ context.Context, _, key string) (string, bool, error) {
	v, ok := d.store[key]
	return v, ok, nil
}
func (d *fakeData) Put(_ context.Context, _, key, value string) error {
	d.store[key] = value
	return nil
}

func newPlugin(t *testing.T, h *fakeHost) *Plugin {
	t.Helper()
	return &Plugin{host: h, data: &fakeData{store: map[string]string{}}}
}

const starRepoJSON = `[{
  "starred_at": "2026-12-30T10:00:00Z",
  "repo": {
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
  }
}]`

const gistJSON = `[{
  "id": "gist-1",
  "description": "临时备忘",
  "html_url": "https://gist.github.com/kue02/gist-1",
  "updated_at": "2026-12-29T01:02:03Z",
  "owner": { "login": "kue02", "html_url": "https://github.com/kue02", "avatar_url": "https://avat.githubusercontent.com/u/2.png" },
  "files": {
    "main.go": { "filename": "main.go", "language": "Go", "content": "package main" }
  }
}]`

func TestRepoToItem(t *testing.T) {
	var entries []starredEntry
	require.NoError(t, json.Unmarshal([]byte(starRepoJSON), &entries))
	item := repoToItem(entries[0].Repo)
	require.Equal(t, "kue02/krss", item.ID)
	require.Equal(t, "Go", item.Stats.Language)
	require.Equal(t, "#00ADD8", item.Stats.LanguageColor)
	require.Equal(t, 42, item.Stats.Stars)
	require.Equal(t, "MIT", item.Stats.License)
	require.Equal(t, model.FavoriteKindArticle, item.Kind)
}

func TestGistToItem(t *testing.T) {
	var gists []ghGist
	require.NoError(t, json.Unmarshal([]byte(gistJSON), &gists))
	item := gistToItem(gists[0])
	require.Equal(t, "gist-1", item.ID)
	require.Equal(t, "临时备忘", item.Title)
	require.Equal(t, "Go", item.Stats.Language)
	require.False(t, item.Stats.HasStars)
	require.Equal(t, model.FavoriteKindArticle, item.Kind)
}

func TestPullScopeRepos_SupplementsRelease(t *testing.T) {
	h := &fakeHost{
		values: map[string]string{"token": "ghp_test"},
		handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
			switch {
			case req.URL == apiBase+"/user/starred?per_page=100&page=1&sort=created":
				return plugin.NetResponse{Status: 200, Body: starRepoJSON}, nil
			case req.URL == apiBase+"/repos/kue02/krss/releases/latest":
				return plugin.NetResponse{Status: 200, Body: `{"tag_name": "v1.2.3", "html_url": "https://github.com/kue02/krss/releases/tag/v1.2.3", "published_at": "2026-12-20T00:00:00Z"}`}, nil
			}
			return plugin.NetResponse{Status: 404, Body: "n/a"}, nil
		},
	}
	p := newPlugin(t, h)
	page, err := p.PullFavoriteScope(context.Background(), plugin.FavoriteScopePullRequest{ScopeKey: scopeRepos})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, "2026-12-30T10:00:00Z", page.Items[0].PublishedAt)
	require.Equal(t, "v1.2.3", page.Items[0].Stats.LatestRelease)
	require.Equal(t, model.FavoriteKindArticle, page.Items[0].Kind)
	require.Contains(t, h.calls[len(h.calls)-1].URL, "/releases/latest")
}

func TestPullScopeRepos_CacheHitSkipsRelease(t *testing.T) {
	cached, _ := json.Marshal(releaseCache{PushedAt: "2026-12-30T12:00:00Z", Tag: "v9.9.9", TagURL: "https://x/y", PublishedAt: "2026-12-01T00:00:00Z"})
	h := &fakeHost{
		values: map[string]string{"token": "ghp_test"},
		handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
			if req.URL == apiBase+"/user/starred?per_page=100&page=1&sort=created" {
				return plugin.NetResponse{Status: 200, Body: starRepoJSON}, nil
			}
			return plugin.NetResponse{Status: 404, Body: "n/a"}, nil
		},
	}
	p := &Plugin{host: h, data: &fakeData{store: map[string]string{"kue02/krss": string(cached)}}}
	page, err := p.PullFavoriteScope(context.Background(), plugin.FavoriteScopePullRequest{ScopeKey: scopeRepos})
	require.NoError(t, err)
	require.Equal(t, "v9.9.9", page.Items[0].Stats.LatestRelease)
	for _, c := range h.calls {
		require.NotContains(t, c.URL, "/releases/latest")
	}
}

const platformRepoJSON = `[{
  "starred_at": "2026-12-30T10:00:00Z",
  "repo": {
    "id": 987,
    "name": "krss",
    "full_name": "kue02/krss",
    "html_url": "https://github.com/kue02/krss",
    "description": "cross-platform desktop",
    "language": "Go",
    "topics": ["cli"],
    "stargazers_count": 42,
    "owner": { "login": "kue02", "html_url": "https://github.com/kue02", "avatar_url": "https://avat.githubusercontent.com/u/1.png" },
    "pushed_at": "2026-12-30T12:00:00Z"
  }
}]`

const platformReleaseJSON = `{
  "tag_name": "v1.2.3",
  "html_url": "https://github.com/kue02/krss/releases/tag/v1.2.3",
  "published_at": "2026-12-20T00:00:00Z",
  "assets": [
    {"name": "krss-darwin-arm64.dmg", "content_type": "application/x-apple-diskimage"},
    {"name": "krss-linux-amd64.deb", "content_type": "application/x-debian-package"}
  ]
}`

func TestPullScopeRepos_PlatformsAndSavedAt(t *testing.T) {
	h := &fakeHost{
		values: map[string]string{"token": "ghp_test"},
		handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
			switch {
			case req.URL == apiBase+"/user/starred?per_page=100&page=1&sort=created":
				return plugin.NetResponse{Status: 200, Body: platformRepoJSON}, nil
			case req.URL == apiBase+"/repos/kue02/krss/releases/latest":
				return plugin.NetResponse{Status: 200, Body: platformReleaseJSON}, nil
			}
			return plugin.NetResponse{Status: 404, Body: "n/a"}, nil
		},
	}
	p := newPlugin(t, h)
	page, err := p.PullFavoriteScope(context.Background(), plugin.FavoriteScopePullRequest{ScopeKey: scopeRepos})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	item := page.Items[0]
	require.Equal(t, "2026-12-30T10:00:00Z", item.SavedAt)
	require.Equal(t, "2026-12-30T10:00:00Z", item.PublishedAt)
	require.Equal(t, "v1.2.3", item.Stats.LatestRelease)
	require.Equal(t, []string{"macos", "linux", "cli"}, item.Stats.Platforms)
}

func TestPullScopeRepos_CacheHitReusesPlatforms(t *testing.T) {
	cached, _ := json.Marshal(releaseCache{
		PushedAt:    "2026-12-30T12:00:00Z",
		Tag:         "v9.9.9",
		TagURL:      "https://x/y",
		PublishedAt: "2026-12-01T00:00:00Z",
		Platforms:   []string{"macos", "linux"},
	})
	h := &fakeHost{
		values: map[string]string{"token": "ghp_test"},
		handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
			if req.URL == apiBase+"/user/starred?per_page=100&page=1&sort=created" {
				return plugin.NetResponse{Status: 200, Body: platformRepoJSON}, nil
			}
			return plugin.NetResponse{Status: 404, Body: "n/a"}, nil
		},
	}
	p := &Plugin{host: h, data: &fakeData{store: map[string]string{"kue02/krss": string(cached)}}}
	page, err := p.PullFavoriteScope(context.Background(), plugin.FavoriteScopePullRequest{ScopeKey: scopeRepos})
	require.NoError(t, err)
	require.Equal(t, "v9.9.9", page.Items[0].Stats.LatestRelease)
	// 缓存命中复用 release 资产平台，叠加 topic cli 信号。
	require.Equal(t, []string{"macos", "linux", "cli"}, page.Items[0].Stats.Platforms)
	for _, c := range h.calls {
		require.NotContains(t, c.URL, "/releases/latest")
	}
}

func TestPullScopeGists(t *testing.T) {
	h := &fakeHost{
		values: map[string]string{"token": "ghp_test"},
		handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
			return plugin.NetResponse{Status: 200, Body: gistJSON}, nil
		},
	}
	p := newPlugin(t, h)
	page, err := p.PullFavoriteScope(context.Background(), plugin.FavoriteScopePullRequest{ScopeKey: scopeGists})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Contains(t, page.Items[0].Meta, "gist")
	require.Equal(t, model.FavoriteKindArticle, page.Items[0].Kind)
}

func TestPullFavorites_MissingToken(t *testing.T) {
	h := &fakeHost{values: map[string]string{}}
	p := newPlugin(t, h)
	_, err := p.PullFavorites(context.Background(), plugin.FavoritePullRequest{SourceID: sourceID})
	require.Equal(t, plugin.FavoriteErrorLoginRequired, plugin.AsFavoriteError(err).Code)
}

func TestPullScope_MissingToken(t *testing.T) {
	h := &fakeHost{values: map[string]string{}}
	p := newPlugin(t, h)
	_, err := p.PullFavoriteScope(context.Background(), plugin.FavoriteScopePullRequest{ScopeKey: scopeRepos})
	require.Equal(t, plugin.FavoriteErrorLoginRequired, plugin.AsFavoriteError(err).Code)
}

func TestRemoveFavorite_Repo(t *testing.T) {
	var req plugin.NetRequest
	h := &fakeHost{
		values: map[string]string{"token": "ghp_test"},
		handle: func(r plugin.NetRequest) (plugin.NetResponse, error) {
			req = r
			return plugin.NetResponse{Status: 204, Body: ""}, nil
		},
	}
	p := newPlugin(t, h)
	err := p.RemoveFavorite(context.Background(), sourceID, plugin.FavoriteRef{SourceID: sourceID, ItemID: "kue02/krss"})
	require.NoError(t, err)
	require.Equal(t, "DELETE", req.Method)
	require.Contains(t, req.URL, "/user/starred/kue02/krss")
}

func TestRemoveFavorite_Gist(t *testing.T) {
	var req plugin.NetRequest
	h := &fakeHost{
		values: map[string]string{"token": "ghp_test"},
		handle: func(r plugin.NetRequest) (plugin.NetResponse, error) {
			req = r
			return plugin.NetResponse{Status: 204, Body: ""}, nil
		},
	}
	p := newPlugin(t, h)
	err := p.RemoveFavorite(context.Background(), sourceID, plugin.FavoriteRef{
		SourceID: sourceID, Meta: `{"type":"gist","gist":"gist-1"}`,
	})
	require.NoError(t, err)
	require.Equal(t, "DELETE", req.Method)
	require.Contains(t, req.URL, "/gists/gist-1/star")
}

func TestResolveRepoReadme(t *testing.T) {
	h := &fakeHost{
		values: map[string]string{"token": "ghp_test"},
		handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
			return plugin.NetResponse{Status: 200, Body: "<h1>README</h1>"}, nil
		},
	}
	p := newPlugin(t, h)
	out, err := p.ResolveFavoriteContent(context.Background(), plugin.FavoriteContentRequest{ItemID: "kue02/krss"})
	require.NoError(t, err)
	require.Contains(t, out.Content, "<h1>README</h1>")
}

func TestResolveRepoReadme_Missing(t *testing.T) {
	h := &fakeHost{
		values: map[string]string{"token": "ghp_test"},
		handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
			return plugin.NetResponse{Status: 404, Body: "n/a"}, nil
		},
	}
	p := newPlugin(t, h)
	out, err := p.ResolveFavoriteContent(context.Background(), plugin.FavoriteContentRequest{ItemID: "kue02/krss"})
	require.NoError(t, err)
	require.Empty(t, out.Content)
}

const gistDetailJSON = `{
  "id": "gist-1",
  "description": "临时备忘",
  "html_url": "https://gist.github.com/kue02/gist-1",
  "updated_at": "2026-12-29T01:02:03Z",
  "owner": { "login": "kue02", "html_url": "https://github.com/kue02", "avatar_url": "https://avat.githubusercontent.com/u/2.png" },
  "files": {
    "main.go": { "filename": "main.go", "language": "Go", "content": "package main" }
  }
}`

func TestResolveGistContent(t *testing.T) {
	h := &fakeHost{
		values: map[string]string{"token": "ghp_test"},
		handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
			return plugin.NetResponse{Status: 200, Body: gistDetailJSON}, nil
		},
	}
	p := newPlugin(t, h)
	out, err := p.ResolveFavoriteContent(context.Background(), plugin.FavoriteContentRequest{
		ItemID: "gist-1", URL: "https://gist.github.com/kue02/gist-1",
	})
	require.NoError(t, err)
	require.Contains(t, out.Content, "main.go")
	require.Contains(t, out.Content, "package main")
}

func TestClassify(t *testing.T) {
	require.Equal(t, plugin.FavoriteErrorLoginRequired, classify(401, "bad token").Code)
	require.Equal(t, plugin.FavoriteErrorLoginRequired, classify(403, "forbidden").Code)
	require.Equal(t, plugin.FavoriteErrorNotFound, classify(404, "missing").Code)
	require.Equal(t, plugin.FavoriteErrorRateLimited, classify(429, "slow").Code)
	require.Equal(t, plugin.FavoriteErrorOther, classify(500, "boom").Code)
	require.Nil(t, classify(200, ""))
}

func TestClassifyResponseRetryAfter(t *testing.T) {
	// 429 带 Retry-After：回填相对秒数。
	resp := plugin.NetResponse{Status: 429, Headers: map[string]string{"retry-after": "42"}}
	fe := classifyResponse(resp, "slow")
	require.Equal(t, plugin.FavoriteErrorRateLimited, fe.Code)
	require.Equal(t, 42, fe.RetryAfterSeconds)

	// 429 未带冷却头：RetryAfterSeconds 保持 0。
	plain := classifyResponse(plugin.NetResponse{Status: 429}, "slow")
	require.Equal(t, plugin.FavoriteErrorRateLimited, plain.Code)
	require.Equal(t, 0, plain.RetryAfterSeconds)
}

func TestClassifyResponseRateLimitReset(t *testing.T) {
	// 403 且 X-RateLimit-Remaining=0 / Reset 在未来：归限流并按 Reset 换算等待秒数。
	reset := nowUnix() + 300
	resp := plugin.NetResponse{Status: 403, Headers: map[string]string{
		"x-ratelimit-remaining": "0",
		"x-ratelimit-reset":     strconv.FormatInt(reset, 10),
	}}
	fe := classifyResponse(resp, "rate exhausted")
	require.Equal(t, plugin.FavoriteErrorRateLimited, fe.Code)
	require.InDelta(t, 300, fe.RetryAfterSeconds, 2)

	// 403 无限流头：仍按登录失效处理，不带等待秒数。
	plain := classifyResponse(plugin.NetResponse{Status: 403}, "forbidden")
	require.Equal(t, plugin.FavoriteErrorLoginRequired, plain.Code)
	require.Equal(t, 0, plain.RetryAfterSeconds)
}

func TestFavoriteSources_Declared(t *testing.T) {
	p := newPlugin(t, &fakeHost{})
	sources := p.FavoriteSources()
	require.Len(t, sources, 1)
	require.Equal(t, sourceID, sources[0].ID)
	require.Equal(t, credentialSite, sources[0].CredentialSite)
	require.Equal(t, 40, sources[0].Order)
	require.True(t, sources[0].SupportsScopes)
	require.False(t, sources[0].SupportsPublicAccounts)

	inputs := sources[0].CredentialInputs
	require.Len(t, inputs, 1)
	in := inputs[0]
	require.Equal(t, "token", in.Field)
	require.True(t, in.Secret)
	require.False(t, in.Multiline)
	require.False(t, in.Required)
	require.Contains(t, in.Label, "PAT")
	require.Contains(t, in.Placeholder, "github_pat_")
	// 展示文案不得出现 Cookie 口径字样。
	for _, text := range []string{sources[0].CookieHint, in.Label, in.Placeholder, in.Help} {
		require.NotContains(t, strings.ToLower(text), "cookie")
	}
}

func TestPullScopeRepos_RateExhaustedKeepsItems(t *testing.T) {
	h := &fakeHost{
		values: map[string]string{"token": "ghp_test"},
		handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
			if req.URL == apiBase+"/user/starred?per_page=100&page=1&sort=created" {
				return plugin.NetResponse{Status: 200, Body: starRepoJSON}, nil
			}
			return plugin.NetResponse{
				Status:  429,
				Headers: map[string]string{"x-ratelimit-remaining": "0"},
				Body:    "rate limit",
			}, nil
		},
	}
	p := newPlugin(t, h)
	page, err := p.PullFavoriteScope(context.Background(), plugin.FavoriteScopePullRequest{ScopeKey: scopeRepos})
	require.NoError(t, err) // 限流耗尽只停止本轮补充，不整轮失败
	require.Len(t, page.Items, 1)
	require.Empty(t, page.Items[0].Stats.LatestRelease)
}

func TestFavoriteScopes_Declared(t *testing.T) {
	h := &fakeHost{values: map[string]string{"token": "ghp_test"}}
	p := newPlugin(t, h)
	list, err := p.FavoriteScopes(context.Background(), plugin.FavoriteScopeRequest{})
	require.NoError(t, err)
	require.Len(t, list.Scopes, 2)
	require.Equal(t, scopeRepos, list.Scopes[0].ScopeKey)
	require.Equal(t, scopeGists, list.Scopes[1].ScopeKey)
}
