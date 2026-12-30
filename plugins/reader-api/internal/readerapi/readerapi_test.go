package readerapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/kue02/krss/sdk/plugin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testPassword = "dedicated-password-1234567890"
const testBaseURL = "https://reader.example.com"

func testConfig() Config {
	return Config{GReaderEnabled: true, FeverEnabled: true, GReaderUsername: "krss", GReaderPassword: testPassword, FeverUsername: "krss", FeverPassword: testPassword}
}

func newTestFixture() (*Plugin, *fakeHost, *memStore, Config) {
	store := newMemStore()
	cfg := testConfig()
	store.setConfig(cfg)
	host := newFakeHost()
	host.feeds = []plugin.HostFeed{
		{ID: "101", Title: "Tech Blog", URL: "https://tech.example/feed", SiteURL: "https://tech.example", FolderID: "11", IconPath: "icons/101.png", LastFetchedAt: "2026-12-29T12:00:00Z"},
		{ID: "102", Title: "AI Weekly", URL: "https://ai.example/rss", SiteURL: "https://ai.example", FolderID: "12", LastFetchedAt: "2026-12-29T11:00:00Z"},
		{ID: "103", Title: "Loose Feed", URL: "https://loose.example/feed", SiteURL: "https://loose.example", LastFetchedAt: "2026-12-28T12:00:00Z"},
	}
	host.folders = []plugin.HostFolder{
		{ID: "11", Name: "Tech"},
		{ID: "12", Name: "AI", ParentID: "11"},
		{ID: "13", Name: "Empty"},
	}
	host.entries = []plugin.HostEntry{
		{
			ID: "201", FeedID: "101", FeedTitle: "Tech Blog", Title: "Alpha & <news>", URL: "https://tech.example/201",
			Author: "Alice", PublishedAt: "2026-12-28T10:00:00Z", CreatedAt: "2026-12-28T09:00:00Z", UpdatedAt: "2026-12-28T11:00:00Z",
			Summary: "sum & <x>", Content: "<p>Hi &amp; there</p>", Read: false, Starred: false,
			ThumbnailURL: "https://cdn.example/thumb.png", EnclosureURL: "https://cdn.example/a.mp3", EnclosureType: "audio/mpeg",
		},
		{
			ID: "202", FeedID: "102", FeedTitle: "AI Weekly", Title: "Beta needle", URL: "https://ai.example/202",
			Author: "Bob", PublishedAt: "2026-12-29T10:00:00Z", CreatedAt: "2026-12-29T09:00:00Z", UpdatedAt: "2026-12-29T10:05:00Z",
			Summary: "summary beta", Content: "", Read: true, Starred: true,
		},
		{
			ID: "203", FeedID: "101", FeedTitle: "Tech Blog", Title: "Gamma needle", URL: "https://tech.example/203",
			Author: "Alice", PublishedAt: "2026-12-27T10:00:00Z", CreatedAt: "2026-12-27T09:00:00Z",
			Summary: "gamma", Content: "<p>gamma full</p>", Read: false, Starred: true,
		},
		{
			ID: "204", FeedID: "103", FeedTitle: "Loose Feed", Title: "Delta", URL: "https://loose.example/204",
			PublishedAt: "2026-12-26T10:00:00Z", Summary: "delta", Content: "", Read: false, Starred: false,
		},
		{
			ID: "205", FeedID: "102", FeedTitle: "AI Weekly", Title: "Epsilon", URL: "https://ai.example/205",
			PublishedAt: "2026-12-25T10:00:00Z", Summary: "epsilon", Content: "<p>eps</p>", Read: false, Starred: false,
		},
		{
			ID: "206", FeedID: "103", FeedTitle: "Loose Feed", Title: "Zeta", URL: "https://loose.example/206",
			PublishedAt: "2026-12-24T10:00:00Z", Summary: "zeta", Content: "<p>zeta</p>", Read: true, Starred: false,
		},
		{
			ID: "207", FeedID: "103", FeedTitle: "Loose Feed", Title: "Eta", URL: "https://loose.example/207",
			PublishedAt: "2026-12-23T10:00:00Z", Summary: "<b>&</b>", Content: "", Read: false, Starred: false,
		},
	}
	p := New(host, store)
	p.now = func() time.Time { return time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC) }
	return p, host, store, cfg
}

func gRequest(p *Plugin, cfg Config, method, fullPath string, values url.Values, headers map[string]string, withAuth bool) plugin.APIHTTPResponse {
	req := plugin.APIHTTPRequest{
		Prefix:  "/api/greader.php",
		Method:  method,
		Path:    fullPath,
		BaseURL: testBaseURL,
		Headers: map[string]string{},
	}
	if withAuth && method == "GET" {
		req.Headers["Authorization"] = "GoogleLogin auth=" + cfg.authToken()
	}
	if withAuth && (method == "POST" || method == "PUT") {
		req.Headers["Authorization"] = "GoogleLogin auth=" + cfg.authToken()
	}
	for k, v := range headers {
		req.Headers[k] = v
	}
	if values != nil {
		if method == "GET" || method == "HEAD" {
			req.Query = values.Encode()
		} else {
			req.Body = []byte(values.Encode())
			if _, ok := req.Headers["Content-Type"]; !ok {
				req.Headers["Content-Type"] = "application/x-www-form-urlencoded"
			}
		}
	}
	resp, err := p.ServeAPI(context.Background(), req)
	if err != nil {
		panic(err)
	}
	return resp
}

func decodeJSON(t *testing.T, resp plugin.APIHTTPResponse) map[string]any {
	t.Helper()
	var out map[string]any
	require.NoError(t, json.Unmarshal(resp.Body, &out), "body: %s", string(resp.Body))
	return out
}

