package sharelinks

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk"
	"github.com/kue02/krss/sdk/model"
	"github.com/kue02/krss/sdk/plugin"
)

type fakeStore struct {
	mu   sync.Mutex
	data map[string]string
}

func newFakeStore() *fakeStore {
	return &fakeStore{data: map[string]string{}}
}

func (s *fakeStore) Get(_ context.Context, collection, key string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.data[collection+"|"+key]
	return v, ok, nil
}

func (s *fakeStore) Put(_ context.Context, collection, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[collection+"|"+key] = value
	return nil
}

func (s *fakeStore) List(_ context.Context, collection, prefix string) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]string{}
	needle := collection + "|" + prefix
	for k, v := range s.data {
		if strings.HasPrefix(k, needle) {
			out[strings.TrimPrefix(k, collection+"|")] = v
		}
	}
	return out, nil
}

func (s *fakeStore) Delete(_ context.Context, collection, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, collection+"|"+key)
	return nil
}

type fakeHost struct {
	feeds          []plugin.HostFeed
	folders        []plugin.HostFolder
	filters        []plugin.HostFilter
	entries        []plugin.HostEntry
	entriesByView  map[string][]plugin.HostEntry
	folderEntries  map[string][]plugin.HostEntry
	filterEntries  map[string][]plugin.HostEntry
	entriesQueries []plugin.HostEntriesQuery

	feedsErr      error
	foldersErr    error
	filtersErr    error
	entriesErr    error
	entriesStatus int // 非 0 时 HostEntries 返回对应 HTTP 状态 HostError
}

func (h *fakeHost) HostFeeds(context.Context) ([]plugin.HostFeed, error) {
	if h.feedsErr != nil {
		return nil, h.feedsErr
	}
	return append([]plugin.HostFeed(nil), h.feeds...), nil
}

func (h *fakeHost) HostFolders(context.Context) ([]plugin.HostFolder, error) {
	if h.foldersErr != nil {
		return nil, h.foldersErr
	}
	return append([]plugin.HostFolder(nil), h.folders...), nil
}

func (h *fakeHost) HostFilters(context.Context) ([]plugin.HostFilter, error) {
	if h.filtersErr != nil {
		return nil, h.filtersErr
	}
	return append([]plugin.HostFilter(nil), h.filters...), nil
}

func (h *fakeHost) HostEntries(_ context.Context, q plugin.HostEntriesQuery) ([]plugin.HostEntry, error) {
	h.entriesQueries = append(h.entriesQueries, q)
	if h.entriesErr != nil {
		return nil, h.entriesErr
	}
	if h.entriesStatus != 0 {
		return nil, &sdk.HostError{Op: "host/entries", Status: h.entriesStatus, Reason: "fake"}
	}
	switch {
	case q.View != "":
		if list, ok := h.entriesByView[q.View]; ok {
			return append([]plugin.HostEntry(nil), list...), nil
		}
	case q.FolderID != "":
		found := false
		for _, f := range h.folders {
			if f.ID == q.FolderID {
				found = true
				break
			}
		}
		if !found {
			return nil, &sdk.HostError{Op: "host/entries", Status: http.StatusNotFound, Reason: "folder not found"}
		}
		if list, ok := h.folderEntries[q.FolderID]; ok {
			return append([]plugin.HostEntry(nil), list...), nil
		}
	case q.FilterID != "":
		if list, ok := h.filterEntries[q.FilterID]; ok {
			return append([]plugin.HostEntry(nil), list...), nil
		}
	}
	return append([]plugin.HostEntry(nil), h.entries...), nil
}

var fixedNow = time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

func newTestPlugin() (*Plugin, *fakeHost, *fakeStore) {
	host := &fakeHost{
		feeds: []plugin.HostFeed{
			{ID: "1", Title: "B 站动态", FolderID: "7"},
			{ID: "2", Title: "少数派", FolderID: "7"},
			{ID: "3", Title: "阮一峰"},
			{ID: "4", Title: "知乎日报"},
		},
		folders: []plugin.HostFolder{
			{ID: "7", Name: "技术"},
			{ID: "8", Name: "阅读", ParentID: "7"},
		},
		filters: []plugin.HostFilter{
			{ID: "12", Name: "我的智能视图", Kind: "view", Enabled: true},
			{ID: "13", Name: "普通规则", Kind: "rule", Enabled: true},
		},
	}
	store := newFakeStore()
	p := New(host, store)
	now := fixedNow
	p.now = func() time.Time { return now }
	return p, host, store
}

func invokeAction(t *testing.T, p *Plugin, id string, req plugin.InvokeRequest) plugin.InvokeResult {
	t.Helper()
	for _, a := range p.Actions() {
		if a.ID() == id {
			invoker, ok := a.(plugin.Invoker)
			require.True(t, ok)
			req.Action = id
			res, err := invoker.Invoke(context.Background(), req)
			require.NoError(t, err)
			return res
		}
	}
	t.Fatalf("action %s not found", id)
	return plugin.InvokeResult{}
}

