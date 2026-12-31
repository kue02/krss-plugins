package bilibilifavorites

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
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
func (f *fakeHost) RSSHubConfig(_ context.Context) (plugin.RSSHubConfig, error) {
	return plugin.RSSHubConfig{BaseURL: "https://rsshub.example.com", AccessKey: ""}, nil
}

const cookie = "SESSDATA=abc123; bili_jct=csrf; DedeUserID=100"

func TestExtractBiliUID(t *testing.T) {
	require.Equal(t, "10086", extractBiliUID("https://space.bilibili.com/10086"))
	require.Equal(t, "10086", extractBiliUID("10086"))
	require.Equal(t, "", extractBiliUID("https://github.com/kue02"))
}

func TestMediaToItem(t *testing.T) {
	var media biliMedia
	raw := `{
		"id": 99, "bvid": "BV1xx", "title": "视频标题", "cover": "i0.hdslb.com/cover.jpg",
		"intro": "简介", "upper": {"mid": 10, "name": "UP"}, "pubtime": 1700000000,
		"fav_time": 1700000123, "type": 2
	}`
	require.NoError(t, json.Unmarshal([]byte(raw), &media))
	item := mediaToItem(5, "默认收藏夹", "owned", media)
	require.Equal(t, "5:2:99", item.ID)
	require.Equal(t, "视频标题", item.Title)
	require.Equal(t, "https://www.bilibili.com/video/BV1xx", item.URL)
	require.Equal(t, "UP", item.Author)
	require.Equal(t, "https://space.bilibili.com/10", item.AuthorURL)
	require.Equal(t, "默认收藏夹", item.FeedTitle)
	require.Equal(t, "2023-11-14T22:15:23Z", item.SavedAt)
}

func TestBiliError(t *testing.T) {
	require.Equal(t, plugin.FavoriteErrorLoginRequired, biliError(-101, "expired").Code)
	require.Equal(t, plugin.FavoriteErrorRiskControl, biliError(-799, "risk").Code)
	require.Equal(t, plugin.FavoriteErrorNotFound, biliError(404, "nope").Code)
	require.Nil(t, biliError(0, ""))
}

func TestBilibiliStatusError(t *testing.T) {
	require.Equal(t, plugin.FavoriteErrorRiskControl, bilibiliStatusError(412).Code)
	require.Equal(t, plugin.FavoriteErrorRiskControl, bilibiliStatusError(403).Code)
	require.Equal(t, plugin.FavoriteErrorLoginRequired, bilibiliStatusError(401).Code)
	require.Equal(t, plugin.FavoriteErrorRateLimited, bilibiliStatusError(429).Code)
	require.Nil(t, bilibiliStatusError(200))
}

func TestDecodeStatusError(t *testing.T) {
	// 412 风控：先按传输层拦截，不再解信封。
	resp := plugin.NetResponse{Status: 412, Body: `{"code":0}`}
	_, fe := decode(resp)
	require.Equal(t, plugin.FavoriteErrorRiskControl, fe.Code)

	// 200 + 信封 code 0：正常出数据。
	ok := plugin.NetResponse{Status: 200, Body: `{"code":0,"data":{}}`}
	data, fe2 := decode(ok)
	require.Nil(t, fe2)
	require.NotNil(t, data)
}

func TestPullFavoriteScope_FolderPage(t *testing.T) {
	var req plugin.NetRequest
	p := New(&fakeHost{
		values: map[string]string{"cookie": cookie},
		handle: func(r plugin.NetRequest) (plugin.NetResponse, error) {
			req = r
			body := `{
				"code": 0,
				"data": {
					"info": {"title": "默认收藏夹"},
					"has_more": false,
					"count": 1,
					"medias": [{
						"id": 99, "bvid": "BV1xx", "title": "视频标题", "cover": "c.jpg",
						"intro": "简介", "upper": {"mid": 10, "name": "UP"}, "pubtime": 1700000000, "type": 2
					}]
				}
			}`
			return plugin.NetResponse{Status: 200, Body: body}, nil
		},
	})
	page, err := p.PullFavoriteScope(context.Background(), plugin.FavoriteScopePullRequest{
		SourceID: sourceID,
		ScopeKey: "5",
		Meta:     `{"kind":"owned","folderId":5,"folderTitle":"默认收藏夹"}`,
	})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.False(t, page.HasMore)
	require.Contains(t, req.URL, "/x/v3/fav/resource/list")
}

