package bilicomments_test

import (
	"context"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss-plugins/plugins/bilicomments/internal/bilicomments"
	"github.com/kue02/krss/sdk/model"
	"github.com/kue02/krss/sdk/plugin"
)

// ---- fake host / store ----

type fakeReq struct {
	URL     string
	Method  string
	Headers map[string]string
	FeedID  int64
}

type fakeHost struct {
	mu       sync.Mutex
	requests []fakeReq
	respond  func(fakeReq) (plugin.NetResponse, error)
	creds    map[string]string
	credErr  error
}

func (f *fakeHost) Net(_ context.Context, req plugin.NetRequest) (plugin.NetResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := fakeReq{URL: req.URL, Method: req.Method, Headers: req.Headers, FeedID: req.FeedID}
	f.requests = append(f.requests, r)
	return f.respond(r)
}

func (f *fakeHost) Credentials(_ context.Context, _ string) (map[string]string, error) {
	return f.creds, f.credErr
}

func (f *fakeHost) last() fakeReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[len(f.requests)-1]
}

func (f *fakeHost) urls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.requests))
	for _, r := range f.requests {
		out = append(out, r.URL)
	}
	return out
}

type fakeStore struct {
	values map[string]string
}

func (s *fakeStore) Get(_ context.Context, key string) (*model.Setting, error) {
	value, ok := s.values[key]
	if !ok {
		return nil, nil
	}
	return &model.Setting{Key: key, Value: value}, nil
}

func (s *fakeStore) Set(_ context.Context, key, value string) error {
	if s.values == nil {
		s.values = map[string]string{}
	}
	s.values[key] = value
	return nil
}

func (s *fakeStore) Delete(_ context.Context, key string) error {
	delete(s.values, key)
	return nil
}

func jsonResp(status int, body string) plugin.NetResponse {
	return plugin.NetResponse{Status: status, Body: body, Encoding: "text"}
}

func newPlugin(h *fakeHost, store plugin.SettingsStore) *bilicomments.Plugin {
	return bilicomments.New(h, store)
}

const sampleMainResp = `{
  "code": 0,
  "data": {
    "replies": [
      {
        "rpid": 123456,
        "member": {"mid": 42, "uname": "小明", "avatar": "https://i0.hdslb.com/avatar.jpg"},
        "content": {"message": "第一条评论\n第二行"},
        "ctime": 1735400000,
        "like": 8,
        "rcount": 3
      },
      {
        "rpid": 123457,
        "member": {"mid": 0, "uname": "", "avatar": ""},
        "content": {"message": "匿名吐槽"},
        "ctime": 1735400100,
        "like": 0,
        "rcount": 0
      }
    ],
    "cursor": {"all_count": 242569, "next": 123, "is_end": false, "pagination_reply": {"next_offset": "off1"}}
  }
}`

func mainRespAtEnd() string {
	return `{
	  "code": 0,
	  "data": {
	    "replies": [],
	    "cursor": {"all_count": 242569, "next": 0, "is_end": true, "pagination_reply": {"next_offset": ""}}
	  }
	}`
}

func replyResp(n int, count int) string {
	replies := ""
	for i := 0; i < n; i++ {
		if i > 0 {
			replies += ","
		}
		replies += `{
		  "rpid": 200000` + strconv.Itoa(i) + `,
		  "member": {"mid": 77, "uname": "回复者` + strconv.Itoa(i) + `", "avatar": "https://i0.hdslb.com/r.jpg"},
		  "content": {"message": "回复内容` + strconv.Itoa(i) + `"},
		  "ctime": 1735400200,
		  "like": 1,
		  "rcount": 0
		}`
	}
	return `{"code":0,"data":{"replies":[` + replies + `],"page":{"count":` + strconv.Itoa(count) + `}}}`
}

func listRequest(url, sort string, cursor string) plugin.CommentListRequest {
	return plugin.CommentListRequest{
		Target: plugin.CommentTarget{URL: url, FeedID: "777"},
		Sort:   sort,
		Cursor: cursor,
	}
}

// ---- 顶层评论 ----

