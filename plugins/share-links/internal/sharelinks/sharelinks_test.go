package sharelinks

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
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
	// 复用同一个目标结构体解码时先清零，避免 JSON 省略字段残留上一次的旧值。
	rv := reflect.ValueOf(out)
	if rv.Kind() == reflect.Pointer && !rv.IsNil() {
		rv.Elem().Set(reflect.Zero(rv.Elem().Type()))
	}
	require.NoError(t, json.Unmarshal(res.Payload, out))
}

func TestShareModalFolderAndFilter(t *testing.T) {
	p, _, store := newTestPlugin()

	// 文件夹右键：返回宿主原生 formModal（FormSpec），不在此创建链接。
	folderID := int64(7)
	res := invokeAction(t, p, "shareFolder", plugin.InvokeRequest{
		Selection: plugin.Selection{FolderID: &folderID},
	})
	require.Equal(t, plugin.ResultKindFormModal, res.Kind)
	var spec plugin.FormSpec
	decodePayload(t, res, &spec)
	require.Contains(t, spec.Title.Literal, "技术")
	require.Equal(t, "md", spec.Size)
	require.Equal(t, "createLink", spec.Submit.Action)
	require.Equal(t, plugin.SurfaceSettingsSection, spec.Submit.Surface)
	require.Equal(t, targetFolder, spec.Submit.Params["targetType"])
	require.Equal(t, "7", spec.Submit.Params["targetId"])
	require.Len(t, spec.Fields, 2)
	require.Equal(t, "expiryDays", spec.Fields[0].Key)
	require.Equal(t, "select", spec.Fields[0].Type)
	require.Equal(t, "30", spec.Fields[0].Default)
	require.Equal(t, []plugin.DeclarativeOption{
		{Value: "1", Label: plugin.Plain("1 天")},
		{Value: "7", Label: plugin.Plain("7 天")},
		{Value: "30", Label: plugin.Plain("30 天")},
		{Value: "0", Label: plugin.Plain("永久")},
	}, spec.Fields[0].Options)
	require.Equal(t, "webEnabled", spec.Fields[1].Key)
	require.Equal(t, "switch", spec.Fields[1].Type)
	require.Equal(t, true, spec.Fields[1].Default)
	require.Equal(t, "取消", spec.CancelLabel.Literal)

	// 智能文件夹右键。
	filterID := int64(12)
	res = invokeAction(t, p, "shareFilter", plugin.InvokeRequest{
		Selection: plugin.Selection{FilterID: &filterID},
	})
	require.Equal(t, plugin.ResultKindFormModal, res.Kind)
	decodePayload(t, res, &spec)
	require.Contains(t, spec.Title.Literal, "我的智能视图")
	require.Equal(t, targetSmartFolder, spec.Submit.Params["targetType"])
	require.Equal(t, "12", spec.Submit.Params["targetId"])

	// 只开表单，不创建链接记录。
	values, err := store.List(context.Background(), collectionLinks, "")
	require.NoError(t, err)
	require.Len(t, values, 0)

	// params 兼容 string / float64 / json.Number。
	for _, raw := range []any{"7", float64(7), json.Number("7")} {
		res = invokeAction(t, p, "shareFolder", plugin.InvokeRequest{Params: map[string]any{"folderId": raw}})
		decodePayload(t, res, &spec)
		require.Contains(t, spec.Title.Literal, "技术")
		require.Equal(t, "7", spec.Submit.Params["targetId"])
	}
	// req.Filter 兜底。
	res = invokeAction(t, p, "shareFilter", plugin.InvokeRequest{
		Filter: &model.Filter{ID: 12, Name: "我的智能视图", Kind: "view"},
	})
	decodePayload(t, res, &spec)
	require.Equal(t, "12", spec.Submit.Params["targetId"])

	// 英文界面：标题/字段/按钮全部英文。
	res = invokeAction(t, p, "shareFolder", plugin.InvokeRequest{
		Selection: plugin.Selection{FolderID: &folderID},
		Lang:      "en-US",
	})
	decodePayload(t, res, &spec)
	require.Equal(t, "Share folder: 技术", spec.Title.Literal)
	require.Equal(t, "Create link", spec.Submit.Label.Literal)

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

	// 默认 webEnabled=true；视图 key 合法。createLink 返回宿主链接结果模态框（LinkResultSpec）。
	res := invokeAction(t, p, "createLink", plugin.InvokeRequest{
		BaseURL: "https://krss.example",
		Params:  map[string]any{"targetType": "view", "targetKey": "article", "expiresAt": fixedNow.Add(24 * time.Hour).Format(time.RFC3339)},
	})
	require.Equal(t, plugin.ResultKindLinkResult, res.Kind)
	var createdSpec plugin.LinkResultSpec
	decodePayload(t, res, &createdSpec)
	require.Len(t, createdSpec.Items, 3)
	require.Regexp(t, `^https://krss\.example/share/[A-Za-z0-9_-]{32}$`, createdSpec.Items[0].URL)
	require.True(t, createdSpec.Items[0].Open)
	require.Equal(t, createdSpec.Items[0].URL+"/json", createdSpec.Items[1].URL)
	require.Equal(t, createdSpec.Items[0].URL+"/feed.xml", createdSpec.Items[2].URL)
	createdLink := linkByToken(t, p, strings.TrimPrefix(createdSpec.Items[0].URL, "https://krss.example/share/"))
	require.Equal(t, targetView, createdLink.TargetType)
	require.Equal(t, "article", createdLink.TargetKey)
	require.Equal(t, "文章", createdLink.TargetName)
	require.True(t, createdLink.WebEnabled)
	require.Equal(t, fixedNow.Add(24*time.Hour).Format(time.RFC3339), createdLink.ExpiresAt)

	// webEnabled=false 显式关闭：只返回 JSON/Atom 两个链接，不展示网页链接。
	res = invokeAction(t, p, "createLink", plugin.InvokeRequest{
		Params: map[string]any{"targetType": "view", "targetKey": "recommended", "webEnabled": false},
	})
	require.Equal(t, plugin.ResultKindLinkResult, res.Kind)
	decodePayload(t, res, &createdSpec)
	require.Len(t, createdSpec.Items, 2)
	require.Equal(t, "JSON", createdSpec.Items[0].Label.Literal)
	require.Equal(t, "Atom", createdSpec.Items[1].Label.Literal)
	require.False(t, createdSpec.Items[0].Open)
	createdOff := linkByToken(t, p, strings.TrimSuffix(strings.TrimPrefix(createdSpec.Items[0].URL, "/share/"), "/json"))
	require.False(t, createdOff.WebEnabled)
	require.Empty(t, createdOff.ExpiresAt)
	require.Equal(t, "推荐", createdOff.TargetName)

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
	}), &createdSpec)
	createdFeeds := linkByToken(t, p, strings.TrimSuffix(strings.TrimPrefix(createdSpec.Items[0].URL, "/share/"), "/json"))
	require.Equal(t, targetFeeds, createdFeeds.TargetType)
	require.Equal(t, []string{"2", "1", "3"}, createdFeeds.FeedIDs)
	require.Equal(t, "少数派、B 站动态、阮一峰", createdFeeds.TargetName)

	// 声明式面板表单字段：target 前缀 + feeds 多选 + expiryDays，互斥且校验。
	decodePayload(t, invokeAction(t, p, "createLink", plugin.InvokeRequest{
		BaseURL: "https://krss.example",
		Params:  map[string]any{"target": "folder:7", "feeds": []any{}, "expiryDays": "7", "webEnabled": true},
	}), &createdSpec)
	require.Len(t, createdSpec.Items, 3)
	fromPanel := linkByToken(t, p, strings.TrimPrefix(createdSpec.Items[0].URL, "https://krss.example/share/"))
	require.Equal(t, targetFolder, fromPanel.TargetType)
	require.Equal(t, "7", fromPanel.TargetID)
	require.Equal(t, fixedNow.Add(7*24*time.Hour).Format(time.RFC3339), fromPanel.ExpiresAt)

	decodePayload(t, invokeAction(t, p, "createLink", plugin.InvokeRequest{
		Params: map[string]any{"target": "", "feeds": []any{"1", "2"}, "expiryDays": "0", "webEnabled": false},
	}), &createdSpec)
	require.Len(t, createdSpec.Items, 2)
	fromPanelFeeds := linkByToken(t, p, strings.TrimSuffix(strings.TrimPrefix(createdSpec.Items[0].URL, "/share/"), "/json"))
	require.Equal(t, targetFeeds, fromPanelFeeds.TargetType)
	require.Equal(t, []string{"1", "2"}, fromPanelFeeds.FeedIDs)
	require.Empty(t, fromPanelFeeds.ExpiresAt)
	require.False(t, fromPanelFeeds.WebEnabled)

	_, err = invokeActionErr(p, "createLink", plugin.InvokeRequest{Params: map[string]any{"target": "folder:7", "feeds": []any{"1"}}})
	require.ErrorContains(t, err, "不能同时选择")
	_, err = invokeActionErr(p, "createLink", plugin.InvokeRequest{Params: map[string]any{"target": "", "feeds": []any{}}})
	require.ErrorContains(t, err, "请选择分享目标或至少一个订阅")
	_, err = invokeActionErr(p, "createLink", plugin.InvokeRequest{Params: map[string]any{"target": "bad:7"}})
	require.ErrorContains(t, err, "无效的分享目标")
	_, err = invokeActionErr(p, "createLink", plugin.InvokeRequest{Params: map[string]any{"target": "view:article", "expiryDays": "abc"}})
	require.ErrorContains(t, err, "无效的有效期")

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