func decodePayload(t *testing.T, res plugin.InvokeResult, out any) {
	t.Helper()
	require.NotEmpty(t, res.Payload)
	require.NoError(t, json.Unmarshal(res.Payload, out))
}

func TestShareModalFolderAndFilter(t *testing.T) {
	p, _, store := newTestPlugin()

	// 文件夹右键：返回 pageModal，context 带目标类型 / ID / 名称，不在此创建链接。
	folderID := int64(7)
	res := invokeAction(t, p, "shareFolder", plugin.InvokeRequest{
		Selection: plugin.Selection{FolderID: &folderID},
	})
	require.Equal(t, plugin.ResultKindPageModal, res.Kind)
	var spec pageModalSpec
	decodePayload(t, res, &spec)
	require.Equal(t, "dialog.html", spec.Page)
	require.Equal(t, "md", spec.Size)
	require.Equal(t, targetFolder, spec.Context.TargetType)
	require.Equal(t, int64(7), spec.Context.TargetID)
	require.Equal(t, "技术", spec.Context.TargetName)
	require.Contains(t, spec.Title, "技术")

	// 智能文件夹右键。
	filterID := int64(12)
	res = invokeAction(t, p, "shareFilter", plugin.InvokeRequest{
		Selection: plugin.Selection{FilterID: &filterID},
	})
	require.Equal(t, plugin.ResultKindPageModal, res.Kind)
	decodePayload(t, res, &spec)
	require.Equal(t, targetSmartFolder, spec.Context.TargetType)
	require.Equal(t, int64(12), spec.Context.TargetID)
	require.Equal(t, "我的智能视图", spec.Context.TargetName)
	require.Contains(t, spec.Title, "我的智能视图")

	// 只开弹框，不创建链接记录。
	values, err := store.List(context.Background(), collectionLinks, "")
	require.NoError(t, err)
	require.Len(t, values, 0)

	// params 兼容 string / float64 / json.Number。
	for _, raw := range []any{"7", float64(7), json.Number("7")} {
		res = invokeAction(t, p, "shareFolder", plugin.InvokeRequest{Params: map[string]any{"folderId": raw}})
		decodePayload(t, res, &spec)
		require.Equal(t, "技术", spec.Context.TargetName)
	}
	// req.Filter 兜底。
	res = invokeAction(t, p, "shareFilter", plugin.InvokeRequest{
		Filter: &model.Filter{ID: 12, Name: "我的智能视图", Kind: "view"},
	})
	decodePayload(t, res, &spec)
	require.Equal(t, int64(12), spec.Context.TargetID)

	// 缺失 / 非法 ID。
	_, err = invokeActionErr(p, "shareFolder", plugin.InvokeRequest{})
	require.ErrorContains(t, err, "请先选择文件夹")
	_, err = invokeActionErr(p, "shareFolder", plugin.InvokeRequest{Params: map[string]any{"folderId": "abc"}})
	require.ErrorContains(t, err, "无效的目标 ID")
	_, err = invokeActionErr(p, "shareFilter", plugin.InvokeRequest{})
	require.ErrorContains(t, err, "请先选择智能文件夹")

	// 目标不存在：返回明确错误，不落库。
	_, err = invokeActionErr(p, "shareFolder", plugin.InvokeRequest{Params: map[string]any{"folderId": "999"}})
	require.ErrorContains(t, err, "文件夹不存在")
	_, err = invokeActionErr(p, "shareFilter", plugin.InvokeRequest{Params: map[string]any{"filterId": "13"}})
	require.ErrorContains(t, err, "智能文件夹不存在")
	values, _ = store.List(context.Background(), collectionLinks, "")
	require.Len(t, values, 0)
}

func invokeActionErr(p *Plugin, id string, req plugin.InvokeRequest) (plugin.InvokeResult, error) {
	for _, a := range p.Actions() {
		if a.ID() == id {
			return a.(plugin.Invoker).Invoke(context.Background(), req)
		}
	}
	return plugin.InvokeResult{}, nil
}

