package zhihucomments

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/model"
	"github.com/kue02/krss/sdk/plugin"
)

// fakeHost 记录宿主代抓请求，按预置响应返回。
type fakeHost struct {
	netReqs []plugin.NetRequest
	netResp plugin.NetResponse
	netErr  error
	creds   map[string]string
	credErr error
}

func (f *fakeHost) Net(_ context.Context, req plugin.NetRequest) (plugin.NetResponse, error) {
	f.netReqs = append(f.netReqs, req)
	return f.netResp, f.netErr
}

func (f *fakeHost) Credentials(_ context.Context, _ string) (map[string]string, error) {
	if f.credErr != nil {
		return nil, f.credErr
	}
	if f.creds == nil {
		return map[string]string{"cookie": testCookie}, nil
	}
	return f.creds, nil
}

// fakeStore 内存设置存储（忽略 key 前缀）。
type fakeStore struct{ values map[string]string }

func (s *fakeStore) Get(_ context.Context, key string) (*model.Setting, error) {
	if v, ok := s.values[key]; ok {
		return &model.Setting{Key: key, Value: v}, nil
	}
	// 容忍 plugin.<id>. 前缀：按最后一段裸键回查。
	if i := strings.LastIndex(key, "."); i >= 0 {
		if v, ok := s.values[key[i+1:]]; ok {
			return &model.Setting{Key: key, Value: v}, nil
		}
	}
	return &model.Setting{Key: key}, nil
}

func (s *fakeStore) Set(_ context.Context, key, value string) error {
	s.values[key] = value
	return nil
}

func (s *fakeStore) Delete(_ context.Context, key string) error {
	delete(s.values, key)
	return nil
}

func newTestPlugin(h CommentsHost, store plugin.SettingsStore) *Plugin {
	return &Plugin{host: h, store: store}
}

const testCookie = "z_c0=zzz; d_c0=dc0abc"

func respBody(status int, body string) plugin.NetResponse {
	return plugin.NetResponse{Status: status, Body: body, ContentType: "application/json"}
}

func TestParseTarget(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		kind string
		id   string
		ok   bool
	}{
		{"专栏文章", "https://zhuanlan.zhihu.com/p/123456", "articles", "123456", true},
		{"回答", "https://www.zhihu.com/question/987/answer/456", "answers", "456", true},
		{"想法", "https://www.zhihu.com/pin/789", "pins", "789", true},
		{"主站文章", "https://www.zhihu.com/article/999", "articles", "999", true},
		{"裸域", "https://zhihu.com/question/1/answer/2", "answers", "2", true},
		{"不支持的话题页", "https://www.zhihu.com/topic/123", "", "", false},
		{"不支持的搜索", "https://www.zhihu.com/search?q=xx", "", "", false},
		{"空 URL", "", "", "", false},
		{"非法 URL", "://nope", "", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			parsed, ok := parseTarget(c.raw)
			require.Equal(t, c.ok, ok)
			if !ok {
				return
			}
			require.Equal(t, c.kind, parsed.kind)
			require.Equal(t, c.id, parsed.id)
		})
	}
}

func TestResolveCookieCredentialsWins(t *testing.T) {
	h := &fakeHost{creds: map[string]string{"cookie": testCookie}}
	p := newTestPlugin(h, &fakeStore{values: map[string]string{"zhihu_cookie": "legacy=1"}})
	cookie, dc0, err := p.resolveCookie(context.Background())
	require.NoError(t, err)
	require.Contains(t, cookie, "z_c0=zzz")
	require.Equal(t, "dc0abc", dc0)
}

func TestResolveCookieFallbackSettings(t *testing.T) {
	h := &fakeHost{creds: map[string]string{}}
	p := newTestPlugin(h, &fakeStore{values: map[string]string{"zhihu_cookie": "z_c0=zzz; d_c0=dc0abc"}})
	cookie, dc0, err := p.resolveCookie(context.Background())
	require.NoError(t, err)
	require.Contains(t, cookie, "z_c0=zzz")
	require.Equal(t, "dc0abc", dc0)
}

func TestResolveCookieMissing(t *testing.T) {
	h := &fakeHost{creds: map[string]string{}}
	p := newTestPlugin(h, &fakeStore{values: map[string]string{}})
	_, _, err := p.resolveCookie(context.Background())
	require.Error(t, err)
	ce := plugin.AsCommentError(err)
	require.Equal(t, plugin.CommentErrorAuth, ce.Kind)
	require.False(t, ce.Retryable)
}

