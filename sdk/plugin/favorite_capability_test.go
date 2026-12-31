package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

type fakeFavoritePlugin struct {
	pullErr error
	removed []FavoriteRef
}

func (fakeFavoritePlugin) Meta() Meta                          { return Meta{ID: "fav"} }
func (fakeFavoritePlugin) Actions() []Action                   { return nil }
func (fakeFavoritePlugin) SettingsSections() []SettingsSection { return nil }
func (fakeFavoritePlugin) EntryProcessors() []EntryProcessor   { return nil }
func (fakeFavoritePlugin) FetchClassifiers() []FetchClassifier { return nil }

func (fakeFavoritePlugin) FavoriteSources() []FavoriteSourceDescriptor {
	return []FavoriteSourceDescriptor{{ID: "stars", Label: "GitHub 星标", CredentialSite: "github.com", SupportsScopes: true, SupportsPublicAccounts: true}}
}

func (f *fakeFavoritePlugin) PullFavorites(_ context.Context, req FavoritePullRequest) (FavoriteList, error) {
	if f.pullErr != nil {
		return FavoriteList{}, f.pullErr
	}
	return FavoriteList{
		Items:      []FavoriteItem{{ID: "o/r", Title: "o/r", URL: "https://github.com/o/r", Stats: &FavoriteStats{Language: "Go", HasStars: true, Stars: 12}}},
		NextCursor: "c2", Truncated: true, Warnings: []string{"w"},
	}, nil
}

func (f *fakeFavoritePlugin) RemoveFavorite(_ context.Context, _ string, ref FavoriteRef) error {
	f.removed = append(f.removed, ref)
	return nil
}

func (fakeFavoritePlugin) FavoriteScopes(_ context.Context, _ FavoriteScopeRequest) (FavoriteScopeList, error) {
	return FavoriteScopeList{Scopes: []FavoriteScopeDesc{{ScopeKey: "repos", Title: "星标仓库", Total: 3}}, Complete: true}, nil
}

func (fakeFavoritePlugin) PullFavoriteScope(_ context.Context, req FavoriteScopePullRequest) (FavoriteScopePage, error) {
	return FavoriteScopePage{Items: []FavoriteItem{{ID: "1", Title: req.ScopeKey}}, HasMore: true, NextCursor: req.Cursor + "!"}, nil
}

func (fakeFavoritePlugin) ResolveFavoriteContent(_ context.Context, req FavoriteContentRequest) (FavoriteContent, error) {
	return FavoriteContent{Content: "<p>" + req.ItemID + "</p>", AudioURL: "https://a.example/x.mp3"}, nil
}

func (fakeFavoritePlugin) ParseFavoritePublicAccount(_ context.Context, _, input, label string) (FavoritePublicAccountSpec, error) {
	return FavoritePublicAccountSpec{ID: "pub_x", Input: input, Label: label, Routes: []string{"/bilibili/user/fav/1"}}, nil
}

func (fakeFavoritePlugin) RefreshFavoritePublicAccount(_ context.Context, _ string, account FavoritePublicAccountSpec) (FavoritePublicAccountSpec, error) {
	account.Name = "刷新后"
	return account, nil
}

func (fakeFavoritePlugin) FetchFavoritePublicAccount(_ context.Context, _ string, account FavoritePublicAccountSpec) (FavoriteList, error) {
	return FavoriteList{Items: []FavoriteItem{{ID: account.ID}}, Done: true}, nil
}

