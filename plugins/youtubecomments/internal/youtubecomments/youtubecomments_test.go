package youtubecomments_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss-plugins/plugins/youtubecomments/internal/youtubecomments"
	"github.com/kue02/krss/sdk/plugin"
)

// fakeHost 测试用宿主网络通道：记录每次请求，按 fn 回桩。
type fakeHost struct {
	calls []plugin.NetRequest
	fn    func(req plugin.NetRequest) (plugin.NetResponse, error)
}

func (f *fakeHost) Net(ctx context.Context, req plugin.NetRequest) (plugin.NetResponse, error) {
	f.calls = append(f.calls, req)
	return f.fn(req)
}

func decode(t *testing.T, raw string) map[string]any {
	t.Helper()
	var out map[string]any
	require.NoError(t, json.Unmarshal([]byte(raw), &out))
	return out
}

// videoResp 首屏响应：排序菜单 Top/Newest + 评论总数 + 入口 token。
const videoResp = `{
  "commentsHeaderRenderer": {"countText": {"runs": [{"text": "1,234 条评论"}]}},
  "sortFilterSubMenuRenderer": {"subMenuItems": [
    {"title": {"simpleText": "Top comments"}, "serviceEndpoint": {"continuationCommand": {"token": "top-token"}}},
    {"title": {"simpleText": "Newest first"}, "serviceEndpoint": {"continuationCommand": {"token": "newest-token"}}}
  ]},
  "commentsEntryPointHeaderRenderer": {"continuationEndpoint": {"continuationCommand": {"token": "entry-point-token"}}}
}`

// hotPageResp 首屏评论页：legacy 线程 + modern 线程 + 下一页 continuation。
const hotPageResp = `{
  "onResponseReceivedEndpoints": [{"appendContinuationItemsAction": {"continuationItems": [
    {"commentThreadRenderer": {"comment": {"commentRenderer": {
      "commentId": "legacy-1",
      "authorText": {"runs": [{"text": "Legacy Author"}]},
      "authorThumbnail": {"thumbnails": [{"url": "https://ytimg.com/l1.png"}, {"url": "https://ytimg.com/l2.png"}]},
      "contentText": {"simpleText": "legacy 正文\n第二行"},
      "publishedTimeText": {"simpleText": "2 小时前"},
      "voteCount": {"simpleText": "42"},
      "authorEndpoint": {"browseEndpoint": {"canonicalBaseUrl": "/@legacy-handle", "browseId": "UCFakeLegacy"}}
    }}, "replies": {"commentRepliesRenderer": {"contents": [{"continuationItemRenderer": {"continuationEndpoint": {"continuationCommand": {"token": "reply-token-1"}}}}]}}}},
    {"commentThreadRenderer": {"commentViewModel": {"commentViewModel": {"commentKey": "modern-key-1"}}}},
    {"continuationItemRenderer": {"continuationEndpoint": {"continuationCommand": {"token": "next-token"}}}}
  ]}}],
  "frameworkUpdates": {"entityBatchUpdate": {"mutations": [
    {"payload": {"commentEntityPayload": {"key": "modern-key-1", "properties": {"commentId": "modern-1", "content": {"content": "modern 正文"}, "publishedTime": "3 天前"}, "author": {"displayName": "Modern Author", "avatarThumbnailUrl": "https://ytimg.com/mod.png", "channelId": "UCmodernchannel"}, "toolbar": {"likeCountNotliked": "12"}}}}
  ]}}
}`

// replyPageResp 楼中楼回复页：一条回复 + 下一页 continuation。
const replyPageResp = `{
  "onResponseReceivedEndpoints": [{"appendContinuationItemsAction": {"continuationItems": [
    {"commentRenderer": {
      "commentId": "reply-1",
      "authorText": {"simpleText": "Reply Author"},
      "contentText": {"simpleText": "回复正文"},
      "publishedTimeText": {"simpleText": "1 分钟前"},
      "voteCount": {"simpleText": "3"},
      "authorEndpoint": {"browseEndpoint": {"browseId": "UCreplychan"}}
    }},
    {"continuationItemRenderer": {"continuationEndpoint": {"continuationCommand": {"token": "reply-next-token"}}}}
  ]}}]
}`

func respBody(status int, body string) plugin.NetResponse {
	return plugin.NetResponse{Status: status, Body: body, ContentType: "application/json"}
}

func target(url string) plugin.CommentTarget {
	return plugin.CommentTarget{URL: url, FeedID: "7"}
}