func TestListCommentsFirstPage(t *testing.T) {
	h := &fakeHost{respond: func(r fakeReq) (plugin.NetResponse, error) {
		require.Contains(t, r.URL, "/x/v2/reply/main")
		return jsonResp(http.StatusOK, sampleMainResp), nil
	}}
	p := newPlugin(h, nil)

	page, err := p.ListComments(context.Background(), listRequest("https://www.bilibili.com/video/av100866/", "", ""))
	require.NoError(t, err)

	require.Len(t, page.Items, 2)
	require.Equal(t, 242569, page.Total)
	require.True(t, page.HasMore)
	require.NotEmpty(t, page.NextCursor)
	require.Equal(t, plugin.CommentSortHot, page.Sort)

	first := page.Items[0]
	require.Equal(t, "123456", first.ID)
	require.Equal(t, "42", first.Author.ID)
	require.Equal(t, "小明", first.Author.Name)
	require.Equal(t, "https://i0.hdslb.com/avatar.jpg", first.Author.AvatarURL)
	require.Equal(t, "https://space.bilibili.com/42", first.Author.ProfileURL)
	require.Equal(t, "第一条评论\n第二行", first.Content)
	require.Equal(t, 8, first.LikeCount)
	require.Equal(t, 3, first.ReplyCount)
	require.NotEmpty(t, first.CreatedAt)
	_, err = time.Parse(time.RFC3339, first.CreatedAt)
	require.NoError(t, err)

	second := page.Items[1]
	require.Equal(t, "匿名用户", second.Author.Name)
	require.Empty(t, second.Author.ProfileURL)
	require.Empty(t, second.Author.AvatarURL)

	// 请求头：referer / UA / FeedID 透传。
	req := h.last()
	require.Equal(t, http.MethodGet, req.Method)
	require.Equal(t, "https://www.bilibili.com/", req.Headers["referer"])
	require.Equal(t, "Mozilla/5.0", req.Headers["user-agent"])
	require.Equal(t, int64(777), req.FeedID)
	require.Contains(t, req.URL, "mode=3")
	require.Contains(t, req.URL, "next=0")
}

func TestListCommentsSortNew(t *testing.T) {
	h := &fakeHost{respond: func(r fakeReq) (plugin.NetResponse, error) {
		if contains(r.URL, "/x/web-interface/view") {
			return jsonResp(http.StatusOK, `{"code":0,"data":{"aid":100866}}`), nil
		}
		return jsonResp(http.StatusOK, sampleMainResp), nil
	}}
	p := newPlugin(h, nil)

	page, err := p.ListComments(context.Background(), listRequest("https://www.bilibili.com/video/BV1xx411c7mD", plugin.CommentSortNew, ""))
	// BV 会先打 view 接口；这里只校验第二个请求（main）的 mode。
	require.NoError(t, err)
	require.Equal(t, plugin.CommentSortNew, page.Sort)
	require.Contains(t, h.urls()[len(h.urls())-1], "mode=2")
}