func TestFavoriteCapability_AutoDispatch(t *testing.T) {
	ctx := context.Background()
	p := &fakeFavoritePlugin{}
	host, err := NewCapabilityHost(ctx, p, "fav")
	require.NoError(t, err)
	require.ElementsMatch(t, []string{PermissionFavoritesSync, PermissionFavoritesWrite}, host.Keys())

	dispatch := func(key, payload string) map[string]any {
		res, err := host.Dispatch(ctx, CapabilityRequest{Key: key, Payload: json.RawMessage(payload)})
		require.NoError(t, err)
		out := map[string]any{}
		require.NoError(t, json.Unmarshal(res.Payload, &out))
		return out
	}

	pull := dispatch(PermissionFavoritesSync, `{"op":"pull","sourceId":"stars","accountId":"acc1","cursor":"c1"}`)
	require.Equal(t, "c2", pull["nextCursor"])
	require.Equal(t, true, pull["truncated"])
	items := pull["items"].([]any)
	require.Len(t, items, 1)
	first := items[0].(map[string]any)
	require.Equal(t, "Go", first["stats"].(map[string]any)["language"])

	scopes := dispatch(PermissionFavoritesSync, `{"op":"scopes","sourceId":"stars"}`)
	require.Equal(t, true, scopes["complete"])
	page := dispatch(PermissionFavoritesSync, `{"op":"scope_page","sourceId":"stars","scopeKey":"repos","cursor":"p1"}`)
	require.Equal(t, "p1!", page["nextCursor"])
	content := dispatch(PermissionFavoritesSync, `{"op":"content","sourceId":"stars","itemId":"i1"}`)
	require.Equal(t, "<p>i1</p>", content["content"])
	require.Equal(t, "https://a.example/x.mp3", content["audioUrl"])

	parsed := dispatch(PermissionFavoritesWrite, `{"op":"parse_public_account","sourceId":"bilibili","input":"123","label":"主页"}`)
	require.Equal(t, "pub_x", parsed["account"].(map[string]any)["id"])
	refreshed := dispatch(PermissionFavoritesSync, `{"op":"refresh_public_account","sourceId":"bilibili","account":{"id":"pub_x","name":"旧"}}`)
	require.Equal(t, "刷新后", refreshed["account"].(map[string]any)["name"])
	fetched := dispatch(PermissionFavoritesSync, `{"op":"fetch_public_account","sourceId":"bilibili","account":{"id":"pub_x"}}`)
	require.Equal(t, true, fetched["done"])

	dispatch(PermissionFavoritesWrite, `{"op":"remove","sourceId":"stars","ref":{"itemId":"o/r","accountId":"acc1","meta":"m"}}`)
	require.Len(t, p.removed, 1)
	require.Equal(t, "o/r", p.removed[0].ItemID)
	require.Equal(t, "acc1", p.removed[0].AccountID)
	require.Equal(t, "m", p.removed[0].Meta)

	// 结构化错误：FavoriteError 原样进 payload.error，其它错误归 other。
	p.pullErr = NewFavoriteError(FavoriteErrorRateLimited, "限流", 60)
	failed := dispatch(PermissionFavoritesSync, `{"op":"pull","sourceId":"stars"}`)
	fe := failed["error"].(map[string]any)
	require.Equal(t, FavoriteErrorRateLimited, fe["code"])
	require.EqualValues(t, 60, fe["retryAfterSeconds"])
	p.pullErr = errors.New("boom")
	other := dispatch(PermissionFavoritesSync, `{"op":"pull","sourceId":"stars"}`)
	require.Equal(t, FavoriteErrorOther, other["error"].(map[string]any)["code"])
	unknown := dispatch(PermissionFavoritesSync, `{"op":"nope"}`)
	require.Equal(t, FavoriteErrorOther, unknown["error"].(map[string]any)["code"])
}