func TestFavoriteScopes_RequiresCookie(t *testing.T) {
	p := New(&fakeHost{values: map[string]string{}})
	_, err := p.FavoriteScopes(context.Background(), plugin.FavoriteScopeRequest{SourceID: sourceID})
	require.Equal(t, plugin.FavoriteErrorLoginRequired, plugin.AsFavoriteError(err).Code)
}

func TestRemoveFavorite_Success(t *testing.T) {
	var req plugin.NetRequest
	p := New(&fakeHost{
		values: map[string]string{"cookie": cookie},
		handle: func(r plugin.NetRequest) (plugin.NetResponse, error) {
			req = r
			return plugin.NetResponse{Status: 200, Body: `{"code":0,"message":"0"}`}, nil
		},
	})
	err := p.RemoveFavorite(context.Background(), sourceID, plugin.FavoriteRef{
		SourceID: sourceID,
		Meta:     `{"folderId":5,"aid":99,"type":2,"kind":"owned"}`,
	})
	require.NoError(t, err)
	require.Equal(t, "POST", req.Method)
	require.Contains(t, req.URL, "/x/v3/fav/resource/batch-del")
	require.Contains(t, req.Body, "resources=99%3A2")
	require.Contains(t, req.Body, "csrf=csrf")
}

func TestParsePublicAccount(t *testing.T) {
	p := New(&fakeHost{})
	spec, err := p.ParseFavoritePublicAccount(context.Background(), sourceID, "https://space.bilibili.com/10086", "")
	require.NoError(t, err)
	require.Equal(t, "bilibili:10086", spec.ID)
	require.Equal(t, "10086", spec.UID)
}

func TestFetchPublic_FallbackRSSHub(t *testing.T) {
	var rsshubURL string
	p := New(&fakeHost{
		values: map[string]string{},
		handle: func(r plugin.NetRequest) (plugin.NetResponse, error) {
			if strings.Contains(r.URL, "/x/v3/fav/folder/created/list-all") {
				return plugin.NetResponse{Status: 500, Body: "upstream fail"}, nil
			}
			rsshubURL = r.URL
			body := `<?xml version="1.0"?><rss><channel><title>UP</title><item>` +
				`<title>视频 A</title><link>https://www.bilibili.com/video/BV1abc</link>` +
				`<description><img src="cover.jpg"/>简介文字</description></item></channel></rss>`
			return plugin.NetResponse{Status: 200, Body: body}, nil
		},
	})
	list, err := p.FetchFavoritePublicAccount(context.Background(), sourceID, plugin.FavoritePublicAccountSpec{UID: "10086"})
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	require.Equal(t, "视频 A", list.Items[0].Title)
	require.Contains(t, rsshubURL, "/bilibili/user/fav/10086")
	require.Contains(t, list.Warnings[0], "回退 RSSHub")
}

func TestFetchPublic_DirectSuccess(t *testing.T) {
	p := New(&fakeHost{
		values: map[string]string{},
		handle: func(r plugin.NetRequest) (plugin.NetResponse, error) {
			if strings.Contains(r.URL, "/x/v3/fav/folder/created/list-all") {
				return plugin.NetResponse{Status: 200, Body: `{"code":0,"data":{"list":[{"id":7,"title":"收藏夹","media_count":1}]}}`}, nil
			}
			return plugin.NetResponse{Status: 200, Body: `{"code":0,"data":{"info":{"title":"收藏夹"},"has_more":false,"count":1,"medias":[{"id":99,"bvid":"BV1xx","title":"视频","cover":"c.jpg","intro":"简介","upper":{"mid":10,"name":"UP"},"pubtime":1700000000,"type":2}]}}`}, nil
		},
	})
	list, err := p.FetchFavoritePublicAccount(context.Background(), sourceID, plugin.FavoritePublicAccountSpec{UID: "10086"})
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
}