func TestListCommentsPagination(t *testing.T) {
	page := 0
	h := &fakeHost{respond: func(r fakeReq) (plugin.NetResponse, error) {
		page++
		if page == 1 {
			return jsonResp(http.StatusOK, sampleMainResp), nil
		}
		return jsonResp(http.StatusOK, mainRespAtEnd()), nil
	}}
	p := newPlugin(h, nil)

	page1, err := p.ListComments(context.Background(), listRequest("https://www.bilibili.com/video/av100866/", "", ""))
	require.NoError(t, err)
	require.True(t, page1.HasMore)
	require.NotEmpty(t, page1.NextCursor)

	page2, err := p.ListComments(context.Background(), listRequest("https://www.bilibili.com/video/av100866/", "", page1.NextCursor))
	require.NoError(t, err)
	require.False(t, page2.HasMore)
	require.Empty(t, page2.NextCursor)
	require.Empty(t, page2.Items)

	// 第二页带上一页 next 与 offset。
	req2 := h.requests[1]
	require.Contains(t, req2.URL, "next=123")
	require.Contains(t, req2.URL, "pagination_str=")
	require.Contains(t, req2.URL, "off1")
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestListCommentsBVResolvesAid(t *testing.T) {
	viewResp := `{"code":0,"data":{"aid":100866}}`
	var hitView, hitMain int
	h := &fakeHost{respond: func(r fakeReq) (plugin.NetResponse, error) {
		if contains(r.URL, "/x/web-interface/view") {
			hitView++
			return jsonResp(http.StatusOK, viewResp), nil
		}
		hitMain++
		require.Contains(t, r.URL, "oid=100866")
		return jsonResp(http.StatusOK, sampleMainResp), nil
	}}
	p := newPlugin(h, nil)

	_, err := p.ListComments(context.Background(), listRequest("https://www.bilibili.com/video/BV1xx411c7mD", "", ""))
	require.NoError(t, err)
	require.Equal(t, 1, hitView)
	require.Equal(t, 1, hitMain)

	// 第二次进同一篇：aid 走内存缓存，不再打 view 接口。
	_, err = p.ListComments(context.Background(), listRequest("https://www.bilibili.com/video/BV1xx411c7mD", "", ""))
	require.NoError(t, err)
	require.Equal(t, 1, hitView)
	require.Equal(t, 2, hitMain)
}

func TestUnsupportedURL(t *testing.T) {
	h := &fakeHost{respond: func(r fakeReq) (plugin.NetResponse, error) {
		t.Fatal("不支持的链接不应发请求")
		return jsonResp(http.StatusOK, ""), nil
	}}
	p := newPlugin(h, nil)

	_, err := p.ListComments(context.Background(), listRequest("https://example.com/foo", "", ""))
	require.Error(t, err)
	ce := plugin.AsCommentError(err)
	require.Equal(t, plugin.CommentErrorUnsupported, ce.Kind)
	require.False(t, ce.Retryable)
}

func TestListCommentsCookieFromCredential(t *testing.T) {
	h := &fakeHost{
		creds: map[string]string{"cookie": "SESSDATA=abc; bili_jct=xyz"},
		respond: func(r fakeReq) (plugin.NetResponse, error) {
			return jsonResp(http.StatusOK, sampleMainResp), nil
		},
	}
	p := newPlugin(h, nil)

	_, err := p.ListComments(context.Background(), listRequest("https://www.bilibili.com/video/av100866/", "", ""))
	require.NoError(t, err)
	cookie := h.last().Headers["cookie"]
	require.Contains(t, cookie, "SESSDATA=abc")
	require.Contains(t, cookie, "bili_jct=xyz")
}

func TestListCommentsCookieFallbackSettings(t *testing.T) {
	store := &fakeStore{values: map[string]string{
		"plugin.bilicomments.bili_cookie": "SESSDATA=from-settings",
	}}
	h := &fakeHost{respond: func(r fakeReq) (plugin.NetResponse, error) {
		return jsonResp(http.StatusOK, sampleMainResp), nil
	}}
	p := newPlugin(h, store)

	_, err := p.ListComments(context.Background(), listRequest("https://www.bilibili.com/video/av100866/", "", ""))
	require.NoError(t, err)
	require.Contains(t, h.last().Headers["cookie"], "SESSDATA=from-settings")
}

func TestListCommentsAnonymousNoCookie(t *testing.T) {
	h := &fakeHost{respond: func(r fakeReq) (plugin.NetResponse, error) {
		return jsonResp(http.StatusOK, sampleMainResp), nil
	}}
	p := newPlugin(h, nil)

	_, err := p.ListComments(context.Background(), listRequest("https://www.bilibili.com/video/av100866/", "", ""))
	require.NoError(t, err)
	_, hasCookie := h.last().Headers["cookie"]
	require.False(t, hasCookie)
}

// ---- 风控 -352 ----

func TestRiskControlRetriedOnceWithBuvid(t *testing.T) {
	riskResp := `{"code":-352,"data":null}`
	spiResp := `{"code":0,"data":{"b_3":"B3","b_4":"B4"}}`
	var calls []string
	h := &fakeHost{
		creds: map[string]string{"cookie": "SESSDATA=user"},
		respond: func(r fakeReq) (plugin.NetResponse, error) {
			calls = append(calls, r.URL)
			switch {
			case contains(r.URL, "/x/frontend/finger/spi"):
				return jsonResp(http.StatusOK, spiResp), nil
			case len(calls) == 1:
				return jsonResp(http.StatusOK, riskResp), nil
			default:
				return jsonResp(http.StatusOK, sampleMainResp), nil
			}
		},
	}
	p := newPlugin(h, nil)

	page, err := p.ListComments(context.Background(), listRequest("https://www.bilibili.com/video/av100866/", "", ""))
	require.NoError(t, err)
	require.Len(t, page.Items, 2)

	require.Len(t, calls, 3)
	require.Contains(t, calls[0], "/x/v2/reply/main")
	require.Contains(t, calls[1], "/x/frontend/finger/spi")
	require.Contains(t, calls[2], "/x/v2/reply/main")

	// 重试请求带上用户 Cookie + 匿名 buvid。
	retryCookie := h.requests[2].Headers["cookie"]
	require.Contains(t, retryCookie, "SESSDATA=user")
	require.Contains(t, retryCookie, "buvid3=B3")
	require.Contains(t, retryCookie, "buvid4=B4")
}

func TestRiskControlStillFails(t *testing.T) {
	riskResp := `{"code":-352,"data":null}`
	spiResp := `{"code":0,"data":{"b_3":"B3","b_4":"B4"}}`
	h := &fakeHost{respond: func(r fakeReq) (plugin.NetResponse, error) {
		if contains(r.URL, "/x/frontend/finger/spi") {
			return jsonResp(http.StatusOK, spiResp), nil
		}
		return jsonResp(http.StatusOK, riskResp), nil
	}}
	p := newPlugin(h, nil)

	_, err := p.ListComments(context.Background(), listRequest("https://www.bilibili.com/video/av100866/", "", ""))
	require.Error(t, err)
	ce := plugin.AsCommentError(err)
	require.Equal(t, plugin.CommentErrorRisk, ce.Kind)
	require.True(t, ce.Retryable)
}

// ---- 错误归类 ----

func TestNetworkError(t *testing.T) {
	h := &fakeHost{respond: func(r fakeReq) (plugin.NetResponse, error) {
		return plugin.NetResponse{}, context.DeadlineExceeded
	}}
	p := newPlugin(h, nil)

	_, err := p.ListComments(context.Background(), listRequest("https://www.bilibili.com/video/av100866/", "", ""))
	require.Error(t, err)
	ce := plugin.AsCommentError(err)
	require.Equal(t, plugin.CommentErrorNetwork, ce.Kind)
	require.True(t, ce.Retryable)
}

func TestHTTPNon2xx(t *testing.T) {
	h := &fakeHost{respond: func(r fakeReq) (plugin.NetResponse, error) {
		return jsonResp(http.StatusInternalServerError, `{"code":-509}`), nil
	}}
	p := newPlugin(h, nil)

	_, err := p.ListComments(context.Background(), listRequest("https://www.bilibili.com/video/av100866/", "", ""))
	require.Error(t, err)
	ce := plugin.AsCommentError(err)
	require.Equal(t, plugin.CommentErrorNetwork, ce.Kind)
	require.True(t, ce.Retryable)
}

func TestBadCode(t *testing.T) {
	h := &fakeHost{respond: func(r fakeReq) (plugin.NetResponse, error) {
		return jsonResp(http.StatusOK, `{"code":12345,"data":null}`), nil
	}}
	p := newPlugin(h, nil)

	_, err := p.ListComments(context.Background(), listRequest("https://www.bilibili.com/video/av100866/", "", ""))
	require.Error(t, err)
	ce := plugin.AsCommentError(err)
	require.Equal(t, plugin.CommentErrorUnavailable, ce.Kind)
	require.False(t, ce.Retryable)
}

func TestBadJSON(t *testing.T) {
	h := &fakeHost{respond: func(r fakeReq) (plugin.NetResponse, error) {
		return jsonResp(http.StatusOK, `not-json`), nil
	}}
	p := newPlugin(h, nil)

	_, err := p.ListComments(context.Background(), listRequest("https://www.bilibili.com/video/av100866/", "", ""))
	require.Error(t, err)
	ce := plugin.AsCommentError(err)
	require.Equal(t, plugin.CommentErrorUnknown, ce.Kind)
	require.True(t, ce.Retryable)
}

func TestEmptyComments(t *testing.T) {
	h := &fakeHost{respond: func(r fakeReq) (plugin.NetResponse, error) {
		return jsonResp(http.StatusOK, mainRespAtEnd()), nil
	}}
	p := newPlugin(h, nil)

	page, err := p.ListComments(context.Background(), listRequest("https://www.bilibili.com/video/av100866/", "", ""))
	require.NoError(t, err)
	require.NotNil(t, page.Items)
	require.Empty(t, page.Items)
	require.Equal(t, 242569, page.Total)
	require.False(t, page.HasMore)
}

// ---- 楼中楼 ----

func TestRepliesFirstPage(t *testing.T) {
	h := &fakeHost{respond: func(r fakeReq) (plugin.NetResponse, error) {
		require.Contains(t, r.URL, "/x/v2/reply/reply")
		require.Contains(t, r.URL, "root=123456")
		require.Contains(t, r.URL, "pn=1")
		return jsonResp(http.StatusOK, replyResp(2, 30)), nil
	}}
	p := newPlugin(h, nil)

	req := plugin.CommentRepliesRequest{
		Target: plugin.CommentTarget{URL: "https://www.bilibili.com/video/av100866/", FeedID: "777"},
		RootID: "123456",
		Sort:   "",
	}
	page, err := p.ListCommentReplies(context.Background(), req)
	require.NoError(t, err)
	require.Len(t, page.Items, 2)
	require.Equal(t, 30, page.Total)
	// 不满 20 条：没有下一页。
	require.False(t, page.HasMore)
	require.Empty(t, page.NextCursor)

	for _, item := range page.Items {
		require.Equal(t, "123456", item.RootID)
		require.Equal(t, "https://space.bilibili.com/77", item.Author.ProfileURL)
	}
}

func TestRepliesFullPageHasMore(t *testing.T) {
	h := &fakeHost{respond: func(r fakeReq) (plugin.NetResponse, error) {
		return jsonResp(http.StatusOK, replyResp(20, 30)), nil
	}}
	p := newPlugin(h, nil)

	req := plugin.CommentRepliesRequest{
		Target: plugin.CommentTarget{URL: "https://www.bilibili.com/video/av100866/"},
		RootID: "123456",
	}
	page, err := p.ListCommentReplies(context.Background(), req)
	require.NoError(t, err)
	require.Len(t, page.Items, 20)
	require.True(t, page.HasMore)
	require.NotEmpty(t, page.NextCursor)

	// 第二页：游标解码出 pn=2。
	h2 := &fakeHost{respond: func(r fakeReq) (plugin.NetResponse, error) {
		require.Contains(t, r.URL, "pn=2")
		return jsonResp(http.StatusOK, replyResp(10, 30)), nil
	}}
	p2 := newPlugin(h2, nil)
	page2, err := p2.ListCommentReplies(context.Background(), plugin.CommentRepliesRequest{
		Target: plugin.CommentTarget{URL: "https://www.bilibili.com/video/av100866/"},
		RootID: "123456",
		Cursor: page.NextCursor,
	})
	require.NoError(t, err)
	require.Len(t, page2.Items, 10)
	require.False(t, page2.HasMore)
}

func TestRepliesRootIDRequired(t *testing.T) {
	h := &fakeHost{respond: func(r fakeReq) (plugin.NetResponse, error) {
		t.Fatal("rootID 为空不应发请求")
		return jsonResp(http.StatusOK, ""), nil
	}}
	p := newPlugin(h, nil)

	_, err := p.ListCommentReplies(context.Background(), plugin.CommentRepliesRequest{
		Target: plugin.CommentTarget{URL: "https://www.bilibili.com/video/av100866/"},
		RootID: "",
	})
	require.Error(t, err)
	ce := plugin.AsCommentError(err)
	require.Equal(t, plugin.CommentErrorUnsupported, ce.Kind)
	require.False(t, ce.Retryable)
}

func TestRepliesRiskCode(t *testing.T) {
	h := &fakeHost{respond: func(r fakeReq) (plugin.NetResponse, error) {
		return jsonResp(http.StatusOK, `{"code":-352,"data":null}`), nil
	}}
	p := newPlugin(h, nil)

	_, err := p.ListCommentReplies(context.Background(), plugin.CommentRepliesRequest{
		Target: plugin.CommentTarget{URL: "https://www.bilibili.com/video/av100866/"},
		RootID: "123456",
	})
	require.Error(t, err)
	ce := plugin.AsCommentError(err)
	require.Equal(t, plugin.CommentErrorRisk, ce.Kind)
}

func TestRepliesBadCode(t *testing.T) {
	h := &fakeHost{respond: func(r fakeReq) (plugin.NetResponse, error) {
		return jsonResp(http.StatusOK, `{"code":12345,"data":null}`), nil
	}}
	p := newPlugin(h, nil)

	_, err := p.ListCommentReplies(context.Background(), plugin.CommentRepliesRequest{
		Target: plugin.CommentTarget{URL: "https://www.bilibili.com/video/av100866/"},
		RootID: "123456",
	})
	require.Error(t, err)
	ce := plugin.AsCommentError(err)
	require.Equal(t, plugin.CommentErrorUnavailable, ce.Kind)
}

func contains(s, sub string) bool {
	return indexOf(s, sub) >= 0
}