func TestClientLoginAndGReaderAuth(t *testing.T) {
	p, _, _, cfg := newTestFixture()

	// ClientLogin 成功：文本格式
	resp := gRequest(p, cfg, "POST", "/api/greader.php/accounts/ClientLogin", url.Values{
		"Email": {cfg.GReaderUsername}, "Passwd": {cfg.GReaderPassword},
	}, nil, false)
	require.Equal(t, 200, resp.Status)
	auth := cfg.authToken()
	assert.Contains(t, string(resp.Body), "SID="+auth+"\n")
	assert.Contains(t, string(resp.Body), "LSID=null\n")
	assert.Contains(t, string(resp.Body), "Auth="+auth+"\n")
	assert.Equal(t, "text/plain; charset=US-ASCII", resp.ContentType)

	// ClientLogin 成功后用返回的 Auth 走 GoogleLogin（完整 username/hash）
	resp = gRequest(p, cfg, "GET", "/api/greader.php/reader/api/0/user-info", nil, map[string]string{
		"Authorization": "GoogleLogin auth=" + auth,
	}, false)
	require.Equal(t, 200, resp.Status)
	info := decodeJSON(t, resp)
	assert.Equal(t, "krss", info["userName"])
	assert.Equal(t, "krss", info["userId"])

	// ClientLogin JSON 格式
	resp = gRequest(p, cfg, "POST", "/reader/accounts/ClientLogin", url.Values{
		"Email": {cfg.GReaderUsername}, "Passwd": {cfg.GReaderPassword}, "output": {"json"},
	}, nil, false)
	require.Equal(t, 200, resp.Status)
	loginJSON := decodeJSON(t, resp)
	assert.Equal(t, auth, loginJSON["Auth"])
	assert.Equal(t, auth, loginJSON["SID"])

	// 错误密码：401 + 响应头
	resp = gRequest(p, cfg, "POST", "/reader/accounts/ClientLogin", url.Values{
		"Email": {cfg.GReaderUsername}, "Passwd": {"wrong"},
	}, nil, false)
	require.Equal(t, 401, resp.Status)
	assert.Equal(t, "true", resp.Headers["X-Reader-Google-Bad-Token"])
	assert.Contains(t, resp.Headers["WWW-Authenticate"], "Basic")
	assert.Equal(t, "Unauthorized\r\n", string(resp.Body))

	// Basic 认证
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte(cfg.GReaderUsername+":"+cfg.GReaderPassword))
	resp = gRequest(p, cfg, "GET", "/reader/api/0/user-info", nil, map[string]string{"Authorization": basic}, false)
	require.Equal(t, 200, resp.Status)
	// 错误 Basic
	badBasic := "Basic " + base64.StdEncoding.EncodeToString([]byte(cfg.GReaderUsername+":nope"))
	resp = gRequest(p, cfg, "GET", "/reader/api/0/user-info", nil, map[string]string{"Authorization": badBasic}, false)
	require.Equal(t, 401, resp.Status)

	// token 需要认证，Basic 通过后返回 actionToken
	resp = gRequest(p, cfg, "GET", "/reader/api/0/token", nil, map[string]string{"Authorization": basic}, false)
	require.Equal(t, 200, resp.Status)
	actionToken := string(resp.Body)
	assert.Equal(t, cfg.actionToken(), actionToken)
	assert.Len(t, actionToken, 57)

	// 未认证 token -> 401
	resp = gRequest(p, cfg, "GET", "/reader/api/0/token", nil, nil, false)
	require.Equal(t, 401, resp.Status)

	// POST 仅凭 T（无 Authorization 头）放行
	host := p.host.(*fakeHost)
	_ = host
	resp = gRequest(p, cfg, "POST", "/reader/api/0/rename-tag", url.Values{
		"s": {"user/-/label/Empty"}, "dest": {"user/-/label/Renamed"}, "T": {actionToken},
	}, nil, false)
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, "OK", string(resp.Body))

	// POST 带合法 Authorization，T=x 放行
	resp = gRequest(p, cfg, "POST", "/reader/api/0/mark-all-as-read", url.Values{
		"s": {"reading-list"}, "T": {"x"},
	}, map[string]string{"Authorization": "GoogleLogin auth=" + auth}, false)
	require.Equal(t, 200, resp.Status)
	// POST Authorization 合法但 T 错误 -> 401
	resp = gRequest(p, cfg, "POST", "/reader/api/0/mark-all-as-read", url.Values{
		"s": {"reading-list"}, "T": {"bad-token"},
	}, map[string]string{"Authorization": "GoogleLogin auth=" + auth}, false)
	require.Equal(t, 401, resp.Status)

	// 健康检查与禁用
	resp = gRequest(p, cfg, "GET", "/reader", nil, nil, false)
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, "OK", string(resp.Body))
}

func TestSubscriptionTagAndUnreadCount(t *testing.T) {
	p, _, _, cfg := newTestFixture()

	resp := gRequest(p, cfg, "GET", "/api/greader.php/reader/api/0/subscription/list", nil, nil, true)
	require.Equal(t, 200, resp.Status)
	body := decodeJSON(t, resp)
	subs := body["subscriptions"].([]any)
	require.Len(t, subs, 3)
	first := subs[0].(map[string]any)
	assert.Equal(t, "feed/101", first["id"])
	assert.Equal(t, "Tech Blog", first["title"])
	assert.Equal(t, "https://tech.example", first["htmlUrl"])
	assert.Equal(t, testBaseURL+"/icons/icons/101.png", first["iconUrl"])
	cats := first["categories"].([]any)
	require.Len(t, cats, 1)
	assert.Equal(t, "user/-/label/Tech", cats[0].(map[string]any)["id"])
	second := subs[1].(map[string]any)
	assert.Equal(t, "user/-/label/Tech/AI", second["categories"].([]any)[0].(map[string]any)["id"])
	third := subs[2].(map[string]any)
	assert.Empty(t, third["categories"].([]any))
	assert.NotContains(t, third, "iconUrl")

	resp = gRequest(p, cfg, "GET", "/reader/api/0/tag/list", nil, nil, true)
	require.Equal(t, 200, resp.Status)
	tags := decodeJSON(t, resp)["tags"].([]any)
	var labels []string
	for _, raw := range tags {
		tag := raw.(map[string]any)
		if id, _ := tag["id"].(string); strings.HasPrefix(id, "user/-/label/") {
			labels = append(labels, id)
		}
	}
	assert.ElementsMatch(t, []string{"user/-/label/Tech", "user/-/label/Tech/AI", "user/-/label/Empty"}, labels)

	resp = gRequest(p, cfg, "GET", "/reader/api/0/unread-count", nil, nil, true)
	require.Equal(t, 200, resp.Status)
	counts := decodeJSON(t, resp)
	assert.Equal(t, float64(5), counts["max"])
	byID := map[string]float64{}
	newest := map[string]string{}
	for _, raw := range counts["unreadcounts"].([]any) {
		item := raw.(map[string]any)
		byID[item["id"].(string)] = item["count"].(float64)
		newest[item["id"].(string)] = item["newestItemTimestampUsec"].(string)
	}
	assert.Equal(t, float64(2), byID["feed/101"])
	assert.Equal(t, float64(1), byID["feed/102"])
	assert.Equal(t, float64(2), byID["feed/103"])
	assert.Equal(t, float64(3), byID["user/-/label/Tech"])
	assert.Equal(t, float64(1), byID["user/-/label/Tech/AI"])
	assert.Equal(t, float64(0), byID["user/-/label/Empty"])
	assert.Equal(t, float64(5), byID["user/-/state/com.google/reading-list"])
	assert.Equal(t, "1798545600000000", newest["user/-/label/Tech"])
}