func TestCreateLinkValidationAndListTargets(t *testing.T) {
	p, _, _ := newTestPlugin()

	// 默认 webEnabled=true；视图 key 合法。
	var created struct {
		Link LinkView `json:"link"`
	}
	decodePayload(t, invokeAction(t, p, "createLink", plugin.InvokeRequest{
		BaseURL: "https://krss.example",
		Params:  map[string]any{"targetType": "view", "targetKey": "article", "expiresAt": fixedNow.Add(24 * time.Hour).Format(time.RFC3339)},
	}), &created)
	require.Equal(t, targetView, created.Link.TargetType)
	require.Equal(t, "article", created.Link.TargetKey)
	require.Equal(t, "文章", created.Link.TargetName)
	require.True(t, created.Link.WebEnabled)
	require.Regexp(t, `^https://krss\.example/share/[A-Za-z0-9_-]{32}$`, created.Link.WebURL)

	// webEnabled=false 显式关闭。
	var createdOff struct {
		Link LinkView `json:"link"`
	}
	decodePayload(t, invokeAction(t, p, "createLink", plugin.InvokeRequest{
		Params: map[string]any{"targetType": "view", "targetKey": "recommended", "webEnabled": false},
	}), &createdOff)
	require.False(t, createdOff.Link.WebEnabled)
	require.Empty(t, createdOff.Link.ExpiresAt)
	require.Equal(t, "推荐", createdOff.Link.TargetName)

	// 视图 key 非白名单。
	_, err := invokeActionErr(p, "createLink", plugin.InvokeRequest{Params: map[string]any{"targetType": "view", "targetKey": "unknown"}})
	require.ErrorContains(t, err, "无效的视图")

	// 有效期必须晚于当前时间 / 格式合法。
	_, err = invokeActionErr(p, "createLink", plugin.InvokeRequest{Params: map[string]any{
		"targetType": "view", "targetKey": "article", "expiresAt": fixedNow.Add(-time.Hour).Format(time.RFC3339),
	}})
	require.ErrorContains(t, err, "有效期必须晚于当前时间")
	_, err = invokeActionErr(p, "createLink", plugin.InvokeRequest{Params: map[string]any{
		"targetType": "view", "targetKey": "article", "expiresAt": "not-a-time",
	}})
	require.ErrorContains(t, err, "有效期格式不正确")

	// 文件夹不存在。
	_, err = invokeActionErr(p, "createLink", plugin.InvokeRequest{Params: map[string]any{"targetType": "folder", "targetId": "999"}})
	require.ErrorContains(t, err, "文件夹不存在")
	_, err = invokeActionErr(p, "createLink", plugin.InvokeRequest{Params: map[string]any{"targetType": "folder", "targetId": "abc"}})
	require.ErrorContains(t, err, "请选择文件夹")

	// 智能文件夹类型必须 view。
	_, err = invokeActionErr(p, "createLink", plugin.InvokeRequest{Params: map[string]any{"targetType": "smart_folder", "targetId": "13"}})
	require.ErrorContains(t, err, "智能文件夹不存在")

	// feeds：空、超限、无效、不存在。
	_, err = invokeActionErr(p, "createLink", plugin.InvokeRequest{Params: map[string]any{"targetType": "feeds", "feedIds": []any{}}})
	require.ErrorContains(t, err, "至少选择一个订阅")
	tooMany := make([]any, 0, maxFeedIDs+1)
	for i := 1; i <= maxFeedIDs+1; i++ {
		tooMany = append(tooMany, i)
	}
	_, err = invokeActionErr(p, "createLink", plugin.InvokeRequest{Params: map[string]any{"targetType": "feeds", "feedIds": tooMany}})
	require.ErrorContains(t, err, "最多分享 100 个订阅")
	_, err = invokeActionErr(p, "createLink", plugin.InvokeRequest{Params: map[string]any{"targetType": "feeds", "feedIds": []any{"abc"}}})
	require.ErrorContains(t, err, "无效的订阅 ID")
	_, err = invokeActionErr(p, "createLink", plugin.InvokeRequest{Params: map[string]any{"targetType": "feeds", "feedIds": []any{"1", "999"}}})
	require.ErrorContains(t, err, "订阅 999 不存在")
	_, err = invokeActionErr(p, "createLink", plugin.InvokeRequest{Params: map[string]any{"targetType": "unknown"}})
	require.ErrorContains(t, err, "不支持的分享目标")

	// feeds 去重保序、数字字符串皆可。
	decodePayload(t, invokeAction(t, p, "createLink", plugin.InvokeRequest{
		Params: map[string]any{"targetType": "feeds", "feedIds": []any{2, "1", 2, " 3 "}, "webEnabled": true},
	}), &created)
	require.Equal(t, targetFeeds, created.Link.TargetType)
	require.Equal(t, []string{"2", "1", "3"}, created.Link.FeedIDs)
	require.Equal(t, "少数派、B 站动态、阮一峰", created.Link.TargetName)

	// listTargets 分组与排序。
	var targets targetsPayload
	decodePayload(t, invokeAction(t, p, "listTargets", plugin.InvokeRequest{}), &targets)
	require.Equal(t, plugin.HostViewKeys, []string{
		targets.Views[0].Key, targets.Views[1].Key, targets.Views[2].Key, targets.Views[3].Key,
		targets.Views[4].Key, targets.Views[5].Key, targets.Views[6].Key,
	})
	require.Len(t, targets.Views, 7)
	require.Equal(t, "文章", targets.Views[0].Name)
	require.Len(t, targets.SmartFolders, 1)
	require.Equal(t, "12", targets.SmartFolders[0].ID)
	require.Len(t, targets.Folders, 2)
	require.Equal(t, "技术", targets.Folders[0].Name)
	require.Equal(t, "阅读", targets.Folders[1].Name)
	require.Len(t, targets.Feeds, 4)
}