func TestDeclarativePanelAndManifestConsistency(t *testing.T) {
	p, _, _ := newTestPlugin()

	// 贡献声明：settings.section 宿主声明式面板 + 隐藏动作 + 两个右键挂点；不再有 page/ui 资产。
	var panel *plugin.Contribution
	surfaces := map[string]int{}
	for _, c := range p.Contributions() {
		surfaces[string(c.Surface)]++
		require.Empty(t, c.Page, "不应再发布沙箱页面贡献")
		if c.Surface == plugin.SurfaceSettingsSection && c.Panel {
			panel = &c
		}
		if c.Action == "shareFolder" || c.Action == "shareFilter" {
			require.Equal(t, plugin.SelectionNone, c.Selection)
			require.Equal(t, "分享", c.Label)
		}
	}
	require.NotNil(t, panel)
	require.Equal(t, "", panel.Label)
	require.Equal(t, "settingsPanel", panel.Action)
	require.True(t, panel.Panel)
	require.Equal(t, 1, surfaces[string(plugin.SurfaceFolderContextMenu)])
	require.Equal(t, 1, surfaces[string(plugin.SurfaceFilterContextMenu)])
	require.NotContains(t, p.Meta().Permissions, plugin.PermissionUICustom)

	// settingsPanel 动作：无链接时返回 表单 + 空态列表的 PanelSpec（中文）。
	emptyRes := invokeAction(t, p, "settingsPanel", plugin.InvokeRequest{BaseURL: "https://krss.example"})
	require.Equal(t, plugin.ResultKindPanel, emptyRes.Kind)
	var spec plugin.PanelSpec
	decodePayload(t, emptyRes, &spec)
	require.Len(t, spec.Sections, 2)
	form := spec.Sections[0]
	require.Equal(t, "form", form.Type)
	require.Equal(t, "新建分享", form.Title.Literal)
	require.NotNil(t, form.Submit)
	require.Equal(t, "createLink", form.Submit.Action)
	require.Equal(t, plugin.SurfaceSettingsSection, form.Submit.Surface)
	require.Len(t, form.Fields, 4)
	require.Equal(t, "target", form.Fields[0].Key)
	require.Equal(t, "select", form.Fields[0].Type)
	require.Equal(t, "target", form.Fields[0].ExclusiveGroup)
	require.Len(t, form.Fields[0].Sections, 3)
	require.Equal(t, "内容视图", form.Fields[0].Sections[0].Label.Literal)
	require.Len(t, form.Fields[0].Sections[0].Options, 7)
	require.Equal(t, "view:article", form.Fields[0].Sections[0].Options[0].Value)
	require.Equal(t, "智能文件夹", form.Fields[0].Sections[1].Label.Literal)
	require.Equal(t, "smart_folder:12", form.Fields[0].Sections[1].Options[0].Value)
	require.Equal(t, "订阅文件夹", form.Fields[0].Sections[2].Label.Literal)
	require.Equal(t, "folder:7", form.Fields[0].Sections[2].Options[0].Value)
	require.Equal(t, "folder:8", form.Fields[0].Sections[2].Options[1].Value)
	require.Equal(t, 1, form.Fields[0].Sections[2].Options[1].Depth)
	require.Equal(t, "feeds", form.Fields[1].Key)
	require.Equal(t, "multiSelect", form.Fields[1].Type)
	require.True(t, form.Fields[1].Searchable)
	require.Equal(t, "target", form.Fields[1].ExclusiveGroup)
	require.Len(t, form.Fields[1].Options, 4)
	require.Equal(t, "expiryDays", form.Fields[2].Key)
	require.Equal(t, "30", form.Fields[2].Default)
	require.Equal(t, "webEnabled", form.Fields[3].Key)
	require.Equal(t, "switch", form.Fields[3].Type)
	require.Equal(t, true, form.Fields[3].Default)
	require.Len(t, form.Rules, 1)
	require.Equal(t, "anyOf", form.Rules[0].Type)
	require.Equal(t, []string{"target", "feeds"}, form.Rules[0].Keys)
	list := spec.Sections[1]
	require.Equal(t, "linkList", list.Type)
	require.Equal(t, "已有链接", list.Title.Literal)
	require.Equal(t, "0 条", list.Count.Literal)
	require.Empty(t, list.Rows)
	require.Equal(t, "还没有分享链接", list.EmptyTitle.Literal)
	require.NotNil(t, spec.Refresh)
	require.Equal(t, "settingsPanel", spec.Refresh.Action)
	require.Equal(t, "刷新", spec.Refresh.Label.Literal)

	// 创建两条链接（一条 web 关闭、一条永久）后：列表行包含徽标/meta/链接/两段撤销。
	created := createLinkForTest(t, p, createInput{TargetType: targetFolder, TargetID: "7", WebEnabled: true, ExpiresAt: fixedNow.Add(7 * 24 * time.Hour).Format(time.RFC3339)}, "https://krss.example")
	_ = created
	_ = createLinkForTest(t, p, createInput{TargetType: targetView, TargetKey: "article", WebEnabled: false}, "https://krss.example")
	panelRes := invokeAction(t, p, "settingsPanel", plugin.InvokeRequest{BaseURL: "https://krss.example"})
	decodePayload(t, panelRes, &spec)
	list = spec.Sections[1]
	require.Equal(t, "2 条", list.Count.Literal)
	require.Len(t, list.Rows, 2)
	var folderRow, viewRow plugin.PanelRow
	for _, row := range list.Rows {
		if row.Title.Literal == "技术" {
			folderRow = row
		} else {
			viewRow = row
		}
	}
	require.NotEmpty(t, folderRow.Key)
	require.Len(t, folderRow.Badges, 2)
	require.Equal(t, "文件夹", folderRow.Badges[0].Label.Literal)
	require.Equal(t, "有效", folderRow.Badges[1].Label.Literal)
	require.Equal(t, "success", folderRow.Badges[1].Tone)
	require.Len(t, folderRow.Links, 3)
	require.Equal(t, "网页", folderRow.Links[0].Label.Literal)
	require.True(t, folderRow.Links[0].Open)
	require.Equal(t, "JSON", folderRow.Links[1].Label.Literal)
	require.Equal(t, "Atom", folderRow.Links[2].Label.Literal)
	require.Contains(t, strings.Join(textStrings(folderRow.Meta), " | "), "创建于")
	require.Contains(t, strings.Join(textStrings(folderRow.Meta), " | "), "有效期至")
	require.Len(t, folderRow.Actions, 1)
	revoke := folderRow.Actions[0]
	require.Equal(t, "revokeLink", revoke.Action)
	require.Equal(t, "danger", revoke.Style)
	require.Equal(t, "settings.section", string(revoke.Surface))
	require.Equal(t, folderRow.Key, revoke.Params["id"])
	require.NotEmpty(t, revoke.Confirm.Literal)
	require.Equal(t, "确认撤销", revoke.ConfirmLabel.Literal)

	// web 关闭：只展示 JSON/Atom 两个链接，meta 提示网页版已关闭，徽标类型为内容视图。
	require.Equal(t, "文章", viewRow.Title.Literal)
	require.Equal(t, "内容视图", viewRow.Badges[0].Label.Literal)
	require.Len(t, viewRow.Links, 2)
	require.Equal(t, "JSON", viewRow.Links[0].Label.Literal)
	require.Contains(t, strings.Join(textStrings(viewRow.Meta), " | "), "网页版已关闭")
	require.Contains(t, strings.Join(textStrings(viewRow.Meta), " | "), "永久有效")

	// 英文界面：静态与动态文案都切英文。
	enRes := invokeAction(t, p, "settingsPanel", plugin.InvokeRequest{BaseURL: "https://krss.example", Lang: "en"})
	var enSpec plugin.PanelSpec
	decodePayload(t, enRes, &enSpec)
	require.Equal(t, "New share", enSpec.Sections[0].Title.Literal)
	require.Equal(t, "Existing links", enSpec.Sections[1].Title.Literal)
	require.Equal(t, "2 links", enSpec.Sections[1].Count.Literal)
	require.Equal(t, "Share target", enSpec.Sections[0].Fields[0].Label.Literal)
	require.Equal(t, "Active", enSpec.Sections[1].Rows[0].Badges[1].Label.Literal)

	// 宿主数据接口失败：settingsPanel 返回错误，宿主显示错误 + 重试。
	p.host.(*fakeHost).feedsErr = &sdk.HostError{Op: "host/feeds", Status: http.StatusForbidden, Reason: "permission denied"}
	_, err := invokeActionErr(p, "settingsPanel", plugin.InvokeRequest{})
	require.ErrorContains(t, err, "授权")
	p.host.(*fakeHost).feedsErr = nil
}

func textStrings(items []plugin.Text) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.Literal)
	}
	return out
}

// linkByToken 经 listLinks 按 token 找回创建出的 LinkView（createLink 返回的是展示规格，不含内部字段）。
func linkByToken(t *testing.T, p *Plugin, token string) LinkView {
	t.Helper()
	var payload struct {
		Links []LinkView `json:"links"`
	}
	decodePayload(t, invokeAction(t, p, "listLinks", plugin.InvokeRequest{}), &payload)
	for _, link := range payload.Links {
		if link.Token == token {
			return link
		}
	}
	t.Fatalf("link token %q not found in listLinks", token)
	return LinkView{}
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