func TestGReaderStreams(t *testing.T) {
	p, _, _, cfg := newTestFixture()

	// 默认 reading-list n=2 -> 最新两条 + continuation
	resp := gRequest(p, cfg, "GET", "/reader/api/0/stream/items/ids", url.Values{
		"n": {"2"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	idsBody := decodeJSON(t, resp)
	refs := idsBody["itemRefs"].([]any)
	require.Len(t, refs, 2)
	assert.Equal(t, "202", refs[0].(map[string]any)["id"])
	assert.Equal(t, "201", refs[1].(map[string]any)["id"])
	assert.Equal(t, "2", idsBody["continuation"])
	assert.Equal(t, "1798538400000000", refs[0].(map[string]any)["timestampUsec"])

	// continuation 翻页
	resp = gRequest(p, cfg, "GET", "/reader/api/0/stream/items/ids", url.Values{
		"n": {"2"}, "c": {"2"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	refs = decodeJSON(t, resp)["itemRefs"].([]any)
	require.Len(t, refs, 2)
	assert.Equal(t, "203", refs[0].(map[string]any)["id"])
	assert.Equal(t, "204", refs[1].(map[string]any)["id"])

	// 文件夹流包含子孙文件夹（Tech + Tech/AI），且 r=o 按 id 升序
	resp = gRequest(p, cfg, "GET", "/reader/api/0/stream/items/ids", url.Values{
		"s": {"user/-/label/Tech"}, "n": {"10"}, "r": {"o"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	refs = decodeJSON(t, resp)["itemRefs"].([]any)
	var got []string
	for _, raw := range refs {
		got = append(got, raw.(map[string]any)["id"].(string))
	}
	assert.Equal(t, []string{"201", "202", "203", "205"}, got)

	// feed 流 + 16 位 hex 地址
	resp = gRequest(p, cfg, "GET", "/reader/api/0/stream/items/ids", url.Values{
		"s": {"feed/103"}, "r": {"o"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	refs = decodeJSON(t, resp)["itemRefs"].([]any)
	require.Len(t, refs, 3)
	assert.Equal(t, "204", refs[0].(map[string]any)["id"])
	assert.Equal(t, "207", refs[2].(map[string]any)["id"])
	resp = gRequest(p, cfg, "GET", "/reader/api/0/stream/items/ids", url.Values{
		"s": {"feed/8f"}, "n": {"10"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	assert.Len(t, decodeJSON(t, resp)["itemRefs"].([]any), 0)

	// starred / unread / read / xt=read / xt=starred
	checkIDs := func(values url.Values, want []string) {
		resp := gRequest(p, cfg, "GET", "/reader/api/0/stream/items/ids", values, nil, true)
		require.Equal(t, 200, resp.Status)
		got := []string{}
		for _, raw := range decodeJSON(t, resp)["itemRefs"].([]any) {
			got = append(got, raw.(map[string]any)["id"].(string))
		}
		assert.Equal(t, want, got)
	}
	checkIDs(url.Values{"s": {"user/-/state/com.google/starred"}, "r": {"o"}}, []string{"202", "203"})
	checkIDs(url.Values{"s": {"starred"}, "r": {"o"}}, []string{"202", "203"})
	checkIDs(url.Values{"it": {"user/-/state/com.google/starred"}, "n": {"10"}}, []string{"202", "203"})
	checkIDs(url.Values{"s": {"user/-/state/com.google/read"}, "r": {"o"}}, []string{"202", "206"})
	checkIDs(url.Values{"xt": {"user/-/state/com.google/read"}, "r": {"o"}, "n": {"10"}}, []string{"201", "203", "204", "205", "207"})
	checkIDs(url.Values{"it": {"user/-/state/com.google/kept-unread"}, "r": {"o"}, "n": {"10"}}, []string{"201", "203", "204", "205", "207"})
	checkIDs(url.Values{"xt": {"user/-/state/com.google/starred"}, "r": {"o"}, "n": {"10"}}, []string{"201", "204", "205", "206", "207"})

	// 时间过滤：ot 只取早于；nt 只取晚于（微秒时间戳）
	checkIDs(url.Values{"ot": {"1798538400000000"}, "r": {"o"}, "n": {"10"}}, []string{"201", "203", "204", "205", "206", "207"})
	checkIDs(url.Values{"nt": {"1798100000000000"}, "r": {"o"}, "n": {"10"}}, []string{"201", "202", "203", "204", "205", "206"})

	// 不存在的流 -> 空
	checkIDs(url.Values{"s": {"user/-/label/NoSuch"}}, []string{})
	checkIDs(url.Values{"s": {"feed/9999"}}, []string{})

	// stream/contents
	resp = gRequest(p, cfg, "GET", "/reader/api/0/stream/contents/feed/101", nil, nil, true)
	require.Equal(t, 200, resp.Status)
	contents := decodeJSON(t, resp)
	assert.Equal(t, "feed/101", contents["id"])
	assert.Equal(t, "Tech Blog", contents["title"])
	assert.NotContains(t, contents, "continuation")
	items := contents["items"].([]any)
	require.Len(t, items, 2)
	first := items[0].(map[string]any)
	assert.Equal(t, "tag:google.com,2005:reader/item/00000000000000c9", first["id"])
	assert.Equal(t, "Alpha & <news>", first["title"])
	assert.Equal(t, "Alice", first["author"])
	assert.Equal(t, []any{"user/-/state/com.google/reading-list", "user/-/label/Tech"}, first["categories"])
	summary := first["summary"].(map[string]any)
	assert.Equal(t, "sum &amp; &lt;x&gt;", summary["content"])
	assert.Equal(t, "<p>Hi &amp; there</p>", first["content"].(map[string]any)["content"])
	assert.Equal(t, "https://tech.example/201", first["alternate"].([]any)[0].(map[string]any)["href"])
	enclosure := first["enclosure"].([]any)[0].(map[string]any)
	assert.Equal(t, "https://cdn.example/a.mp3", enclosure["href"])
	assert.Equal(t, "https://cdn.example/a.mp3", enclosure["url"])
	assert.Equal(t, "audio/mpeg", enclosure["type"])
	origin := first["origin"].(map[string]any)
	assert.Equal(t, "feed/101", origin["streamId"])
	assert.Equal(t, "Tech Blog", origin["title"])
	assert.Equal(t, "https://tech.example", origin["htmlUrl"])
	second := items[1].(map[string]any)
	assert.Contains(t, second["categories"], "user/-/state/com.google/starred")
	assert.NotContains(t, second["categories"], "user/-/state/com.google/read")

	// stream/items/contents：长格式、十进制、16 位 hex（Reeder）混合，重复与缺失忽略，保持请求顺序
	long201 := "tag:google.com,2005:reader/item/00000000000000c9"
	reHex204 := "00000000000000cc"
	resp = gRequest(p, cfg, "GET", "/reader/api/0/stream/items/contents", url.Values{
		"i": {long201, reHex204, "202", "202", "999999"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	container := decodeJSON(t, resp)
	assert.Equal(t, "user/-/state/com.google/reading-list", container["id"])
	items = container["items"].([]any)
	require.Len(t, items, 3)
	assert.Equal(t, long201, items[0].(map[string]any)["id"])
	assert.Equal(t, "00000000000000cc", strings.TrimPrefix(items[1].(map[string]any)["id"].(string), longItemIDPrefix))
	assert.Equal(t, "tag:google.com,2005:reader/item/00000000000000ca", items[2].(map[string]any)["id"])

	// 非法 ID -> 400
	resp = gRequest(p, cfg, "GET", "/reader/api/0/stream/items/contents", url.Values{"i": {"not-an-id"}}, nil, true)
	assert.Equal(t, 400, resp.Status)

	// 非数字 n / c -> 400
	resp = gRequest(p, cfg, "GET", "/reader/api/0/stream/items/ids", url.Values{"n": {"abc"}}, nil, true)
	assert.Equal(t, 400, resp.Status)
}

func TestStreamBatchingOver100(t *testing.T) {
	store := newMemStore()
	cfg := testConfig()
	store.setConfig(cfg)
	host := newFakeHost()
	host.feeds = []plugin.HostFeed{{ID: "1", Title: "Big"}}
	for i := 1; i <= 105; i++ {
		host.entries = append(host.entries, plugin.HostEntry{
			ID:          strconvItoa(300 + i),
			FeedID:      "1",
			Title:       "Item " + strconvItoa(300+i),
			PublishedAt: time.Date(2026, 1, 1, 0, i, 0, 0, time.UTC).Format(time.RFC3339),
		})
	}
	p := New(host, store)
	resp := gRequest(p, cfg, "GET", "/reader/api/0/stream/items/ids", url.Values{"n": {"150"}}, nil, true)
	require.Equal(t, 200, resp.Status)
	refs := decodeJSON(t, resp)["itemRefs"].([]any)
	require.Len(t, refs, 105)
	for _, q := range host.queries {
		assert.LessOrEqual(t, q.Limit, 100)
	}
	require.GreaterOrEqual(t, len(host.queries), 2)

	// 105 个 ID 分批（每批 <=100）取 contents
	host.queries = nil
	var allIDValues []string
	for _, raw := range refs {
		allIDValues = append(allIDValues, raw.(map[string]any)["id"].(string))
	}
	values := url.Values{"i": allIDValues}
	resp = gRequest(p, cfg, "GET", "/reader/api/0/stream/items/contents", values, nil, true)
	require.Equal(t, 200, resp.Status)
	items := decodeJSON(t, resp)["items"].([]any)
	require.Len(t, items, 105)
	require.GreaterOrEqual(t, len(host.queries), 2)
	for _, q := range host.queries {
		assert.LessOrEqual(t, len(q.EntryIDs), 100)
	}
}

func strconvItoa(n int) string {
	return strings.TrimSpace(strings.ReplaceAll(json.Number(jsonInt(n)).String(), "\n", ""))
}

func jsonInt(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestEditTagAndMarkAllRead(t *testing.T) {
	p, host, _, cfg := newTestFixture()

	// read / starred 混合 + 长格式 ID + 重复 i + 未知标签忽略
	long202 := "tag:google.com,2005:reader/item/00000000000000ca"
	reHex204 := "00000000000000cc"
	resp := gRequest(p, cfg, "POST", "/reader/api/0/edit-tag", url.Values{
		"i": {long202, reHex204, "207"},
		"a": {"user/-/state/com.google/read", "user/-/state/com.google/starred", "broadcast"},
		"r": {"user/-/state/com.google/kept-unread"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, "OK", string(resp.Body))
	require.Len(t, host.stateOps, 1)
	op := host.stateOps[0]
	assert.ElementsMatch(t, []string{"202", "204", "207"}, op.IDs)
	require.NotNil(t, op.Read)
	require.NotNil(t, op.Starred)
	assert.True(t, *op.Read)
	assert.True(t, *op.Starred)
	assert.True(t, host.entries[1].Read)
	assert.True(t, host.entries[1].Starred)

	// kept-unread -> Read=false；unstar -> Starred=false
	resp = gRequest(p, cfg, "POST", "/reader/api/0/edit-tag", url.Values{
		"i": {"202"},
		"a": {"kept-unread"},
		"r": {"starred"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	op = host.stateOps[len(host.stateOps)-1]
	require.NotNil(t, op.Read)
	require.NotNil(t, op.Starred)
	assert.False(t, *op.Read)
	assert.False(t, *op.Starred)
	assert.False(t, host.entries[1].Read)
	assert.False(t, host.entries[1].Starred)

	// unread -> read=false；r read -> read=false；unstar via r starred
	resp = gRequest(p, cfg, "POST", "/reader/api/0/edit-tag", url.Values{
		"i": {"201"}, "a": {"unread"}, "r": {"read"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	op = host.stateOps[len(host.stateOps)-1]
	require.NotNil(t, op.Read)
	assert.False(t, *op.Read)

	// 矛盾 -> 400，不调用 host
	before := len(host.stateOps)
	resp = gRequest(p, cfg, "POST", "/reader/api/0/edit-tag", url.Values{
		"i": {"201"}, "a": {"read", "kept-unread"},
	}, nil, true)
	require.Equal(t, 400, resp.Status)
	assert.Len(t, host.stateOps, before)

	// 未知标签且无有效状态 -> OK（不调用 host）
	resp = gRequest(p, cfg, "POST", "/reader/api/0/edit-tag", url.Values{
		"i": {"201"}, "a": {"broadcast", "user/-/label/Tech"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, "OK", string(resp.Body))
	assert.Len(t, host.stateOps, before)

	// 缺 ID / 非法 ID -> 400
	resp = gRequest(p, cfg, "POST", "/reader/api/0/edit-tag", url.Values{"a": {"read"}}, nil, true)
	assert.Equal(t, 400, resp.Status)
	resp = gRequest(p, cfg, "POST", "/reader/api/0/edit-tag", url.Values{"i": {"bad-id"}, "a": {"read"}}, nil, true)
	assert.Equal(t, 400, resp.Status)

	// mark-all-as-read: reading-list 无 ts -> 全部；feed + 微秒 ts；label + 秒 ts
	resp = gRequest(p, cfg, "POST", "/reader/api/0/mark-all-as-read", url.Values{
		"s": {"reading-list"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	require.Len(t, host.markOps, 1)
	assert.Empty(t, host.markOps[0].FeedID)
	assert.Empty(t, host.markOps[0].Before)

	resp = gRequest(p, cfg, "POST", "/reader/api/0/mark-all-as-read", url.Values{
		"s": {"feed/101"}, "ts": {"1798538400000000"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	require.Len(t, host.markOps, 2)
	assert.Equal(t, "101", host.markOps[1].FeedID)
	assert.Equal(t, "2026-12-29T10:00:00Z", host.markOps[1].Before)

	resp = gRequest(p, cfg, "POST", "/reader/api/0/mark-all-as-read", url.Values{
		"s": {"user/-/label/Tech"}, "ts": {"1798538400"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	require.Len(t, host.markOps, 3)
	assert.Equal(t, "11", host.markOps[2].FolderID)
	assert.Equal(t, "2026-12-29T10:00:00Z", host.markOps[2].Before)

	// 未知 feed/label -> 400；ts=0 不设 Before
	resp = gRequest(p, cfg, "POST", "/reader/api/0/mark-all-as-read", url.Values{"s": {"feed/999"}}, nil, true)
	assert.Equal(t, 400, resp.Status)
	resp = gRequest(p, cfg, "POST", "/reader/api/0/mark-all-as-read", url.Values{"s": {"feed/101"}, "ts": {"0"}}, nil, true)
	require.Equal(t, 200, resp.Status)
	assert.Empty(t, host.markOps[len(host.markOps)-1].Before)
}

func TestSearch(t *testing.T) {
	p, host, _, cfg := newTestFixture()

	// 单 feed 搜索
	resp := gRequest(p, cfg, "GET", "/reader/api/0/search/items/ids", url.Values{
		"s": {"feed/101"}, "q": {"needle"}, "r": {"o"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	refs := decodeJSON(t, resp)["itemRefs"].([]any)
	require.Len(t, refs, 1)
	assert.Equal(t, "203", refs[0].(map[string]any)["id"])

	// 文件夹范围退化为全局搜索，不应让宿主报错
	resp = gRequest(p, cfg, "GET", "/reader/api/0/search/items/ids", url.Values{
		"s": {"user/-/label/Tech"}, "q": {"needle"}, "r": {"o"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	refs = decodeJSON(t, resp)["itemRefs"].([]any)
	require.Len(t, refs, 2)
	assert.Equal(t, "202", refs[0].(map[string]any)["id"])
	assert.Equal(t, "203", refs[1].(map[string]any)["id"])
	lastQuery := host.queries[len(host.queries)-1]
	assert.True(t, lastQuery.All)
	assert.Equal(t, "needle", lastQuery.Keyword)

	// 搜索 + xt=read
	resp = gRequest(p, cfg, "GET", "/reader/api/0/search/items/ids", url.Values{
		"q": {"needle"}, "xt": {"user/-/state/com.google/read"}, "r": {"o"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	refs = decodeJSON(t, resp)["itemRefs"].([]any)
	require.Len(t, refs, 1)
	assert.Equal(t, "203", refs[0].(map[string]any)["id"])
}

func TestSubscriptionManagementAndMisc(t *testing.T) {
	p, host, _, cfg := newTestFixture()

	// subscribe 已有文件夹
	resp := gRequest(p, cfg, "POST", "/reader/api/0/subscription/edit", url.Values{
		"ac": {"subscribe"}, "s": {"feed/https://new.example/feed"}, "t": {"New Feed"}, "a": {"user/-/label/Tech"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	require.Len(t, host.createOps, 1)
	assert.Equal(t, "https://new.example/feed", host.createOps[0].URL)
	assert.Equal(t, "New Feed", host.createOps[0].Title)
	assert.Equal(t, "11", host.createOps[0].FolderID)

	// subscribe 新标签 -> 创建文件夹
	resp = gRequest(p, cfg, "POST", "/reader/api/0/subscription/edit", url.Values{
		"ac": {"subscribe"}, "s": {"https://another.example/rss"}, "a": {"Fresh"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	require.Len(t, host.folderOps, 1)
	assert.Equal(t, "Fresh", host.folderOps[0].Name)
	require.Len(t, host.createOps, 2)
	assert.NotEmpty(t, host.createOps[1].FolderID)

	// 非法 URL / 缺 URL
	resp = gRequest(p, cfg, "POST", "/reader/api/0/subscription/edit", url.Values{"ac": {"subscribe"}, "s": {"feed/ftp://bad"}}, nil, true)
	assert.Equal(t, 400, resp.Status)
	resp = gRequest(p, cfg, "POST", "/reader/api/0/subscription/edit", url.Values{"ac": {"subscribe"}}, nil, true)
	assert.Equal(t, 400, resp.Status)
	// 未知 ac
	resp = gRequest(p, cfg, "POST", "/reader/api/0/subscription/edit", url.Values{"ac": {"nope"}}, nil, true)
	assert.Equal(t, 400, resp.Status)

	// unsubscribe 多个（不存在的跳过）
	resp = gRequest(p, cfg, "POST", "/reader/api/0/subscription/edit", url.Values{
		"ac": {"unsubscribe"}, "s": {"feed/103", "feed/9999"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, []string{"103"}, host.deleteOps)

	// edit 改名 + 移动 + 移出
	resp = gRequest(p, cfg, "POST", "/reader/api/0/subscription/edit", url.Values{
		"ac": {"edit"}, "s": {"feed/101"}, "t": {"Renamed Tech"}, "a": {"Tech/AI"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	last := host.updateOps[len(host.updateOps)-1]
	assert.Equal(t, "101", last.id)
	require.NotNil(t, last.upd.Title)
	assert.Equal(t, "Renamed Tech", *last.upd.Title)
	require.NotNil(t, last.upd.FolderID)
	assert.Equal(t, "12", *last.upd.FolderID)

	resp = gRequest(p, cfg, "POST", "/reader/api/0/subscription/edit", url.Values{
		"ac": {"edit"}, "s": {"feed/101"}, "r": {"user/-/label/Tech/AI"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	last = host.updateOps[len(host.updateOps)-1]
	require.NotNil(t, last.upd.FolderID)
	assert.Equal(t, "", *last.upd.FolderID)

	// quickadd：新订阅成功；重复 400；非法 400
	resp = gRequest(p, cfg, "POST", "/reader/api/0/subscription/quickadd", url.Values{
		"quickadd": {"https://quick.example/feed"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	qb := decodeJSON(t, resp)
	assert.Equal(t, float64(1), qb["numResults"])
	assert.Equal(t, "https://quick.example/feed", qb["query"])
	assert.True(t, strings.HasPrefix(qb["streamId"].(string), "feed/"))

	resp = gRequest(p, cfg, "POST", "/reader/api/0/subscription/quickadd", url.Values{
		"quickadd": {"https://quick.example/feed"},
	}, nil, true)
	require.Equal(t, 400, resp.Status)
	assert.Equal(t, "already subscribed", decodeJSON(t, resp)["error"])

	resp = gRequest(p, cfg, "POST", "/reader/api/0/subscription/quickadd", url.Values{"quickadd": {"notaurl"}}, nil, true)
	assert.Equal(t, 400, resp.Status)
	resp = gRequest(p, cfg, "POST", "/reader/api/0/subscription/quickadd", nil, nil, true)
	assert.Equal(t, 400, resp.Status)

	// rename-tag：成功；含 / 拒绝；未知 label 400
	resp = gRequest(p, cfg, "POST", "/reader/api/0/rename-tag", url.Values{
		"s": {"user/-/label/Empty"}, "dest": {"user/-/label/Renamed"},
	}, nil, true)
	require.Equal(t, 200, resp.Status)
	require.Len(t, host.renameOps, 1)
	assert.Equal(t, "13", host.renameOps[0].id)
	require.NotNil(t, host.renameOps[0].upd.Name)
	assert.Equal(t, "Renamed", *host.renameOps[0].upd.Name)
	resp = gRequest(p, cfg, "POST", "/reader/api/0/rename-tag", url.Values{
		"s": {"user/-/label/Empty"}, "dest": {"user/-/label/A/B"},
	}, nil, true)
	assert.Equal(t, 400, resp.Status)
	resp = gRequest(p, cfg, "POST", "/reader/api/0/rename-tag", url.Values{
		"s": {"user/-/label/Missing"}, "dest": {"user/-/label/X"},
	}, nil, true)
	assert.Equal(t, 400, resp.Status)

	// preference / disable-tag / 未知路径
	resp = gRequest(p, cfg, "GET", "/reader/api/0/preference/list", nil, nil, true)
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, []any{}, decodeJSON(t, resp)["prefs"])
	resp = gRequest(p, cfg, "GET", "/reader/api/0/preference/stream/list", nil, nil, true)
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, []any{}, decodeJSON(t, resp)["preference_streams"])
	resp = gRequest(p, cfg, "POST", "/reader/api/0/disable-tag", url.Values{"s": {"user/-/label/Empty"}}, nil, true)
	require.Equal(t, 501, resp.Status)
	resp = gRequest(p, cfg, "GET", "/reader/api/0/unknown/endpoint", nil, nil, true)
	assert.Equal(t, 404, resp.Status)
}

func TestGReaderDisabledAndHostErrors(t *testing.T) {
	p, host, _, _ := newTestFixture()
	cfg := testConfig()
	cfg.GReaderEnabled = false
	store := p.store.(*memStore)
	store.setConfig(cfg)

	resp := gRequest(p, cfg, "GET", "/reader/api/0/token", nil, nil, true)
	require.Equal(t, 404, resp.Status)
	assert.Equal(t, "Google Reader API is disabled", string(resp.Body))

	// 重新开启后宿主错误 -> 502
	store.setConfig(testConfig())
	host.failErr = assert.AnError
	resp = gRequest(p, testConfig(), "GET", "/reader/api/0/subscription/list", nil, nil, true)
	require.Equal(t, 502, resp.Status)
	assert.Contains(t, string(resp.Body), "Krss host error")
}

func TestPluginPanelAndActions(t *testing.T) {
	p, _, store, _ := newTestFixture()
	// 清空配置，首次 settingsPanel 生成两服务独立密码并持久化
	store.data = map[string]string{}
	panelAction := p.Actions()[0]
	invokeReq := plugin.InvokeRequest{BaseURL: testBaseURL, Lang: "zh-CN"}
	res, err := panelAction.(plugin.Invoker).Invoke(context.Background(), invokeReq)
	require.NoError(t, err)
	assert.Equal(t, plugin.ResultKindPanel, res.Kind)
	var panel plugin.PanelSpec
	require.NoError(t, json.Unmarshal(res.Payload, &panel))
	require.Len(t, panel.Sections, 1)
	tabsSection := panel.Sections[0]
	assert.Equal(t, "tabs", tabsSection.Type)
	require.Len(t, tabsSection.Tabs, 2)
	assert.Equal(t, []string{"fever", "greader"}, []string{tabsSection.Tabs[0].Key, tabsSection.Tabs[1].Key})
	assert.Equal(t, "Fever API", tabsSection.Tabs[0].Title.Literal)
	assert.Equal(t, "Google Reader API", tabsSection.Tabs[1].Title.Literal)

	require.Len(t, tabsSection.Tabs[0].Sections, 1)
	feverInfo := tabsSection.Tabs[0].Sections[0]
	assert.Equal(t, "info", feverInfo.Type)
	require.Len(t, feverInfo.Groups, 1)
	feverGroup := feverInfo.Groups[0]
	require.Len(t, feverGroup.Items, 3)
	require.NotNil(t, feverGroup.Toggle)
	assert.Equal(t, "feverEnabled", feverGroup.Toggle.Key)
	assert.True(t, feverGroup.Toggle.Checked)
	require.Len(t, feverGroup.Actions, 1)
	assert.Equal(t, "rotateFeverPassword", feverGroup.Actions[0].Action)
	assert.Equal(t, testBaseURL+"/fever/", feverGroup.Items[0].Value)
	assert.Equal(t, testBaseURL+"/api/fever.php", feverGroup.Items[1].Value)
	// hint 不得把标点粘在地址上
	assert.NotContains(t, feverGroup.Items[1].Hint.Literal, "/api/fever.php。")
	require.Len(t, feverGroup.Fields, 2)
	assert.Equal(t, []string{"feverUsername", "feverPassword"},
		[]string{feverGroup.Fields[0].Key, feverGroup.Fields[1].Key})
	assert.True(t, feverGroup.Fields[0].Copyable)
	assert.True(t, feverGroup.Fields[1].Copyable)
	assert.Equal(t, "krss", feverGroup.Fields[0].Default)
	fPassword, ok := feverGroup.Fields[1].Default.(string)
	require.True(t, ok)
	assert.GreaterOrEqual(t, len(fPassword), 24)
	assert.Equal(t, md5hex("krss:"+fPassword), feverGroup.Items[2].Value)
	require.NotNil(t, feverGroup.Submit)
	assert.Equal(t, "saveSettings", feverGroup.Submit.Action)
	assert.Equal(t, "保存 Fever API 设置", feverGroup.Submit.Label.Literal)
	require.Len(t, tabsSection.Tabs[1].Sections, 1)
	gInfo := tabsSection.Tabs[1].Sections[0]
	assert.Equal(t, "info", gInfo.Type)
	require.Len(t, gInfo.Groups, 1)
	gReaderGroup := gInfo.Groups[0]
	require.Len(t, gReaderGroup.Items, 1)
	require.NotNil(t, gReaderGroup.Toggle)
	assert.Equal(t, "greaderEnabled", gReaderGroup.Toggle.Key)
	assert.True(t, gReaderGroup.Toggle.Checked)
	require.Len(t, gReaderGroup.Actions, 1)
	assert.Equal(t, "rotateGReaderPassword", gReaderGroup.Actions[0].Action)
	assert.Equal(t, testBaseURL+"/api/greader.php", gReaderGroup.Items[0].Value)
	assert.True(t, gReaderGroup.Items[0].Copyable)
	require.Len(t, gReaderGroup.Fields, 2)
	assert.Equal(t, []string{"greaderUsername", "greaderPassword"},
		[]string{gReaderGroup.Fields[0].Key, gReaderGroup.Fields[1].Key})
	assert.True(t, gReaderGroup.Fields[0].Copyable)
	assert.True(t, gReaderGroup.Fields[1].Copyable)
	assert.Equal(t, "krss", gReaderGroup.Fields[0].Default)
	gPassword, ok := gReaderGroup.Fields[1].Default.(string)
	require.True(t, ok)
	assert.GreaterOrEqual(t, len(gPassword), 24)
	assert.NotEqual(t, gPassword, fPassword)
	require.NotNil(t, gReaderGroup.Submit)
	assert.Equal(t, "saveSettings", gReaderGroup.Submit.Action)
	assert.Equal(t, "保存 Google Reader API 设置", gReaderGroup.Submit.Label.Literal)
	require.NotNil(t, panel.Refresh)
	assert.Equal(t, "settingsPanel", panel.Refresh.Action)

	// 已持久化配置与生成的密码
	loaded, err := p.loadConfig(context.Background())
	require.NoError(t, err)
	assert.Equal(t, gPassword, loaded.GReaderPassword)
	assert.Equal(t, fPassword, loaded.FeverPassword)
	storedOnce := store.puts

	// 再次读取不重复写
	_, err = panelAction.(plugin.Invoker).Invoke(context.Background(), invokeReq)
	require.NoError(t, err)
	assert.Equal(t, storedOnce, store.puts)

	// saveSettings：两服务独立保存
	saveAction := p.Actions()[1]
	res, err = saveAction.(plugin.Invoker).Invoke(context.Background(), plugin.InvokeRequest{
		Lang: "en-US",
		Params: map[string]any{
			"greaderUsername": "alice@example.com",
			"greaderPassword": "g-pass-123",
			"feverUsername":   "bob@example.com",
			"feverPassword":   "f-pass-456",
			"greaderEnabled":  false,
			"feverEnabled":    true,
		},
	})
	require.NoError(t, err)
	assert.Equal(t, "Settings saved", res.Message)
	loaded, _ = p.loadConfig(context.Background())
	assert.Equal(t, "alice@example.com", loaded.GReaderUsername)
	assert.Equal(t, "g-pass-123", loaded.GReaderPassword)
	assert.Equal(t, "bob@example.com", loaded.FeverUsername)
	assert.Equal(t, "f-pass-456", loaded.FeverPassword)
	assert.False(t, loaded.GReaderEnabled)
	assert.True(t, loaded.FeverEnabled)

	// 关闭 Google Reader 后，对应标签页的分组开关为 false（折叠由宿主渲染），字段默认值随保存更新
	res, err = panelAction.(plugin.Invoker).Invoke(context.Background(), invokeReq)
	require.NoError(t, err)
	var collapsed plugin.PanelSpec
	require.NoError(t, json.Unmarshal(res.Payload, &collapsed))
	require.Len(t, collapsed.Sections, 1)
	require.Len(t, collapsed.Sections[0].Tabs, 2)
	require.Len(t, collapsed.Sections[0].Tabs[0].Sections[0].Groups, 1)
	feverGroup = collapsed.Sections[0].Tabs[0].Sections[0].Groups[0]
	assert.True(t, feverGroup.Toggle.Checked)
	assert.Equal(t, "bob@example.com", feverGroup.Fields[0].Default)
	assert.Equal(t, "f-pass-456", feverGroup.Fields[1].Default)
	assert.Equal(t, md5hex("bob@example.com:f-pass-456"), feverGroup.Items[2].Value)
	require.Len(t, collapsed.Sections[0].Tabs[1].Sections[0].Groups, 1)
	gReaderGroup = collapsed.Sections[0].Tabs[1].Sections[0].Groups[0]
	assert.False(t, gReaderGroup.Toggle.Checked)
	assert.Equal(t, "alice@example.com", gReaderGroup.Fields[0].Default)
	assert.Equal(t, "g-pass-123", gReaderGroup.Fields[1].Default)

	// 非法用户名 / 密码
	_, err = saveAction.(plugin.Invoker).Invoke(context.Background(), plugin.InvokeRequest{
		Params: map[string]any{"feverUsername": "bad/name"},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "用户名")
	_, err = saveAction.(plugin.Invoker).Invoke(context.Background(), plugin.InvokeRequest{
		Params: map[string]any{"greaderPassword": "bad\npass"},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "密码")

	// 恢复 GReader 启用，保存两服务独立凭据供后续互不串用验证
	_, err = saveAction.(plugin.Invoker).Invoke(context.Background(), plugin.InvokeRequest{
		Params: map[string]any{
			"greaderUsername": "alice@example.com",
			"greaderPassword": "g-pass-123",
			"feverUsername":   "bob@example.com",
			"feverPassword":   "f-pass-456",
			"greaderEnabled":  true,
		},
	})
	require.NoError(t, err)
	beforeRotate, _ := p.loadConfig(context.Background())

	// rotateGReaderPassword：只改 GReader 密码，旧 GoogleLogin 失效，新密码有效，Fever 凭据与 API Key 不变
	rotateGReader := p.Actions()[2]
	res, err = rotateGReader.(plugin.Invoker).Invoke(context.Background(), plugin.InvokeRequest{Lang: "zh-CN"})
	require.NoError(t, err)
	assert.Contains(t, res.Message, "Google Reader API 密码")
	afterGRotate, _ := p.loadConfig(context.Background())
	assert.NotEqual(t, beforeRotate.GReaderPassword, afterGRotate.GReaderPassword)
	assert.Equal(t, beforeRotate.FeverPassword, afterGRotate.FeverPassword)
	assert.Equal(t, beforeRotate.FeverUsername, afterGRotate.FeverUsername)
	assert.Equal(t, md5hex("bob@example.com:f-pass-456"), configAPIKey(afterGRotate))

	resp := gRequest(p, beforeRotate, "GET", "/reader/api/0/token", nil, map[string]string{
		"Authorization": "GoogleLogin auth=" + beforeRotate.authToken(),
	}, false)
	require.Equal(t, 401, resp.Status)
	resp = gRequest(p, afterGRotate, "GET", "/reader/api/0/token", nil, map[string]string{
		"Authorization": "GoogleLogin auth=" + afterGRotate.authToken(),
	}, false)
	require.Equal(t, 200, resp.Status)
	// Fever 旧凭据仍然有效（未受 GReader 重置影响）
	resp = feverRequest(p, afterGRotate, url.Values{"api_key": {md5hex("bob@example.com:f-pass-456")}})
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, float64(1), decodeJSON(t, resp)["auth"])

	// rotateFeverPassword：只改 Fever 密码，GReader 凭据与 token 不变
	rotateFever := p.Actions()[3]
	res, err = rotateFever.(plugin.Invoker).Invoke(context.Background(), plugin.InvokeRequest{Lang: "zh-CN"})
	require.NoError(t, err)
	assert.Contains(t, res.Message, "Fever API 密码")
	afterFRotate, _ := p.loadConfig(context.Background())
	assert.Equal(t, afterGRotate.GReaderPassword, afterFRotate.GReaderPassword)
	assert.NotEqual(t, afterGRotate.FeverPassword, afterFRotate.FeverPassword)
	assert.NotEqual(t, md5hex("bob@example.com:f-pass-456"), configAPIKey(afterFRotate))
	// 旧 Fever key 失效，新 key = MD5(Fever 用户名:Fever 新密码) 有效
	resp = feverRequest(p, afterFRotate, url.Values{"api_key": {md5hex("bob@example.com:f-pass-456")}})
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, float64(0), decodeJSON(t, resp)["auth"])
	resp = feverRequest(p, afterFRotate, url.Values{"api_key": {configAPIKey(afterFRotate)}})
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, float64(1), decodeJSON(t, resp)["auth"])
	// GReader 仍用原密码
	resp = gRequest(p, afterFRotate, "GET", "/reader/api/0/token", nil, map[string]string{
		"Authorization": "GoogleLogin auth=" + afterFRotate.authToken(),
	}, false)
	require.Equal(t, 200, resp.Status)
}

func TestLegacyConfigMigrationAndServiceIsolation(t *testing.T) {
	p, _, store, _ := newTestFixture()
	store.data = map[string]string{
		collectionConfig + "/" + keyConfig: `{"greaderEnabled":true,"feverEnabled":true,"username":"legacy-user","password":"legacy-pass-123"}`,
	}
	cfg, err := p.loadConfig(context.Background())
	require.NoError(t, err)
	// 旧配置迁移：两服务复制旧凭据，原来的 GReader 连接与旧 Fever API Key 都继续有效
	assert.Equal(t, "legacy-user", cfg.GReaderUsername)
	assert.Equal(t, "legacy-pass-123", cfg.GReaderPassword)
	assert.Equal(t, "legacy-user", cfg.FeverUsername)
	assert.Equal(t, "legacy-pass-123", cfg.FeverPassword)
	assert.Empty(t, cfg.Username)
	assert.Empty(t, cfg.Password)
	_, err = p.ensureConfig(context.Background())
	require.NoError(t, err)
	raw, ok, _ := store.Get(context.Background(), collectionConfig, keyConfig)
	require.True(t, ok)
	assert.NotContains(t, raw, `"username"`)
	assert.NotContains(t, raw, `"password"`)

	resp := gRequest(p, cfg, "POST", "/reader/accounts/ClientLogin", url.Values{
		"Email": {"legacy-user"}, "Passwd": {"legacy-pass-123"},
	}, nil, false)
	require.Equal(t, 200, resp.Status)
	legacyKey := md5hex("legacy-user:legacy-pass-123")
	resp = feverRequest(p, cfg, url.Values{"api_key": {legacyKey}})
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, float64(1), decodeJSON(t, resp)["auth"])

	// 迁移后两服务独立：改 GReader 用户名/密码不影响 Fever 认证，反之亦然
	store.setConfig(Config{
		GReaderEnabled: true, FeverEnabled: true,
		GReaderUsername: "g-new", GReaderPassword: "g-new-pass",
		FeverUsername: "f-new", FeverPassword: "f-new-pass",
	})
	cfg2, _ := p.loadConfig(context.Background())
	// GReader 不接受 Fever 凭据
	resp = gRequest(p, cfg2, "POST", "/reader/accounts/ClientLogin", url.Values{
		"Email": {"f-new"}, "Passwd": {"f-new-pass"},
	}, nil, false)
	require.Equal(t, 401, resp.Status)
	// 旧 GReader 凭据失效
	resp = gRequest(p, cfg2, "POST", "/reader/accounts/ClientLogin", url.Values{
		"Email": {"legacy-user"}, "Passwd": {"legacy-pass-123"},
	}, nil, false)
	require.Equal(t, 401, resp.Status)
	// 新 GReader 凭据有效
	resp = gRequest(p, cfg2, "POST", "/reader/accounts/ClientLogin", url.Values{
		"Email": {"g-new"}, "Passwd": {"g-new-pass"},
	}, nil, false)
	require.Equal(t, 200, resp.Status)
	// Fever Key 必须用 Fever 凭据，不能串用 GReader 凭据或旧 Key
	for _, key := range []string{md5hex("g-new:g-new-pass"), md5hex("g-new:f-new-pass"), legacyKey} {
		resp = feverRequest(p, cfg2, url.Values{"api_key": {key}})
		require.Equal(t, 200, resp.Status)
		assert.Equal(t, float64(0), decodeJSON(t, resp)["auth"], "key %s must not authenticate", key)
	}
	resp = feverRequest(p, cfg2, url.Values{"api_key": {md5hex("f-new:f-new-pass")}})
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, float64(1), decodeJSON(t, resp)["auth"])
}

func TestMetaAndManifestConsistency(t *testing.T) {
	p, _, _, _ := newTestFixture()
	meta := p.Meta()
	assert.Equal(t, "reader-api", meta.ID)
	assert.Equal(t, "Google Reader API、Fever API 适配", meta.Name)
	assert.Equal(t, "0.0.1", meta.Version)
	assert.Equal(t, "0.1.7", meta.SDKVersion)
	assert.Equal(t, "1.4.9-dev.54", meta.MinHostVersion)
	assert.Equal(t, []string{
		plugin.PermissionData, plugin.PermissionEntriesRead, plugin.PermissionEntriesFull,
		plugin.PermissionEntriesWrite, plugin.PermissionFeedsRead, plugin.PermissionFeedsWrite,
		plugin.PermissionFoldersWrite, plugin.PermissionAPIHTTP,
	}, meta.Permissions)
	require.NoError(t, plugin.ValidateAPIRoutes(meta.APIRoutes))
	assert.Len(t, meta.APIRoutes, 4)
	contribs := p.Contributions()
	require.Len(t, contribs, 4)
	assert.True(t, contribs[0].Panel)
	assert.Equal(t, "settingsPanel", contribs[0].Action)
	assert.Equal(t, "saveSettings", contribs[1].Action)
	assert.Equal(t, "rotateGReaderPassword", contribs[2].Action)
	assert.Equal(t, "rotateFeverPassword", contribs[3].Action)
}

func TestMultipartFormAndQueryMerge(t *testing.T) {
	p, host, _, cfg := newTestFixture()

	boundary := "testboundary123"
	body := "--" + boundary + "\r\nContent-Disposition: form-data; name=\"Email\"\r\n\r\n" + cfg.GReaderUsername +
		"\r\n--" + boundary + "\r\nContent-Disposition: form-data; name=\"Passwd\"\r\n\r\n" + cfg.GReaderPassword +
		"\r\n--" + boundary + "--\r\n"
	resp, err := p.ServeAPI(context.Background(), plugin.APIHTTPRequest{
		Prefix:  "/api/greader.php",
		Method:  "POST",
		Path:    "/api/greader.php/accounts/ClientLogin",
		BaseURL: testBaseURL,
		Headers: map[string]string{"Content-Type": "multipart/form-data; boundary=" + boundary},
		Body:    []byte(body),
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status)
	assert.Contains(t, string(resp.Body), "Auth="+cfg.authToken())

	// query 中的 i 与 body 中的 a/T 合并
	resp, err = p.ServeAPI(context.Background(), plugin.APIHTTPRequest{
		Prefix:  "/api/greader.php",
		Method:  "POST",
		Path:    "/api/greader.php/reader/api/0/edit-tag",
		Query:   "i=201",
		BaseURL: testBaseURL,
		Headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
		Body:    []byte(url.Values{"a": {"read"}, "T": {cfg.actionToken()}}.Encode()),
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status)
	require.Len(t, host.stateOps, 1)
	assert.Equal(t, []string{"201"}, host.stateOps[0].IDs)
}

func TestRelativePathForwardingFromHost(t *testing.T) {
	p, _, _, cfg := newTestFixture()
	token := cfg.actionToken()

	// 宿主按声明前缀剥离后的相对路径：/api/greader.php + /accounts/ClientLogin
	resp, err := p.ServeAPI(context.Background(), plugin.APIHTTPRequest{
		Prefix: "/api/greader.php", Method: "POST", Path: "/accounts/ClientLogin", BaseURL: testBaseURL,
		Headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
		Body:    []byte(url.Values{"Email": {cfg.GReaderUsername}, "Passwd": {cfg.GReaderPassword}}.Encode()),
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status)

	// /reader + /api/0/token（Basic 认证）
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte(cfg.GReaderUsername+":"+cfg.GReaderPassword))
	resp, err = p.ServeAPI(context.Background(), plugin.APIHTTPRequest{
		Prefix: "/reader", Method: "GET", Path: "/api/0/token", BaseURL: testBaseURL,
		Headers: map[string]string{"Authorization": basic},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, token, string(resp.Body))

	// /reader + /api/0 健康检查；/reader + "/" 健康检查；/api/greader.php + "/" 健康检查
	for _, tc := range []struct{ prefix, path string }{
		{"/reader", "/api/0"},
		{"/reader", "/"},
		{"/api/greader.php", "/"},
	} {
		resp, err = p.ServeAPI(context.Background(), plugin.APIHTTPRequest{
			Prefix: tc.prefix, Method: "GET", Path: tc.path, BaseURL: testBaseURL,
		})
		require.NoError(t, err)
		require.Equal(t, 200, resp.Status, "prefix=%s path=%s", tc.prefix, tc.path)
		assert.Equal(t, "OK", string(resp.Body))
	}

	// /reader + /api/0/stream/contents/feed/101 路径变体
	resp, err = p.ServeAPI(context.Background(), plugin.APIHTTPRequest{
		Prefix: "/reader", Method: "GET", Path: "/api/0/stream/contents/feed/101", BaseURL: testBaseURL,
		Headers: map[string]string{"Authorization": "GoogleLogin auth=" + cfg.authToken()},
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status)
	body := decodeJSON(t, resp)
	assert.Equal(t, "feed/101", body["id"])

	// /fever 相对路径
	resp, err = p.ServeAPI(context.Background(), plugin.APIHTTPRequest{
		Prefix: "/fever", Method: "POST", Path: "/", BaseURL: testBaseURL,
		Headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
		Body:    []byte(url.Values{"api_key": {feverKey(cfg)}}.Encode()),
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status)
	assert.Equal(t, float64(1), decodeJSON(t, resp)["auth"])
}
