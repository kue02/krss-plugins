package zhihufavorites

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/plugin"
)

// fakeHost 测试用宿主通道：由 handle 函数按请求给出响应；凭证可注入。
type fakeHost struct {
	handle     func(req plugin.NetRequest) (plugin.NetResponse, error)
	values     map[string]string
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

func (f *fakeHost) RSSHubConfig(_ context.Context) (plugin.RSSHubConfig, error) {
	return plugin.RSSHubConfig{BaseURL: "https://rsshub.example.com", AccessKey: ""}, nil
}

const validCookie = "z_c0=zzz-c0; d_c0=ddd-d0"

func mePayload() string {
	return `{"id":"100000001","url_token":"alice","name":"Alice"}`
}

func collectionsPayload() string {
	payload := map[string]any{
		"data": []any{
			map[string]any{"id": "col-1", "title": "我的收藏", "item_count": 3},
		},
	}
	raw, _ := json.Marshal(payload)
	return string(raw)
}

func collectionItemsPayload() string {
	item := map[string]any{
		"id": "item-1",
		"content": map[string]any{
			"type": "answer", "id": "ans-1", "title": "回答标题", "excerpt": "这是回答摘要",
			"question": map[string]any{"id": "q-1", "title": "问题标题"},
			"author":   map[string]any{"name": "Bob", "url_token": "bob"},
		},
		"created_time": 1735689600,
	}
	raw, _ := json.Marshal(map[string]any{"data": []any{item}, "paging": map[string]any{"is_end": true}})
	return string(raw)
}

func TestPullFavorites_ParsesPage(t *testing.T) {
	p := New(&fakeHost{
		values: map[string]string{"cookie": validCookie},
		handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
			switch {
			case req.URL == baseURL+"/api/v4/me":
				return plugin.NetResponse{Status: 200, Body: mePayload()}, nil
			case req.URL == baseURL+"/api/v4/collections?limit=20":
				return plugin.NetResponse{Status: 200, Body: collectionsPayload()}, nil
			default:
				return plugin.NetResponse{Status: 200, Body: collectionItemsPayload()}, nil
			}
		},
	})

	list, err := p.PullFavorites(context.Background(), plugin.FavoritePullRequest{SourceID: sourceID})
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	item := list.Items[0]
	require.Equal(t, "ans-1", item.ID)
	require.Equal(t, "https://www.zhihu.com/question/q-1/answer/ans-1", item.URL)
	require.Equal(t, "Bob", item.Author)
	require.Equal(t, "https://www.zhihu.com/people/bob", item.AuthorURL)
	require.True(t, list.Done)
}

func TestPullFavoriteScope_CollectionPage(t *testing.T) {
	var seenURL string
	p := New(&fakeHost{
		values: map[string]string{"cookie": validCookie},
		handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
			seenURL = req.URL
			return plugin.NetResponse{Status: 200, Body: collectionItemsPayload()}, nil
		},
	})

	page, err := p.PullFavoriteScope(context.Background(), plugin.FavoriteScopePullRequest{
		SourceID: sourceID,
		Meta:     `{"kind":"collection","collectionId":"col-1"}`,
	})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Contains(t, seenURL, "/api/v4/collections/col-1/items")
	require.False(t, page.HasMore)
}

func TestPullFavorites_MissingCookie(t *testing.T) {
	p := New(&fakeHost{values: map[string]string{}})
	_, err := p.PullFavorites(context.Background(), plugin.FavoritePullRequest{SourceID: sourceID})
	require.Error(t, err)
	require.Equal(t, plugin.FavoriteErrorLoginRequired, plugin.AsFavoriteError(err).Code)
}

func TestPullFavorites_MissingDc0(t *testing.T) {
	p := New(&fakeHost{values: map[string]string{"cookie": "z_c0=zzz"}})
	_, err := p.PullFavorites(context.Background(), plugin.FavoritePullRequest{SourceID: sourceID})
	require.Equal(t, plugin.FavoriteErrorLoginRequired, plugin.AsFavoriteError(err).Code)
}

func TestRemoveFavorite_CollectionDelete(t *testing.T) {
	var req plugin.NetRequest
	p := New(&fakeHost{
		values: map[string]string{"cookie": validCookie},
		handle: func(r plugin.NetRequest) (plugin.NetResponse, error) {
			req = r
			return plugin.NetResponse{Status: 200, Body: "{}"}, nil
		},
	})
	err := p.RemoveFavorite(context.Background(), sourceID, plugin.FavoriteRef{
		SourceID: sourceID,
		Meta:     `{"origin":"collection","contentType":"answer","contentId":"ans-1","collectionId":"col-1"}`,
	})
	require.NoError(t, err)
	require.Equal(t, "DELETE", req.Method)
	require.Contains(t, req.URL, "/collections/col-1/items/ans-1")
}