func TestPublicHTMLJSONAtomSemantics(t *testing.T) {
	p, host, _ := newTestPlugin()
	published := "2026-12-28T08:05:00Z"
	host.folderEntries = map[string][]plugin.HostEntry{
		"7": {
			{
				ID:          "101",
				Title:       `<script>alert("x")</script> 标题`,
				URL:         `javascript:alert(1)`,
				Author:      "作者 <b>",
				FeedTitle:   "Feed & Co",
				PublishedAt: published,
				Summary:     `摘要 <b> & "quoted"`,
				Content:     `<p>正文</p>`,
			},
			{
				ID:          "102",
				Title:       "第二条",
				URL:         "https://example.com/post",
				FeedTitle:   "Feed 2",
				PublishedAt: "2026-12-29T01:02:00Z",
				Summary:     "第二摘要",
				Content:     "第二正文",
			},
		},
	}
	created := createLinkForTest(t, p, createInput{TargetType: targetFolder, TargetID: "7", WebEnabled: true}, "https://krss.example")
	token := created.Token

	// HTML 页面：转义、过滤危险 URL、日期本地格式、空安全。
	htmlResp, err := p.ServePublic(context.Background(), plugin.PublicHTTPRequest{
		Method: "GET", Path: "/" + token, BaseURL: "https://krss.example",
	})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, htmlResp.Status)
	require.Equal(t, contentTypeHTML, htmlResp.ContentType)
	body := string(htmlResp.Body)
	require.Contains(t, body, "&lt;script&gt;alert(&#34;x&#34;)&lt;/script&gt; 标题")
	require.NotContains(t, body, `<script>alert("x")</script>`)
	require.NotContains(t, body, "javascript:")
	require.Contains(t, body, `/share/`+token+`/feed.xml`)
	require.Contains(t, body, `/share/`+token+`/json`)
	when1 := formatLocal(mustTime(t, published))
	when2 := formatLocal(mustTime(t, "2026-12-29T01:02:00Z"))
	require.Contains(t, body, "Feed &amp; Co")
	require.Contains(t, body, "摘要 &lt;b&gt; &amp; &#34;quoted&#34;")
	require.Contains(t, body, when1)
	require.Contains(t, body, "更新于 "+when2) // 最新发布时间
	require.Contains(t, body, `href="https://example.com/post"`)
	require.Contains(t, body, "2 条")

	// JSON：白名单字段、时间 UTC RFC3339、空安全 URL、summary/content。
	jsonResp, err := p.ServePublic(context.Background(), plugin.PublicHTTPRequest{Method: "GET", Path: "/" + token + "/json"})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, jsonResp.Status)
	require.Equal(t, contentTypeJSON, jsonResp.ContentType)
	require.NotContains(t, string(jsonResp.Body), `<script>`)
	var payload shareJSONResponse
	require.NoError(t, json.Unmarshal(jsonResp.Body, &payload))
	require.Equal(t, "技术", payload.Share.Title)
	require.Equal(t, targetFolder, payload.Share.TargetType)
	require.Equal(t, "2026-12-29T01:02:00Z", payload.Share.UpdatedAt)
	require.Equal(t, 2, payload.Count)
	require.Equal(t, "101", payload.Entries[0].ID)
	require.Empty(t, payload.Entries[0].URL)
	require.Equal(t, "作者 <b>", payload.Entries[0].Author)
	require.Equal(t, "Feed & Co", payload.Entries[0].FeedTitle)
	require.Equal(t, published, payload.Entries[0].PublishedAt)
	require.Equal(t, `摘要 <b> & "quoted"`, payload.Entries[0].Summary)
	require.Equal(t, `<p>正文</p>`, payload.Entries[0].Content)
	require.Equal(t, "https://example.com/post", payload.Entries[1].URL)

	// Atom：XML 转义、绝对 self 链接、urn id、危险 URL 回落分享页。
	atomResp, err := p.ServePublic(context.Background(), plugin.PublicHTTPRequest{
		Method: "GET", Path: "/" + token + "/feed.xml", BaseURL: "https://krss.example",
	})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, atomResp.Status)
	require.Equal(t, contentTypeAtom, atomResp.ContentType)
	atom := string(atomResp.Body)
	require.Contains(t, atom, `xmlns="http://www.w3.org/2005/Atom"`)
	require.Contains(t, atom, `<id>urn:krss:share:`+token+`</id>`)
	require.Contains(t, atom, `<link rel="self" href="https://krss.example/share/`+token+`/feed.xml" type="application/atom+xml"></link>`)
	require.Contains(t, atom, `<id>urn:krss:entry:101</id>`)
	require.Contains(t, atom, `&lt;script&gt;alert(&#34;x&#34;)&lt;/script&gt; 标题`)
	require.Contains(t, atom, `href="https://krss.example/share/`+token+`"`)
	require.Contains(t, atom, `<author>`)
	require.Contains(t, atom, `<name>作者 &lt;b&gt;</name>`)
	require.Contains(t, atom, `<summary type="text">摘要 &lt;b&gt; &amp; &#34;quoted&#34;</summary>`)
	require.Contains(t, atom, `<updated>2026-12-29T01:02:00Z</updated>`)

	// HEAD 输出一致（宿主负责去 body）。
	headResp, err := p.ServePublic(context.Background(), plugin.PublicHTTPRequest{
		Method: "HEAD", Path: "/" + token + "/feed.xml", BaseURL: "https://krss.example",
	})
	require.NoError(t, err)
	require.Equal(t, atomResp, headResp)

	// 尾斜杠也接受；未知子路径 404 HTML。
	trailing, err := p.ServePublic(context.Background(), plugin.PublicHTTPRequest{Method: "GET", Path: "/" + token + "/"})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, trailing.Status)
	unknown, err := p.ServePublic(context.Background(), plugin.PublicHTTPRequest{Method: "GET", Path: "/" + token + "/other"})
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, unknown.Status)
	require.Equal(t, contentTypeHTML, unknown.ContentType)
	root, err := p.ServePublic(context.Background(), plugin.PublicHTTPRequest{Method: "GET", Path: "/"})
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, root.Status)
}