func TestResolveCookieMissingDc0(t *testing.T) {
	h := &fakeHost{creds: map[string]string{"cookie": "z_c0=zzz"}}
	p := newTestPlugin(h, &fakeStore{values: map[string]string{}})
	_, _, err := p.resolveCookie(context.Background())
	require.Error(t, err)
	ce := plugin.AsCommentError(err)
	require.Equal(t, plugin.CommentErrorAuth, ce.Kind)
}

const fixtureComments = `{
  "data": [
    {
      "id": 1234567890123,
      "content": "<p>你好<em>世界</em></p><br>第二行&nbsp;内容",
      "created_time": 1700000000,
      "vote_count": 12,
      "child_comment_count": 3,
      "author": {
        "id": 987,
        "name": "张三",
        "avatar_url": "https://pic.example.com/a.jpg",
        "url_token": "zhangsan"
      }
    },
    {
      "id": "2222",
      "content": "匿名一条 &lt;b&gt;html&lt;/b&gt; &quot;引述&quot;",
      "created_time": 1700000100,
      "like_count": 5,
      "reply_count": 0,
      "author": {
        "member": {"id": 55, "name": "", "avatar": "https://pic.example.com/b.jpg", "url_token": "lisi"}
      }
    }
  ],
  "paging": {
    "is_end": false,
    "next": "https://www.zhihu.com/api/v4/comment_v5/articles/1/root_comment?cursor=abc",
    "total": 42
  }
}`

func TestListCommentsSuccess(t *testing.T) {
	h := &fakeHost{netResp: respBody(200, fixtureComments)}
	p := newTestPlugin(h, nil)

	page, err := p.ListComments(context.Background(), plugin.CommentListRequest{
		Target: plugin.CommentTarget{URL: "https://zhuanlan.zhihu.com/p/123456", FeedID: "7"},
		Sort:   plugin.CommentSortHot,
	})
	require.NoError(t, err)
	require.Len(t, page.Items, 2)
	require.Equal(t, 42, page.Total)
	require.Equal(t, "https://www.zhihu.com/api/v4/comment_v5/articles/123456/root_comment?order_by=score",
		h.netReqs[0].URL)
	require.True(t, page.HasMore)
	require.Equal(t, "https://www.zhihu.com/api/v4/comment_v5/articles/1/root_comment?cursor=abc", page.NextCursor)
	require.Equal(t, plugin.CommentSortHot, page.Sort)

	// 首条映射。
	first := page.Items[0]
	require.Equal(t, "1234567890123", first.ID)
	require.Equal(t, "张三", first.Author.Name)
	require.Equal(t, "987", first.Author.ID)
	require.Equal(t, "https://pic.example.com/a.jpg", first.Author.AvatarURL)
	require.Equal(t, "https://www.zhihu.com/people/zhangsan", first.Author.ProfileURL)
	require.Contains(t, first.Content, "你好世界")
	require.Contains(t, first.Content, "第二行 内容")
	require.NotContains(t, first.Content, "<em>")
	require.Equal(t, 12, first.LikeCount)
	require.Equal(t, 3, first.ReplyCount)
	require.NotEmpty(t, first.CreatedAt)
	ts, err := time.Parse(time.RFC3339, first.CreatedAt)
	require.NoError(t, err)
	require.Equal(t, int64(1700000000), ts.Unix())

	// 第二条：member 子对象 + 匿名作者 + 实体解码。
	second := page.Items[1]
	require.Equal(t, "2222", second.ID)
	require.Equal(t, "匿名用户", second.Author.Name)
	require.Equal(t, "https://www.zhihu.com/people/lisi", second.Author.ProfileURL)
	require.Equal(t, "https://pic.example.com/b.jpg", second.Author.AvatarURL)
	require.Contains(t, second.Content, `<b>html</b>`)
	require.Contains(t, second.Content, `"引述"`)
	require.Equal(t, 5, second.LikeCount)

	// 签名头存在且按最终 URL 计算。
	headers := h.netReqs[0].Headers
	require.Equal(t, "101_3_3.0", headers["x-zse-93"])
	require.True(t, hasPrefix(headers["x-zse-96"], "2.0_"))
	require.Contains(t, headers["Cookie"], "d_c0=dc0abc")
	require.NotEmpty(t, headers["Referer"])
}

func TestListCommentsSortNew(t *testing.T) {
	h := &fakeHost{netResp: respBody(200, `{"data":[],"paging":{"is_end":true}}`)}
	p := newTestPlugin(h, nil)

	page, err := p.ListComments(context.Background(), plugin.CommentListRequest{
		Target: plugin.CommentTarget{URL: "https://www.zhihu.com/question/1/answer/2"},
		Sort:   plugin.CommentSortNew,
	})
	require.NoError(t, err)
	require.Contains(t, h.netReqs[0].URL, "order_by=ts")
	require.Equal(t, plugin.CommentSortNew, page.Sort)
}