func TestRemoveFavorite_VoteUnvote(t *testing.T) {
	var req plugin.NetRequest
	p := New(&fakeHost{
		values: map[string]string{"cookie": validCookie},
		handle: func(r plugin.NetRequest) (plugin.NetResponse, error) {
			req = r
			return plugin.NetResponse{Status: 200, Body: "{}"}, nil
		},
	})
	err := p.RemoveFavorite(context.Background(), sourceID, plugin.FavoriteRef{
		SourceID: sourceID,
		Meta:     `{"origin":"vote","contentType":"article","contentId":"art-9"}`,
	})
	require.NoError(t, err)
	require.Equal(t, "POST", req.Method)
	require.Contains(t, req.URL, "/articles/art-9/voters")
	require.Contains(t, req.Body, `"vote":0`)
}

func TestRemoveFavorite_SegmentUnsupported(t *testing.T) {
	p := New(&fakeHost{values: map[string]string{"cookie": validCookie}})
	err := p.RemoveFavorite(context.Background(), sourceID, plugin.FavoriteRef{
		SourceID: sourceID,
		Meta:     `{"origin":"segment","contentType":"segment","contentId":"seg-1"}`,
	})
	require.Equal(t, plugin.FavoriteErrorOther, plugin.AsFavoriteError(err).Code)
}

func TestParsePublicAccount_Link(t *testing.T) {
	p := New(&fakeHost{})
	spec, err := p.ParseFavoritePublicAccount(context.Background(), sourceID, "https://www.zhihu.com/people/bob", "Bob")
	require.NoError(t, err)
	require.Equal(t, "zhihu:bob", spec.ID)
	require.Equal(t, "bob", spec.UID)
	require.Equal(t, "Bob", spec.Name)
	require.Equal(t, "/zhihu/people/activities/bob", spec.Routes[0])
}

func TestParsePublicAccount_RawToken(t *testing.T) {
	p := New(&fakeHost{})
	spec, err := p.ParseFavoritePublicAccount(context.Background(), sourceID, "bob-token", "")
	require.NoError(t, err)
	require.Equal(t, "bob-token", spec.UID)
	require.Equal(t, "@bob-token", spec.Label)
	require.Equal(t, "/zhihu/people/activities/bob-token", spec.Routes[0])
}

func TestParsePublicAccount_Collection(t *testing.T) {
	p := New(&fakeHost{})
	spec, err := p.ParseFavoritePublicAccount(context.Background(), sourceID, "https://www.zhihu.com/collection/12345", "")
	require.NoError(t, err)
	require.Equal(t, "12345", spec.UID)
	require.Equal(t, "/zhihu/collection/12345", spec.Routes[0])
}

func TestFetchPublic_FallbackRSSHub(t *testing.T) {
	var rsshubURL string
	p := New(&fakeHost{
		values: map[string]string{"cookie": validCookie},
		handle: func(r plugin.NetRequest) (plugin.NetResponse, error) {
			if strings.Contains(r.URL, "/api/v4/people/") {
				return plugin.NetResponse{Status: 403, Body: "risk"}, nil
			}
			rsshubURL = r.URL
			body := `<?xml version="1.0"?><rss><channel><title>知乎</title><item>` +
				`<title>回答标题</title><link>https://www.zhihu.com/question/1/answer/1</link>` +
				`<description>正文片段</description></item></channel></rss>`
			return plugin.NetResponse{Status: 200, Body: body}, nil
		},
	})
	list, err := p.FetchFavoritePublicAccount(context.Background(), sourceID,
		plugin.FavoritePublicAccountSpec{UID: "12345", Routes: []string{"/zhihu/collection/12345"}})
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	require.Contains(t, rsshubURL, "/zhihu/collection/12345")
	require.Contains(t, list.Warnings[0], "回退 RSSHub")
}