func TestFavoriteRemote_RoundTrip(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/meta", func(w http.ResponseWriter, _ *http.Request) {
		testWriteJSON(w, map[string]any{"id": "fav-ext", "favoriteSources": []FavoriteSourceDescriptor{{ID: "stars", Label: "星标", SupportsScopes: true, SupportsPublicAccounts: true}}})
	})
	mux.HandleFunc(RouteCapabilities, func(w http.ResponseWriter, r *http.Request) {
		key := testLastSegment(r.URL.Path)
		var env struct {
			Payload map[string]any `json:"payload"`
		}
		_ = json.NewDecoder(r.Body).Decode(&env)
		op, _ := env.Payload["op"].(string)
		switch {
		case key == PermissionFavoritesSync && op == "pull":
			if env.Payload["sourceId"] == "bad" {
				testWriteJSON(w, CapabilityResult{Payload: json.RawMessage(`{"error":{"code":"risk_control","message":"风控","retryAfterSeconds":30}}`)})
				return
			}
			testWriteJSON(w, CapabilityResult{Payload: json.RawMessage(`{"items":[{"id":"a","title":"A","url":"https://x/a","stats":{"language":"Go","hasStars":true,"stars":5}}],"done":true,"warnings":["w1"]}`)})
		case key == PermissionFavoritesSync && op == "scopes":
			testWriteJSON(w, CapabilityResult{Payload: json.RawMessage(`{"scopes":[{"scopeKey":"repos","title":"仓库"}],"complete":true}`)})
		case key == PermissionFavoritesSync && op == "scope_page":
			testWriteJSON(w, CapabilityResult{Payload: json.RawMessage(`{"items":[{"id":"r1","title":"R1"}],"hasMore":true,"nextCursor":"n2","total":2}`)})
		case key == PermissionFavoritesSync && op == "content":
			testWriteJSON(w, CapabilityResult{Payload: json.RawMessage(`{"content":"<p>hi</p>","durationSeconds":12.5}`)})
		case key == PermissionFavoritesWrite && op == "remove":
			testWriteJSON(w, CapabilityResult{Payload: json.RawMessage(`{}`)})
		case key == PermissionFavoritesWrite && op == "parse_public_account":
			testWriteJSON(w, CapabilityResult{Payload: json.RawMessage(`{"account":{"id":"pub_1","routes":["/r"]}}`)})
		default:
			testWriteJSON(w, CapabilityResult{Payload: json.RawMessage(`{"error":{"code":"other","message":"unsupported"}}`)})
		}
	})
	env := startExtPlugin(t, mux)
	ctx := context.Background()
	require.Len(t, env.p.FavoriteSources(), 1)

	list, err := env.p.PullFavorites(ctx, FavoritePullRequest{SourceID: "stars", AccountID: "acc", Cursor: "c"})
	require.NoError(t, err)
	require.True(t, list.Done)
	require.Equal(t, []string{"w1"}, list.Warnings)
	require.Len(t, list.Items, 1)
	require.Equal(t, 5, list.Items[0].Stats.Stars)

	_, err = env.p.PullFavorites(ctx, FavoritePullRequest{SourceID: "bad"})
	var fe *FavoriteError
	require.ErrorAs(t, err, &fe)
	require.Equal(t, FavoriteErrorRiskControl, fe.Code)
	require.Equal(t, 30, fe.RetryAfterSeconds)

	scopes, err := env.p.FavoriteScopes(ctx, FavoriteScopeRequest{SourceID: "stars"})
	require.NoError(t, err)
	require.Equal(t, "repos", scopes.Scopes[0].ScopeKey)
	page, err := env.p.PullFavoriteScope(ctx, FavoriteScopePullRequest{SourceID: "stars", ScopeKey: "repos"})
	require.NoError(t, err)
	require.True(t, page.HasMore)
	require.Equal(t, 2, page.Total)
	cb, err := env.p.ResolveFavoriteContent(ctx, FavoriteContentRequest{SourceID: "stars", ItemID: "a"})
	require.NoError(t, err)
	require.Equal(t, "<p>hi</p>", cb.Content)
	require.Equal(t, 12.5, cb.DurationSeconds)
	require.NoError(t, env.p.RemoveFavorite(ctx, "stars", FavoriteRef{ItemID: "a"}))
	acc, err := env.p.ParseFavoritePublicAccount(ctx, "bilibili", "123", "")
	require.NoError(t, err)
	require.Equal(t, "pub_1", acc.ID)
}