func TestCommentProviders(t *testing.T) {
	p := youtubecomments.NewPlugin(nil)
	infos := p.CommentProviders()
	require.Len(t, infos, 1)
	require.Equal(t, "youtubecomments", infos[0].ID)
	require.Equal(t, "YouTube 评论", infos[0].Label)
	require.Equal(t, []string{"youtube.com", "youtu.be"}, infos[0].Hosts)
	require.Equal(t, []string{"hot", "new"}, infos[0].Sorts)
}

func TestListCommentsHot(t *testing.T) {
	host := &fakeHost{fn: func(req plugin.NetRequest) (plugin.NetResponse, error) {
		var body map[string]any
		require.NoError(t, json.Unmarshal([]byte(req.Body), &body))
		if _, ok := body["videoId"]; ok {
			return respBody(200, videoResp), nil
		}
		return respBody(200, hotPageResp), nil
	}}
	p := youtubecomments.NewPlugin(host)

	page, err := p.ListComments(context.Background(), plugin.CommentListRequest{
		Target: target("https://www.youtube.com/watch?v=abcdefghijk"),
	})
	require.NoError(t, err)
	require.Equal(t, 1234, page.Total)
	require.Equal(t, "hot", page.Sort)
	require.Len(t, page.Items, 2)
	require.Equal(t, "next-token", page.NextCursor)
	require.True(t, page.HasMore)

	legacy := page.Items[0]
	require.Equal(t, "legacy-1", legacy.ID)
	require.Equal(t, "Legacy Author", legacy.Author.Name)
	require.Equal(t, "https://ytimg.com/l2.png", legacy.Author.AvatarURL)
	require.Equal(t, "https://www.youtube.com/@legacy-handle", legacy.Author.ProfileURL)
	require.Equal(t, "legacy 正文\n第二行", legacy.Content)
	require.Equal(t, "2 小时前", legacy.CreatedAtText)
	require.Equal(t, "42", legacy.LikeText)
	require.Equal(t, 42, legacy.LikeCount)
	require.Equal(t, "reply-token-1", legacy.RepliesCursor)

	modern := page.Items[1]
	require.Equal(t, "modern-1", modern.ID)
	require.Equal(t, "Modern Author", modern.Author.Name)
	require.Equal(t, "https://ytimg.com/mod.png", modern.Author.AvatarURL)
	require.Equal(t, "https://www.youtube.com/channel/UCmodernchannel", modern.Author.ProfileURL)
	require.Equal(t, "modern 正文", modern.Content)
	require.Equal(t, "3 天前", modern.CreatedAtText)
	require.Equal(t, "12", modern.LikeText)
	require.Equal(t, 12, modern.LikeCount)

	// 首屏 videoId 请求 → 排序 token 翻页请求。
	require.Len(t, host.calls, 2)
	var first, second map[string]any
	require.NoError(t, json.Unmarshal([]byte(host.calls[0].Body), &first))
	require.NoError(t, json.Unmarshal([]byte(host.calls[1].Body), &second))
	require.Equal(t, "abcdefghijk", first["videoId"])
	require.Equal(t, "top-token", second["continuation"])
}

func TestListCommentsNewest(t *testing.T) {
	host := &fakeHost{fn: func(req plugin.NetRequest) (plugin.NetResponse, error) {
		var body map[string]any
		require.NoError(t, json.Unmarshal([]byte(req.Body), &body))
		if _, ok := body["videoId"]; ok {
			return respBody(200, videoResp), nil
		}
		return respBody(200, hotPageResp), nil
	}}
	p := youtubecomments.NewPlugin(host)

	page, err := p.ListComments(context.Background(), plugin.CommentListRequest{
		Target: target("https://youtu.be/abcdefghijk"),
		Sort:   "new",
	})
	require.NoError(t, err)
	require.Equal(t, "new", page.Sort)
	require.Len(t, host.calls, 2)
	var second map[string]any
	require.NoError(t, json.Unmarshal([]byte(host.calls[1].Body), &second))
	require.Equal(t, "newest-token", second["continuation"])
}

func TestListCommentsPagination(t *testing.T) {
	host := &fakeHost{fn: func(req plugin.NetRequest) (plugin.NetResponse, error) {
		return respBody(200, hotPageResp), nil
	}}
	p := youtubecomments.NewPlugin(host)

	page, err := p.ListComments(context.Background(), plugin.CommentListRequest{
		Target: target("https://www.youtube.com/watch?v=abcdefghijk"),
		Cursor: "page-token",
	})
	require.NoError(t, err)
	require.Len(t, page.Items, 2)
	require.Len(t, host.calls, 1)
	var body map[string]any
	require.NoError(t, json.Unmarshal([]byte(host.calls[0].Body), &body))
	require.Equal(t, "page-token", body["continuation"])
}