func TestParseZhihuActivityTitle(t *testing.T) {
	actor, action, title, ok := parseZhihuActivityTitle("张三 赞同了回答：如何看待某个问题")
	require.True(t, ok)
	require.Equal(t, "张三", actor)
	require.Equal(t, "赞同了回答", action)
	require.Equal(t, "如何看待某个问题", title)

	// 标题混入 HTML 标签：截掉 < 之后部分再匹配。
	_, _, _, ok2 := parseZhihuActivityTitle("李四 收藏了回答：<a href=\"/x\">链接</a>")
	require.True(t, ok2)

	// 无法解析动作 / 作者为空。
	_, _, _, ok3 := parseZhihuActivityTitle("")
	require.False(t, ok3)
	_, _, _, ok4 := parseZhihuActivityTitle("评论了：某条评论")
	require.False(t, ok4)

	folder, supported := zhihuActivityFolder("赞同了回答")
	require.Equal(t, "公开赞同", folder)
	require.True(t, supported)
	folder2, supported2 := zhihuActivityFolder("收藏了文章")
	require.Equal(t, "公开收藏", folder2)
	require.True(t, supported2)
	_, supported3 := zhihuActivityFolder("关注了问题")
	require.False(t, supported3)
}

func TestFetchPublic_ActivitiesRSSHub(t *testing.T) {
	p := New(&fakeHost{
		values: map[string]string{"cookie": validCookie},
		handle: func(r plugin.NetRequest) (plugin.NetResponse, error) {
			body := `<?xml version="1.0"?><rss><channel><title>知乎动态</title>` +
				`<item><title>张三 赞同了回答：如何看待某个问题</title>` +
				`<link>https://www.zhihu.com/question/1/answer/1001</link><description>正文</description></item>` +
				`<item><title>张三 关注了问题：某问题</title>` +
				`<link>https://www.zhihu.com/question/1</link><description>正文</description></item>` +
				`<item><title>张三 回答了问题：如何看待另一个问题</title>` +
				`<link>https://www.zhihu.com/question/2/answer/2002</link><description>正文</description></item>` +
				`</channel></rss>`
			return plugin.NetResponse{Status: 200, Body: body}, nil
		},
	})
	list, err := p.FetchFavoritePublicAccount(context.Background(), sourceID,
		plugin.FavoritePublicAccountSpec{UID: "12345", Routes: []string{"/zhihu/people/activities/12345"}})
	require.NoError(t, err)
	// 赞同入库；关注/回答（公开动态）跳过。
	require.Len(t, list.Items, 1)
	require.Equal(t, "如何看待某个问题", list.Items[0].Title)
	require.Equal(t, "公开赞同", list.Items[0].FeedTitle)
	require.Equal(t, "张三", list.Items[0].Author)
}

func TestClassify_LoginRequired(t *testing.T) {
	require.Equal(t, plugin.FavoriteErrorLoginRequired, classify(401, "").Code)
	require.Equal(t, plugin.FavoriteErrorLoginRequired, classify(403, `{"error":{"code":40353}}`).Code)
}

func TestClassify_RiskControl(t *testing.T) {
	require.Equal(t, plugin.FavoriteErrorRiskControl, classify(403, `{"error":{"code":40352}}`).Code)
}

func TestResolveFavoriteContent_AnswerHTML(t *testing.T) {
	var seenURL string
	p := New(&fakeHost{
		values: map[string]string{"cookie": validCookie},
		handle: func(req plugin.NetRequest) (plugin.NetResponse, error) {
			seenURL = req.URL
			return plugin.NetResponse{Status: 200, Body: `{"content":"<p>正文段落</p>"}`}, nil
		},
	})
	out, err := p.ResolveFavoriteContent(context.Background(), plugin.FavoriteContentRequest{
		SourceID: sourceID,
		URL:      "https://www.zhihu.com/question/123/answer/456",
	})
	require.NoError(t, err)
	require.Contains(t, out.Content, "<p>正文段落</p>")
	require.Contains(t, seenURL, "/api/v4/answers/456")
}

func TestResolveFavoriteContent_UnsupportedURL(t *testing.T) {
	p := New(&fakeHost{values: map[string]string{"cookie": validCookie}})
	_, err := p.ResolveFavoriteContent(context.Background(), plugin.FavoriteContentRequest{
		SourceID: sourceID, URL: "https://www.zhihu.com/explore",
	})
	require.Equal(t, plugin.FavoriteErrorOther, plugin.AsFavoriteError(err).Code)
}

func TestFavoriteSources_Declared(t *testing.T) {
	p := New(&fakeHost{})
	sources := p.FavoriteSources()
	require.Len(t, sources, 1)
	require.Equal(t, sourceID, sources[0].ID)
	require.Equal(t, zhihuSite, sources[0].CredentialSite)
	require.True(t, sources[0].SupportsScopes)
	require.True(t, sources[0].SupportsPublicAccounts)
}