func TestPublicWebDisabledExpiredRevokedAndMissing(t *testing.T) {
	p, host, store := newTestPlugin()

	// webEnabled=false：HTML 404 样式错误页，JSON / Atom 照常。
	off := createLinkForTest(t, p, createInput{TargetType: targetView, TargetKey: "article", WebEnabled: false}, "")
	htmlResp := mustServe(t, p, "/"+off.Token, "")
	require.Equal(t, http.StatusNotFound, htmlResp.Status)
	require.Equal(t, contentTypeHTML, htmlResp.ContentType)
	require.Contains(t, string(htmlResp.Body), "链接不存在或已关闭")
	require.Contains(t, string(htmlResp.Body), "已关闭网页版")
	jsonResp := mustServe(t, p, "/"+off.Token+"/json", "")
	require.Equal(t, http.StatusOK, jsonResp.Status)
	require.Contains(t, string(jsonResp.Body), `"title":"文章"`)
	atomResp := mustServe(t, p, "/"+off.Token+"/feed.xml", "")
	require.Equal(t, http.StatusOK, atomResp.Status)
	require.Contains(t, string(atomResp.Body), "<title>文章</title>")

	// 过期：HTML 410 错误页；JSON / Atom 410 JSON 错误。
	exp := createLinkForTest(t, p, createInput{
		TargetType: targetView, TargetKey: "video", WebEnabled: true,
		ExpiresAt: fixedNow.Add(2 * time.Hour).Format(time.RFC3339),
	}, "")
	p.now = func() time.Time { return fixedNow.Add(3 * time.Hour) }
	htmlResp = mustServe(t, p, "/"+exp.Token, "")
	require.Equal(t, http.StatusGone, htmlResp.Status)
	require.Contains(t, string(htmlResp.Body), "链接已过期")
	jsonResp = mustServe(t, p, "/"+exp.Token+"/json", "")
	require.Equal(t, http.StatusGone, jsonResp.Status)
	require.Equal(t, contentTypeJSON, jsonResp.ContentType)
	require.JSONEq(t, `{"error":"share link expired"}`, string(jsonResp.Body))
	atomResp = mustServe(t, p, "/"+exp.Token+"/feed.xml", "")
	require.Equal(t, http.StatusGone, atomResp.Status)
	require.Equal(t, contentTypeJSON, atomResp.ContentType)
	p.now = func() time.Time { return fixedNow }

	// 撤销 / 未知 / 非法 token：404。
	revoked := createLinkForTest(t, p, createInput{TargetType: targetView, TargetKey: "article", WebEnabled: true}, "")
	require.NoError(t, p.revokeLink(context.Background(), revoked.ID))
	htmlResp = mustServe(t, p, "/"+revoked.Token, "")
	require.Equal(t, http.StatusNotFound, htmlResp.Status)
	require.Contains(t, string(htmlResp.Body), "链接不存在或已关闭")
	jsonResp = mustServe(t, p, "/"+revoked.Token+"/json", "")
	require.Equal(t, http.StatusNotFound, jsonResp.Status)
	require.JSONEq(t, `{"error":"share link not found"}`, string(jsonResp.Body))
	for _, bad := range []string{"/short", "/" + strings.Repeat("a", 33), "/%2e%2e%2f"} {
		resp := mustServe(t, p, bad, "")
		require.Equal(t, http.StatusNotFound, resp.Status)
	}

	// 目标被删除：folder 不存在 → HTML 404 / JSON 404 / list targetMissing。
	folder := createLinkForTest(t, p, createInput{TargetType: targetFolder, TargetID: "8", WebEnabled: true}, "")
	host.folders = []plugin.HostFolder{{ID: "7", Name: "技术"}}
	htmlResp = mustServe(t, p, "/"+folder.Token, "")
	require.Equal(t, http.StatusNotFound, htmlResp.Status)
	require.Contains(t, string(htmlResp.Body), "链接不存在或已关闭")
	jsonResp = mustServe(t, p, "/"+folder.Token+"/json", "")
	require.Equal(t, http.StatusNotFound, jsonResp.Status)
	require.JSONEq(t, `{"error":"share link not found"}`, string(jsonResp.Body))
	var listPayload struct {
		Links []LinkView `json:"links"`
	}
	decodePayload(t, invokeAction(t, p, "listLinks", plugin.InvokeRequest{}), &listPayload)
	var found *LinkView
	for i := range listPayload.Links {
		if listPayload.Links[i].Token == folder.Token {
			found = &listPayload.Links[i]
		}
	}
	require.NotNil(t, found)
	require.True(t, found.TargetMissing)
	require.Equal(t, "已删除的文件夹", found.TargetName)

	// 宿主短暂不可用：单个目标名解析失败只降级为 targetMissing，不拖垮整列 listLinks（旧 toSummary 口径）。
	host.foldersErr = &sdk.HostError{Op: "host/folders", Status: http.StatusServiceUnavailable, Reason: "temporarily unavailable"}
	listPayload.Links = nil
	decodePayload(t, invokeAction(t, p, "listLinks", plugin.InvokeRequest{}), &listPayload)
	found = nil
	for i := range listPayload.Links {
		if listPayload.Links[i].Token == folder.Token {
			found = &listPayload.Links[i]
		}
	}
	require.NotNil(t, found)
	require.True(t, found.TargetMissing)
	require.Empty(t, found.TargetName)
	host.foldersErr = nil

	// store 里的非法 JSON 记录不会让公开端点 500，listLinks 也会跳过。
	values, _ := store.List(context.Background(), collectionLinks, "")
	for token := range values {
		_ = token
	}
	require.NoError(t, store.Put(context.Background(), collectionLinks, strings.Repeat("z", 32), "{bad json"))
	resp := mustServe(t, p, "/"+strings.Repeat("z", 32), "")
	require.Equal(t, http.StatusNotFound, resp.Status)
	decodePayload(t, invokeAction(t, p, "listLinks", plugin.InvokeRequest{}), &listPayload)
	require.Len(t, listPayload.Links, len(values))
}