func TestRepliesByCursor(t *testing.T) {
	host := &fakeHost{fn: func(req plugin.NetRequest) (plugin.NetResponse, error) {
		return respBody(200, replyPageResp), nil
	}}
	p := youtubecomments.NewPlugin(host)

	page, err := p.ListCommentReplies(context.Background(), plugin.CommentRepliesRequest{
		Target: target("https://www.youtube.com/watch?v=abcdefghijk"),
		RootID: "legacy-1",
		Cursor: "reply-cursor",
	})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, "reply-1", page.Items[0].ID)
	require.Equal(t, "legacy-1", page.Items[0].RootID)
	require.Equal(t, "https://www.youtube.com/channel/UCreplychan", page.Items[0].Author.ProfileURL)
	require.Equal(t, "reply-next-token", page.NextCursor)
	require.True(t, page.HasMore)
	require.Len(t, host.calls, 1)
	var body map[string]any
	require.NoError(t, json.Unmarshal([]byte(host.calls[0].Body), &body))
	require.Equal(t, "reply-cursor", body["continuation"])
}

func TestRepliesRootLookup(t *testing.T) {
	// 首屏响应里直接带 legacy 线程（含回复 token）；cursor 为空时凭 rootId 找回 token。
	firstResp := `{
  "onResponseReceivedEndpoints": [{"appendContinuationItemsAction": {"continuationItems": [
    {"commentThreadRenderer": {"comment": {"commentRenderer": {
      "commentId": "legacy-1",
      "authorText": {"simpleText": "Legacy Author"},
      "contentText": {"simpleText": "legacy 正文"},
      "authorEndpoint": {"browseEndpoint": {"canonicalBaseUrl": "/@legacy-handle"}}
    }}, "replies": {"commentRepliesRenderer": {"contents": [{"continuationItemRenderer": {"continuationEndpoint": {"continuationCommand": {"token": "reply-token-1"}}}}]}}}}
  ]}}]
}`
	host := &fakeHost{fn: func(req plugin.NetRequest) (plugin.NetResponse, error) {
		var body map[string]any
		require.NoError(t, json.Unmarshal([]byte(req.Body), &body))
		if _, ok := body["videoId"]; ok {
			return respBody(200, firstResp), nil
		}
		return respBody(200, replyPageResp), nil
	}}
	p := youtubecomments.NewPlugin(host)

	page, err := p.ListCommentReplies(context.Background(), plugin.CommentRepliesRequest{
		Target: target("https://www.youtube.com/watch?v=abcdefghijk"),
		RootID: "legacy-1",
	})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, "reply-1", page.Items[0].ID)
	require.Equal(t, "legacy-1", page.Items[0].RootID)

	// 第一次拉首屏，第二次用回复 token 拉回复页。
	require.Len(t, host.calls, 2)
	var second map[string]any
	require.NoError(t, json.Unmarshal([]byte(host.calls[1].Body), &second))
	require.Equal(t, "reply-token-1", second["continuation"])
}

func TestRepliesRootNotFoundEmpty(t *testing.T) {
	host := &fakeHost{fn: func(req plugin.NetRequest) (plugin.NetResponse, error) {
		return respBody(200, videoResp), nil
	}}
	p := youtubecomments.NewPlugin(host)

	page, err := p.ListCommentReplies(context.Background(), plugin.CommentRepliesRequest{
		Target: target("https://www.youtube.com/watch?v=abcdefghijk"),
		RootID: "ghost",
	})
	require.NoError(t, err)
	require.NotNil(t, page.Items)
	require.Empty(t, page.Items)
	require.False(t, page.HasMore)
}

func TestUnsupportedURL(t *testing.T) {
	host := &fakeHost{fn: func(req plugin.NetRequest) (plugin.NetResponse, error) {
		t.Fatal("不应发起网络请求")
		return respBody(200, "{}"), nil
	}}
	p := youtubecomments.NewPlugin(host)

	_, err := p.ListComments(context.Background(), plugin.CommentListRequest{
		Target: target("https://example.com/some-article"),
	})
	require.Error(t, err)
	var ce *plugin.CommentError
	require.ErrorAs(t, err, &ce)
	require.Equal(t, plugin.CommentErrorUnsupported, ce.Kind)
}