func TestListCommentsSortInvalidFallsBackHot(t *testing.T) {
	h := &fakeHost{netResp: respBody(200, `{"data":[],"paging":{"is_end":true}}`)}
	p := newTestPlugin(h, nil)
	_, err := p.ListComments(context.Background(), plugin.CommentListRequest{
		Target: plugin.CommentTarget{URL: "https://www.zhihu.com/pin/789"},
		Sort:   "weird",
	})
	require.NoError(t, err)
	require.Contains(t, h.netReqs[0].URL, "order_by=score")
}

func TestListCommentsCursorUsesNextURL(t *testing.T) {
	next := "https://www.zhihu.com/api/v4/comment_v5/articles/123/root_comment?cursor=xyz"
	h := &fakeHost{netResp: respBody(200, `{"data":[],"paging":{"is_end":true}}`)}
	p := newTestPlugin(h, nil)

	_, err := p.ListComments(context.Background(), plugin.CommentListRequest{
		Target: plugin.CommentTarget{URL: "https://zhuanlan.zhihu.com/p/123"},
		Cursor: next,
	})
	require.NoError(t, err)
	require.Equal(t, next, h.netReqs[0].URL)
}

func TestListCommentsUnsupported(t *testing.T) {
	h := &fakeHost{netResp: respBody(200, `{"data":[]}`)}
	p := newTestPlugin(h, nil)
	_, err := p.ListComments(context.Background(), plugin.CommentListRequest{
		Target: plugin.CommentTarget{URL: "https://example.com/post/1"},
	})
	require.Error(t, err)
	ce := plugin.AsCommentError(err)
	require.Equal(t, plugin.CommentErrorUnsupported, ce.Kind)
	require.Empty(t, h.netReqs)
}

func TestListCommentsAPIErrorClassification(t *testing.T) {
	cases := []struct {
		name string
		body string
		kind plugin.CommentErrorKind
	}{
		{"40362 风控码", `{"error":{"code":40362,"message":"blocked"}}`, plugin.CommentErrorRisk},
		{"-352 风控码", `{"error":{"code":-352,"message":"risk"}}`, plugin.CommentErrorRisk},
		{"40353 需登录", `{"error":{"code":40353,"message":"login required"}}`, plugin.CommentErrorAuth},
		{"100", `{"error":{"code":100,"message":"err"}}`, plugin.CommentErrorAuth},
		{"401", `{"error":{"code":401,"message":"unauthorized"}}`, plugin.CommentErrorAuth},
		{"消息含风控", `{"error":{"code":500,"message":"触发风控，请稍后再试"}}`, plugin.CommentErrorRisk},
		{"消息含验证码", `{"error":{"code":500,"message":"请完成安全验证"}}`, plugin.CommentErrorRisk},
		{"消息含未登录", `{"error":{"code":500,"message":"未登录"}}`, plugin.CommentErrorAuth},
		{"消息含失效", `{"error":{"code":500,"message":"登录态失效"}}`, plugin.CommentErrorAuth},
		{"其它错误不可用", `{"error":{"code":500,"message":"服务炸了"}}`, plugin.CommentErrorUnavailable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := &fakeHost{netResp: respBody(200, c.body)}
			p := newTestPlugin(h, nil)
			_, err := p.ListComments(context.Background(), plugin.CommentListRequest{
				Target: plugin.CommentTarget{URL: "https://zhuanlan.zhihu.com/p/123"},
			})
			require.Error(t, err)
			ce := plugin.AsCommentError(err)
			require.Equal(t, c.kind, ce.Kind)
		})
	}
}

func TestListCommentsHTTPError(t *testing.T) {
	h := &fakeHost{netResp: respBody(500, `{}`)}
	p := newTestPlugin(h, nil)
	_, err := p.ListComments(context.Background(), plugin.CommentListRequest{
		Target: plugin.CommentTarget{URL: "https://zhuanlan.zhihu.com/p/123"},
	})
	require.Error(t, err)
	ce := plugin.AsCommentError(err)
	require.Equal(t, plugin.CommentErrorNetwork, ce.Kind)
	require.True(t, ce.Retryable)
}