func TestPublicFeedsAndQueriesAndRecommendUnavailable(t *testing.T) {
	p, host, _ := newTestPlugin()

	// 4 个订阅标题规则：>3 取前两个 + 等 N 个订阅。
	link := createLinkForTest(t, p, createInput{TargetType: targetFeeds, FeedIDs: []string{"1", "2", "3", "4"}, WebEnabled: true}, "")
	require.Equal(t, "B 站动态、少数派 等 4 个订阅", link.TargetName)

	// 删除 2 个订阅后剩 2 个 → "A、B"；删到 3 个时用 "、" 连接。
	host.feeds = []plugin.HostFeed{{ID: "1", Title: "B 站动态"}, {ID: "2", Title: "少数派"}, {ID: "3", Title: "阮一峰"}}
	view, err := p.viewOf(context.Background(), Link{Token: link.Token, TargetType: targetFeeds, FeedIDs: []string{"1", "2", "3", "4"}}, "")
	require.NoError(t, err)
	require.Equal(t, "B 站动态、少数派、阮一峰", view.TargetName)
	require.False(t, view.TargetMissing)
	host.feeds = []plugin.HostFeed{{ID: "1", Title: "B 站动态"}, {ID: "2", Title: "少数派"}}
	view, err = p.viewOf(context.Background(), Link{Token: link.Token, TargetType: targetFeeds, FeedIDs: []string{"1", "2", "3", "4"}}, "")
	require.NoError(t, err)
	require.Equal(t, "B 站动态、少数派", view.TargetName)
	// 全部删除 → targetMissing，公开 404。
	host.feeds = nil
	host.entries = []plugin.HostEntry{}
	require.Equal(t, http.StatusNotFound, mustServe(t, p, "/"+link.Token+"/json", "").Status)
	host.feeds = []plugin.HostFeed{{ID: "1", Title: "B 站动态"}, {ID: "2", Title: "少数派"}, {ID: "3", Title: "阮一峰"}, {ID: "4", Title: "知乎日报"}}

	// feeds 公开条目的 HostEntriesQuery：保留原顺序、去重、limit=50。
	host.entriesQueries = nil
	host.entries = []plugin.HostEntry{{ID: "1", Title: "条目", PublishedAt: "2026-12-20T00:00:00Z", Content: "正文内容"}}
	resp := mustServe(t, p, "/"+link.Token+"/json", "")
	require.Equal(t, http.StatusOK, resp.Status)
	require.Len(t, host.entriesQueries, 1)
	require.Equal(t, plugin.HostEntriesQuery{FeedIDs: []string{"1", "2", "3", "4"}, Limit: 50}, host.entriesQueries[0])
	var payload shareJSONResponse
	require.NoError(t, json.Unmarshal(resp.Body, &payload))
	require.Equal(t, 1, payload.Count)
	require.Equal(t, "2026-12-20T00:00:00Z", payload.Share.UpdatedAt)
	require.Contains(t, string(resp.Body), `"content":"正文内容"`) // entries:full 下正文透传

	// 空条目：updatedAt 回落链接创建时间，HTML 显示暂无内容。
	host.entries = nil
	emptyLink := createLinkForTest(t, p, createInput{TargetType: targetView, TargetKey: "article", WebEnabled: true}, "")
	html := mustServe(t, p, "/"+emptyLink.Token, "")
	require.Equal(t, http.StatusOK, html.Status)
	require.Contains(t, string(html.Body), "暂无内容")
	require.Contains(t, string(html.Body), "0 条")
	require.Contains(t, string(html.Body), formatLocal(fixedNow))
	jsonResp := mustServe(t, p, "/"+emptyLink.Token+"/json", "")
	require.NoError(t, json.Unmarshal(jsonResp.Body, &payload))
	require.Equal(t, 0, payload.Count)
	require.NotNil(t, payload.Entries)
	require.Equal(t, fixedNow.Format(time.RFC3339), payload.Share.UpdatedAt)

	// 各目标查询形状：view / folder / smart_folder。
	host.entriesQueries = nil
	folderLink := createLinkForTest(t, p, createInput{TargetType: targetFolder, TargetID: "7", WebEnabled: true}, "")
	smartLink := createLinkForTest(t, p, createInput{TargetType: targetSmartFolder, TargetID: "12", WebEnabled: true}, "")
	_ = mustServe(t, p, "/"+emptyLink.Token+"/json", "")
	_ = mustServe(t, p, "/"+folderLink.Token+"/json", "")
	_ = mustServe(t, p, "/"+smartLink.Token+"/json", "")
	require.Equal(t, plugin.HostEntriesQuery{View: "article", Limit: 50}, host.entriesQueries[0])
	require.Equal(t, plugin.HostEntriesQuery{FolderID: "7", Limit: 50}, host.entriesQueries[1])
	require.Equal(t, plugin.HostEntriesQuery{FilterID: "12", Limit: 50}, host.entriesQueries[2])

	// 推荐服务不可用：503（HTML 样式页 / JSON 结构化错误）。
	recLink := createLinkForTest(t, p, createInput{TargetType: targetView, TargetKey: "recommended", WebEnabled: true}, "")
	host.entriesErr = &sdk.HostError{Op: "host/entries", Status: http.StatusServiceUnavailable, Reason: "recommended unavailable"}
	htmlResp := mustServe(t, p, "/"+recLink.Token, "")
	require.Equal(t, http.StatusServiceUnavailable, htmlResp.Status)
	require.Contains(t, string(htmlResp.Body), "暂时不可用")
	jsonResp = mustServe(t, p, "/"+recLink.Token+"/json", "")
	require.Equal(t, http.StatusServiceUnavailable, jsonResp.Status)
	require.JSONEq(t, `{"error":"recommended feed temporarily unavailable"}`, string(jsonResp.Body))

	// 宿主数据接口一般性故障：503，不回显内部原因。
	host.entriesErr = errors.New("boom secret")
	jsonResp = mustServe(t, p, "/"+recLink.Token+"/json", "")
	require.Equal(t, http.StatusServiceUnavailable, jsonResp.Status)
	require.JSONEq(t, `{"error":"share service temporarily unavailable"}`, string(jsonResp.Body))
	require.NotContains(t, string(jsonResp.Body), "boom")

	// 宿主没授权/读取失败时，面板动作返回可读错误（不 panic）。
	host.feedsErr = &sdk.HostError{Op: "host/feeds", Status: http.StatusForbidden, Reason: "permission denied"}
	_, err = invokeActionErr(p, "listTargets", plugin.InvokeRequest{})
	require.Error(t, err)
	require.ErrorContains(t, err, "授权")
	host.feedsErr = nil
}