func TestHTTPError(t *testing.T) {
	host := &fakeHost{fn: func(req plugin.NetRequest) (plugin.NetResponse, error) {
		return respBody(500, "oops"), nil
	}}
	p := youtubecomments.NewPlugin(host)

	_, err := p.ListComments(context.Background(), plugin.CommentListRequest{
		Target: target("https://www.youtube.com/watch?v=abcdefghijk"),
	})
	require.Error(t, err)
	var ce *plugin.CommentError
	require.ErrorAs(t, err, &ce)
	require.Equal(t, plugin.CommentErrorNetwork, ce.Kind)
	require.True(t, ce.Retryable)
}

func TestBadJSON(t *testing.T) {
	host := &fakeHost{fn: func(req plugin.NetRequest) (plugin.NetResponse, error) {
		return respBody(200, "{not-json"), nil
	}}
	p := youtubecomments.NewPlugin(host)

	_, err := p.ListComments(context.Background(), plugin.CommentListRequest{
		Target: target("https://www.youtube.com/watch?v=abcdefghijk"),
	})
	require.Error(t, err)
	var ce *plugin.CommentError
	require.ErrorAs(t, err, &ce)
	require.Equal(t, plugin.CommentErrorUnknown, ce.Kind)
}

func TestHostTransportError(t *testing.T) {
	host := &fakeHost{fn: func(req plugin.NetRequest) (plugin.NetResponse, error) {
		return plugin.NetResponse{}, errors.New("connection reset")
	}}
	p := youtubecomments.NewPlugin(host)

	_, err := p.ListComments(context.Background(), plugin.CommentListRequest{
		Target: target("https://www.youtube.com/watch?v=abcdefghijk"),
	})
	require.Error(t, err)
	var ce *plugin.CommentError
	require.ErrorAs(t, err, &ce)
	require.Equal(t, plugin.CommentErrorNetwork, ce.Kind)
}

func TestEmptyComments(t *testing.T) {
	host := &fakeHost{fn: func(req plugin.NetRequest) (plugin.NetResponse, error) {
		return respBody(200, `{"onResponseReceivedEndpoints": [{"appendContinuationItemsAction": {"continuationItems": []}}]}`), nil
	}}
	p := youtubecomments.NewPlugin(host)

	page, err := p.ListComments(context.Background(), plugin.CommentListRequest{
		Target: target("https://www.youtube.com/watch?v=abcdefghijk"),
	})
	require.NoError(t, err)
	require.NotNil(t, page.Items)
	require.Empty(t, page.Items)
	require.False(t, page.HasMore)
}

func TestProfileURLMissing(t *testing.T) {
	host := &fakeHost{fn: func(req plugin.NetRequest) (plugin.NetResponse, error) {
		var body map[string]any
		require.NoError(t, json.Unmarshal([]byte(req.Body), &body))
		if _, ok := body["videoId"]; ok {
			return respBody(200, videoResp), nil
		}
		return respBody(200, `{
  "onResponseReceivedEndpoints": [{"appendContinuationItemsAction": {"continuationItems": [
    {"commentThreadRenderer": {"comment": {"commentRenderer": {
      "commentId": "anon-1",
      "authorText": {"simpleText": "匿名作者"},
      "contentText": {"simpleText": "没有主页标识"}
    }}}}
  ]}}]
}`), nil
	}}
	p := youtubecomments.NewPlugin(host)

	page, err := p.ListComments(context.Background(), plugin.CommentListRequest{
		Target: target("https://www.youtube.com/watch?v=abcdefghijk"),
	})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, "", page.Items[0].Author.ProfileURL)
}

func TestMenuMissingFallbackEntryToken(t *testing.T) {
	// 排序菜单缺失：hot 兜底用评论区入口 token（commentsEntryPointHeaderRenderer）。
	noMenu := `{
  "commentsEntryPointHeaderRenderer": {"continuationEndpoint": {"continuationCommand": {"token": "entry-point-token"}}}
}`
	host := &fakeHost{fn: func(req plugin.NetRequest) (plugin.NetResponse, error) {
		var body map[string]any
		require.NoError(t, json.Unmarshal([]byte(req.Body), &body))
		if _, ok := body["videoId"]; ok {
			return respBody(200, noMenu), nil
		}
		return respBody(200, hotPageResp), nil
	}}
	p := youtubecomments.NewPlugin(host)

	_, err := p.ListComments(context.Background(), plugin.CommentListRequest{
		Target: target("https://www.youtube.com/watch?v=abcdefghijk"),
	})
	require.NoError(t, err)
	require.Len(t, host.calls, 2)
	var second map[string]any
	require.NoError(t, json.Unmarshal([]byte(host.calls[1].Body), &second))
	require.Equal(t, "entry-point-token", second["continuation"])
}