func TestListCommentsBadJSON(t *testing.T) {
	h := &fakeHost{netResp: respBody(200, `<html>not json</html>`)}
	p := newTestPlugin(h, nil)
	_, err := p.ListComments(context.Background(), plugin.CommentListRequest{
		Target: plugin.CommentTarget{URL: "https://zhuanlan.zhihu.com/p/123"},
	})
	require.Error(t, err)
	ce := plugin.AsCommentError(err)
	require.Equal(t, plugin.CommentErrorUnknown, ce.Kind)
}

func TestListCommentsEmptyItemsNonNil(t *testing.T) {
	h := &fakeHost{netResp: respBody(200, `{"data":[],"paging":{"is_end":true,"next":""}}`)}
	p := newTestPlugin(h, nil)
	page, err := p.ListComments(context.Background(), plugin.CommentListRequest{
		Target: plugin.CommentTarget{URL: "https://zhuanlan.zhihu.com/p/123"},
	})
	require.NoError(t, err)
	require.NotNil(t, page.Items)
	require.Len(t, page.Items, 0)
	require.False(t, page.HasMore)
}

const fixtureReplies = `{
  "data": [
    {
      "id": 555,
      "content": "<p>回复你好</p>",
      "created_time": 1700000200,
      "vote_count": 1,
      "author": {"id": 321, "name": "回复者", "avatar_url": "https://pic.example.com/c.jpg", "url_token": "replier"}
    }
  ],
  "paging": {"is_end": false, "next": "https://www.zhihu.com/api/v4/comment_v5/comment/999/child_comment?cursor=q"},
  "total": 2
}`

func TestListRepliesSuccess(t *testing.T) {
	h := &fakeHost{netResp: respBody(200, fixtureReplies)}
	p := newTestPlugin(h, nil)

	page, err := p.ListCommentReplies(context.Background(), plugin.CommentRepliesRequest{
		Target: plugin.CommentTarget{URL: "https://zhuanlan.zhihu.com/p/123"},
		RootID: "999",
	})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, "999", page.Items[0].RootID)
	require.Equal(t, "555", page.Items[0].ID)
	require.Equal(t, "https://www.zhihu.com/people/replier", page.Items[0].Author.ProfileURL)
	require.Equal(t, 2, page.Total)
	require.True(t, page.HasMore)
	require.Equal(t, "https://www.zhihu.com/api/v4/comment_v5/comment/999/child_comment?cursor=q", page.NextCursor)
	require.Equal(t, "https://www.zhihu.com/api/v4/comment_v5/comment/999/child_comment", h.netReqs[0].URL)
}

func TestListRepliesCursorUsesNextURL(t *testing.T) {
	next := "https://www.zhihu.com/api/v4/comment_v5/comment/999/child_comment?cursor=q"
	h := &fakeHost{netResp: respBody(200, `{"data":[],"paging":{"is_end":true}}`)}
	p := newTestPlugin(h, nil)
	_, err := p.ListCommentReplies(context.Background(), plugin.CommentRepliesRequest{
		Target: plugin.CommentTarget{URL: "https://zhuanlan.zhihu.com/p/123"},
		RootID: "999",
		Cursor: next,
	})
	require.NoError(t, err)
	require.Equal(t, next, h.netReqs[0].URL)
}

func TestListRepliesMissingRootID(t *testing.T) {
	h := &fakeHost{}
	p := newTestPlugin(h, nil)
	_, err := p.ListCommentReplies(context.Background(), plugin.CommentRepliesRequest{
		Target: plugin.CommentTarget{URL: "https://zhuanlan.zhihu.com/p/123"},
	})
	require.Error(t, err)
	ce := plugin.AsCommentError(err)
	require.Equal(t, plugin.CommentErrorUnknown, ce.Kind)
	require.Empty(t, h.netReqs)
}

func TestCommentProvidersDeclared(t *testing.T) {
	p := newTestPlugin(nil, nil)
	infos := p.CommentProviders()
	require.Len(t, infos, 1)
	info := infos[0]
	require.Equal(t, "zhihucomments", info.ID)
	require.Equal(t, "知乎评论", info.Label)
	require.Equal(t, []string{"zhihu.com"}, info.Hosts)
	require.Equal(t, []string{plugin.CommentSortHot, plugin.CommentSortNew}, info.Sorts)
}

func TestMetaPermissions(t *testing.T) {
	p := newTestPlugin(nil, nil)
	meta := p.Meta()
	require.Equal(t, "0.0.3", meta.Version)
	require.Equal(t, []string{
		plugin.PermissionNetwork,
		plugin.PermissionCommentsProvider,
		plugin.PermissionSettings,
		plugin.PermissionCredentials,
	}, meta.Permissions)
}

func hasPrefix(s, prefix string) bool {
	return len(s) >= len(prefix) && s[:len(prefix)] == prefix
}