func TestUIAssetsAndManifestConsistency(t *testing.T) {
	p := New(nil, nil)
	assets := p.UIAssets()
	for _, name := range []string{"index.html", "app.js", "style.css", "dialog.html", "dialog.js"} {
		raw, err := io.ReadAll(mustOpen(t, assets, name))
		require.NoError(t, err)
		require.NotEmpty(t, raw)
	}
	index, err := io.ReadAll(mustOpen(t, assets, "index.html"))
	require.NoError(t, err)
	html := string(index)
	require.Contains(t, html, `src="./bridge.js"`)
	require.Contains(t, html, `src="./app.js"`)
	require.Contains(t, html, `href="./style.css"`)
	// 沙箱 iframe 可能未放行 allow-forms：生成按钮必须是 type=button 并走 click，
	// 不能依赖原生 form submit（踩过坑：点击被浏览器静默拦掉）。
	require.Contains(t, html, `id="create-btn"`)
	require.Contains(t, html, `class="sl-btn sl-btn-primary sl-create-btn" type="button"`)
	require.NotContains(t, html, "http://")
	require.NotContains(t, html, "https://")
	// 扁平后的设置页：不再有独立页头标题 / 介绍 / 内层卡片。
	require.NotContains(t, html, `class="sl-head"`)
	require.NotContains(t, html, `class="sl-title"`)
	require.NotContains(t, html, `class="sl-intro"`)
	require.NotContains(t, html, `class="sl-panel"`)
	require.NotContains(t, html, `sl-subcard`)
	appJS, err := io.ReadAll(mustOpen(t, assets, "app.js"))
	require.NoError(t, err)
	require.Contains(t, string(appJS), `els["create-btn"].addEventListener("click", submitCreate)`)
	require.NotContains(t, string(appJS), "http://")
	require.NotContains(t, string(appJS), "https://")

	// 右键配置弹框页面：bridge 调 createLink、关闭走 krss.close；按钮全是 type=button、不依赖 form submit。
	dialogHTML, err := io.ReadAll(mustOpen(t, assets, "dialog.html"))
	require.NoError(t, err)
	dialog := string(dialogHTML)
	require.Contains(t, dialog, `src="./bridge.js"`)
	require.Contains(t, dialog, `src="./dialog.js"`)
	require.Contains(t, dialog, `id="dialog-target-badge"`)
	// 标题与关闭由宿主 PluginModal 提供，弹框页内不重复渲染标题/第二个关闭按钮
	require.NotContains(t, dialog, `id="dialog-target-name"`)
	require.NotContains(t, dialog, `id="close-btn"`)
	require.Contains(t, dialog, `id="submit-btn"`)
	require.Contains(t, dialog, `id="done-btn"`)
	require.Contains(t, dialog, `id="result-links"`)
	require.Contains(t, dialog, `type="button"`)
	require.NotContains(t, dialog, "<form")
	require.NotContains(t, dialog, "http://")
	require.NotContains(t, dialog, "https://")
	dialogJS, err := io.ReadAll(mustOpen(t, assets, "dialog.js"))
	require.NoError(t, err)
	dialogScript := string(dialogJS)
	require.Contains(t, dialogScript, "window.krss")
	require.Contains(t, dialogScript, `actions.invoke`)
	require.Contains(t, dialogScript, `"createLink"`)
	require.Contains(t, dialogScript, "krss.close()")
	require.NotContains(t, dialogScript, "http://")
	require.NotContains(t, dialogScript, "https://")

	// 贡献声明：settings.section 富页面（空 label 不渲染标题）+ 隐藏动作 + 两个右键挂点。
	var panel *plugin.Contribution
	var surfaces = map[string]int{}
	for _, c := range p.Contributions() {
		surfaces[string(c.Surface)]++
		if c.Surface == plugin.SurfaceSettingsSection && c.Page != "" {
			panel = &c
		}
		if c.Action == "shareFolder" || c.Action == "shareFilter" {
			require.Equal(t, plugin.SelectionNone, c.Selection)
			require.Equal(t, "分享", c.Label)
		}
	}
	require.NotNil(t, panel)
	require.Equal(t, "", panel.Label)
	require.Equal(t, "index.html", panel.Page)
	require.Equal(t, 640, panel.Height)
	require.Equal(t, 1, surfaces[string(plugin.SurfaceFolderContextMenu)])
	require.Equal(t, 1, surfaces[string(plugin.SurfaceFilterContextMenu)])
}

func mustOpen(t *testing.T, fsys fs.FS, name string) fs.File {
	t.Helper()
	f, err := fsys.Open(name)
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func createLinkForTest(t *testing.T, p *Plugin, in createInput, baseURL string) LinkView {
	t.Helper()
	view, err := p.createLink(context.Background(), in, baseURL)
	require.NoError(t, err)
	return view
}

func mustServe(t *testing.T, p *Plugin, path, baseURL string) plugin.PublicHTTPResponse {
	t.Helper()
	resp, err := p.ServePublic(context.Background(), plugin.PublicHTTPRequest{Method: "GET", Path: path, BaseURL: baseURL})
	require.NoError(t, err)
	return resp
}

func mustTime(t *testing.T, raw string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, raw)
	require.NoError(t, err)
	return parsed
}
