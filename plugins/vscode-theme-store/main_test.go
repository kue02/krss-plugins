package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk"
	"github.com/kue02/krss/sdk/plugin"
)

// 外部插件「VS Code 主题商店」的黑盒测试：插件自己不发网络请求，出网一律走宿主代抓，
// 所以这里用一个**假宿主**（httptest）顶替真宿主，验插件侧的行为（Gallery 请求体、限额、
// 图标主题过滤、vsix 解包三道闸、hostEffects 载荷、错误原因）。

const (
	testGalleryURL = "https://marketplace.visualstudio.com/_apis/public/gallery/extensionquery"
	vsixURL        = "https://sdras.gallerycdn.vsassets.io/_apis/public/gallery/publishers/sdras/vsextensions/night-owl/1.0.0/vspackage"
	vsixAsset      = "Microsoft.VisualStudio.Services.VSIXPackage"
	pluginID       = "vscode-theme-store"
)

// ---------- 假宿主 ----------

type fakeReply struct {
	status      int
	contentType string
	body        string
	denied      bool
	rateLimited bool
	truncated   bool
}

type fakeHost struct {
	mu sync.Mutex
	// replies URL → 应答队列（同一 URL 多次调用时按顺序消费；用完最后一个就重复它）。
	replies  map[string][]fakeReply
	requests []plugin.NetRequest
}

func newFakeHost(t *testing.T, replies map[string][]fakeReply) (*fakeHost, *Plugin) {
	t.Helper()
	state := &fakeHost{replies: replies}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 处理器跑在服务端的 goroutine 上：这里只能用 Errorf（require 的 FailNow 不能跨 goroutine）。
		token := r.Header.Get("X-Krss-Plugin-Token")
		if r.URL.Path != "/api/plugins/"+pluginID+"/net" {
			if token == "" {
				// 本机 DSH 的端口探针会扫到 httptest 的随机端口，这不是插件发的：只记一行。
				// SDK 发往宿主的每个请求都带 X-Krss-Plugin-Token（sdk/host.go、sdk/data.go），
				// 所以「不带 token」一定不是插件；插件自己打错路径照旧走下面的 Errorf。
				t.Logf("忽略无令牌的外部请求：%s %s（UA=%q）", r.Method, r.URL.String(), r.Header.Get("User-Agent"))
			} else {
				t.Errorf("意外请求：%s %s（headers=%v）", r.Method, r.URL.String(), r.Header)
			}
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if token != "test-token" {
			t.Errorf("意外令牌：%q（headers=%v）", token, r.Header)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req plugin.NetRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("代抓请求体解析失败：%v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		state.mu.Lock()
		state.requests = append(state.requests, req)
		queue := state.replies[req.URL]
		found := len(queue) > 0
		var reply fakeReply
		if found {
			reply = queue[0]
			if len(queue) > 1 {
				state.replies[req.URL] = queue[1:]
			}
		}
		state.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch {
		case !found:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"host not declared"}`))
		case reply.denied:
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"plugin host not granted: marketplace.visualstudio.com"}`))
		case reply.rateLimited:
			w.Header().Set("Retry-After", "5")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"插件代抓被限速，请稍后再试"}`))
		default:
			out := plugin.NetResponse{
				Status:      reply.status,
				ContentType: reply.contentType,
				Body:        reply.body,
				Encoding:    "text",
				Size:        int64(len(reply.body)),
				Truncated:   reply.truncated,
			}
			if req.ResponseEncoding == plugin.NetEncodingBase64 {
				// 二进制通道：插件要 base64，宿主就按 base64 + contentType + size 回。
				out.Encoding = plugin.NetEncodingBase64
				out.Body = ""
				out.BodyBase64 = base64.StdEncoding.EncodeToString([]byte(reply.body))
			}
			_ = json.NewEncoder(w).Encode(out)
		}
	}))
	t.Cleanup(srv.Close)

	t.Setenv("KRSS_PLUGIN_API", srv.URL)
	t.Setenv("KRSS_PLUGIN_TOKEN", "test-token")
	t.Setenv("KRSS_PLUGIN_ID", pluginID)
	return state, NewWithHost(sdk.NewHost())
}

func (h *fakeHost) seen() []plugin.NetRequest {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]plugin.NetRequest(nil), h.requests...)
}

func invoker(t *testing.T, p *Plugin, id string) plugin.Invoker {
	t.Helper()
	for _, action := range p.Actions() {
		if action.ID() != id {
			continue
		}
		inv, ok := action.(plugin.Invoker)
		require.True(t, ok, "动作 %s 必须实现 Invoker", id)
		return inv
	}
	require.FailNow(t, "找不到动作 "+id)
	return nil
}

func invoke(t *testing.T, p *Plugin, id string, req plugin.InvokeRequest) (plugin.InvokeResult, error) {
	t.Helper()
	return invoker(t, p, id).Invoke(context.Background(), req)
}

func decodeData(t *testing.T, res plugin.InvokeResult) plugin.DataPayload {
	t.Helper()
	require.Equal(t, plugin.ResultKindData, res.Kind)
	var payload plugin.DataPayload
	require.NoError(t, json.Unmarshal(res.Payload, &payload))
	return payload
}

// testThemeWriteInput 宿主 theme.write 入参的镜像（插件侧类型不导出，黑盒测试自己声明一份）。
type testThemeWriteInput struct {
	ExtensionID string `json:"extensionId"`
	Themes      []struct {
		Name       string `json:"name"`
		Mode       string `json:"mode"`
		Colors     string `json:"colors"`
		HasInclude bool   `json:"hasInclude"`
	} `json:"themes"`
}

func decodeEffects(t *testing.T, res plugin.InvokeResult) testThemeWriteInput {
	t.Helper()
	require.Equal(t, plugin.ResultKindHostEffects, res.Kind)
	var payload plugin.HostEffectsPayload
	require.NoError(t, json.Unmarshal(res.Payload, &payload))
	require.Len(t, payload.Effects, 1)
	require.Equal(t, "theme.write", payload.Effects[0].Effect)
	var input testThemeWriteInput
	require.NoError(t, json.Unmarshal(payload.Effects[0].Input, &input))
	return input
}

// ---------- Gallery 应答构造 ----------

type fileSpec struct {
	AssetType string
	Source    string
}

type galleryExt struct {
	PublisherName    string
	PublisherDisplay string
	ExtensionName    string
	DisplayName      string
	Description      string
	Tags             []string
	Installs         *int64
	// Versions 每个版本的 files；nil = 不带 versions 字段。
	Versions [][]fileSpec
}

func (e galleryExt) json() string {
	publisher, err := json.Marshal(map[string]string{
		"publisherName": e.PublisherName,
		"displayName":   e.PublisherDisplay,
	})
	if err != nil {
		panic(err)
	}
	tags := "[]"
	if len(e.Tags) > 0 {
		raw, err := json.Marshal(e.Tags)
		if err != nil {
			panic(err)
		}
		tags = string(raw)
	}
	stats := "[]"
	if e.Installs != nil {
		stats = fmt.Sprintf(`[{"statisticName":"install","value":%d}]`, *e.Installs)
	}
	versions := "[]"
	if e.Versions != nil {
		parts := make([]string, 0, len(e.Versions))
		for _, files := range e.Versions {
			items := make([]string, 0, len(files))
			for _, file := range files {
				items = append(items, fmt.Sprintf(`{"assetType":%q,"source":%q}`, file.AssetType, file.Source))
			}
			parts = append(parts, `{"files":[`+strings.Join(items, ",")+`]}`)
		}
		versions = "[" + strings.Join(parts, ",") + "]"
	}
	return fmt.Sprintf(`{"publisher":%s,"extensionName":%q,"displayName":%q,"shortDescription":%q,"tags":%s,"statistics":%s,"versions":%s}`,
		publisher, e.ExtensionName, e.DisplayName, e.Description, tags, stats, versions)
}

func galleryBody(exts ...galleryExt) string {
	parts := make([]string, 0, len(exts))
	for _, ext := range exts {
		parts = append(parts, ext.json())
	}
	return `{"results":[{"extensions":[` + strings.Join(parts, ",") + `]}]}`
}

func int64Ptr(v int64) *int64 { return &v }

// galleryRequest 插件发给 Gallery 的请求体（测试侧镜像）。
type galleryRequest struct {
	Filters []struct {
		Criteria []struct {
			FilterType int    `json:"filterType"`
			Value      string `json:"value"`
		} `json:"criteria"`
		PageNumber int `json:"pageNumber"`
		PageSize   int `json:"pageSize"`
		SortBy     int `json:"sortBy"`
		SortOrder  int `json:"sortOrder"`
	} `json:"filters"`
	Flags int `json:"flags"`
}

func decodeGalleryRequest(t *testing.T, req plugin.NetRequest) galleryRequest {
	t.Helper()
	var out galleryRequest
	require.NoError(t, json.Unmarshal([]byte(req.Body), &out))
	return out
}

// ---------- vsix 构造 ----------

func buildVSIX(t *testing.T, method uint16, files map[string][]byte) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		writer, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		require.NoError(t, err)
		_, err = writer.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	return buf.String()
}

func packageJSON(themes ...string) []byte {
	return []byte(`{"name":"demo","contributes":{"themes":[` + strings.Join(themes, ",") + `]}}`)
}

func themeJSON(label, uiTheme, path, include string) string {
	return fmt.Sprintf(`{"label":%q,"uiTheme":%q,"path":%q,"include":%q}`, label, uiTheme, path, include)
}

// ---------- manifest / meta ----------

func TestManifest_Shape(t *testing.T) {
	m, err := LoadManifest()
	require.NoError(t, err)

	require.Equal(t, pluginID, m.ID)
	require.Equal(t, "0.0.1", m.Version)
	require.Equal(t, "0.1.7", m.SDKVersion, "与宿主内置 SDK 0.1.7 同 minor；不可高于宿主")
	require.Equal(t, "1.4.9-dev.54", m.MinHostVersion, "areas 与 theme.write 从 1.4.9-dev.54 起提供")
	require.Equal(t, "icon.svg", m.Icon)
	require.Equal(t, "http", m.Transport)
	require.False(t, m.Autostart, "外部插件不自动启动")
	require.Equal(t, []string{"network", "theme.write"}, m.Permissions)
	require.NotNil(t, m.Network)
	require.Equal(t, []string{"marketplace.visualstudio.com", "gallerycdn.vsassets.io"}, m.Network.Hosts,
		"Gallery 查询 + vsix 下载两个域名都要声明")

	require.Len(t, m.Areas, 1)
	area := m.Areas[0]
	require.Empty(t, plugin.AreaContributionProblem(area), "贡献不能被宿主丢弃")
	require.Equal(t, plugin.AreaSettingsAppearance, area.Area)
	require.Equal(t, "entry", area.Variant)
	require.Equal(t, 900, area.Order)
	require.Equal(t, []string{"network", "theme.write"}, area.RequirePermissions)
	require.Equal(t, plugin.T("theme.import.button"), area.Title)
	require.Equal(t, plugin.T("theme.import.button_hint"), area.Description)
	require.Equal(t, "store", area.Icon)

	require.NotNil(t, area.Modal)
	require.Equal(t, plugin.T("theme.import.title"), area.Modal.Title)
	require.Equal(t, plugin.T("theme.import.desc"), area.Modal.Description)
	require.Equal(t, "lg", area.Modal.Size)
	require.Equal(t, "radix", area.Modal.Container)

	require.NotNil(t, area.Query)
	query := area.Query
	require.Equal(t, "search", query.Action)
	require.NotNil(t, query.Auto)
	require.False(t, *query.Auto, "打开弹框不自动查（与主树一致）")
	require.Equal(t, plugin.T("theme.import.search_placeholder"), query.Placeholder)
	require.NotNil(t, query.Search)
	require.Equal(t, plugin.T("theme.import.search"), query.Search.Button)
	require.NotNil(t, query.Search.SubmitOnEnter)
	require.True(t, *query.Search.SubmitOnEnter)

	require.Equal(t, plugin.ComponentListItem, query.Item.Component)
	require.Equal(t, "card", query.Item.Props["variant"])
	require.Equal(t, true, query.Item.Props["avatarText"])
	require.Equal(t, "description", query.Item.Props["descriptionProp"])
	require.Equal(t, "badge", query.Item.Props["badgeProp"])

	require.NotNil(t, query.RowState)
	require.Equal(t, "theme.write", query.RowState.Effect)
	require.Equal(t, "extensionId", query.RowState.KeyProp)

	require.Len(t, query.Actions, 1)
	action := query.Actions[0]
	require.Equal(t, "import", action.ID)
	require.Equal(t, plugin.T("theme.import.import"), action.Label)
	require.Equal(t, "secondary", action.Style)
	require.Empty(t, action.Icon, "金标准行内按钮只有文案，没有图标")
	require.Equal(t, []string{"network", "theme.write"}, action.RequirePermissions)
	require.NotNil(t, action.States)
	require.NotNil(t, action.States.Pending)
	require.Equal(t, plugin.T("theme.import.importing"), action.States.Pending.Label)
	require.Equal(t, "loader2", action.States.Pending.Icon)
	require.NotNil(t, action.States.Done)
	require.Equal(t, plugin.T("theme.import.imported"), action.States.Done.Label)
	require.Equal(t, "check", action.States.Done.Icon)
	require.Nil(t, action.States.Done.Disabled, "「已导入」按钮要可点（lead 拍板）")

	require.NotNil(t, query.States.Idle)
	require.Equal(t, plugin.T("theme.import.search_placeholder"), query.States.Idle.Title)
	require.Equal(t, "search", query.States.Idle.Icon)
	require.Equal(t, "dashed", query.States.Idle.Variant)
	require.NotNil(t, query.States.Loading)
	require.Equal(t, 3, query.States.Loading.Rows)
	require.Equal(t, "row-card", query.States.Loading.Shape)
	require.NotNil(t, query.States.Empty)
	require.Equal(t, plugin.T("theme.import.no_results"), query.States.Empty.Title)
	require.Equal(t, "inline", query.States.Empty.Variant)
	require.NotNil(t, query.States.Error)
	require.Equal(t, plugin.T("theme.import.search_failed"), query.States.Error.Title)
	require.Equal(t, "triangle-alert", query.States.Error.Icon)

	require.NotNil(t, query.Footer)
	require.Equal(t, plugin.T("theme.import.sync_note"), query.Footer.Note)
	require.Equal(t, plugin.T("theme.import.close"), query.Footer.Close)
	require.NotNil(t, query.KeepResultsOnError)
	require.True(t, *query.KeepResultsOnError)

	// 宿主归一后仍然只有这一条，且枚举取值都活着。
	normalized := plugin.NormalizeAreaContributions(pluginID, m.Areas, m.Permissions)
	require.Len(t, normalized, 1)
	require.Equal(t, pluginID+":"+pluginID, normalized[0].ID)
	require.Equal(t, "entry", normalized[0].Variant)
	require.Equal(t, "radix", normalized[0].Modal.Container)
	require.Equal(t, "row-card", normalized[0].Query.States.Loading.Shape)
	require.Equal(t, "dashed", normalized[0].Query.States.Idle.Variant)
	require.Equal(t, "inline", normalized[0].Query.States.Empty.Variant)
	require.Equal(t, "card", normalized[0].Query.Item.Props["variant"])
}

func TestManifest_I18n(t *testing.T) {
	m, err := LoadManifest()
	require.NoError(t, err)

	// 宿主效果 toast 与错误条要查的键必须给齐，中英同步。
	keys := []string{
		"title",
		"theme.import.button", "theme.import.button_hint", "theme.import.title", "theme.import.desc",
		"theme.import.search_placeholder", "theme.import.search", "theme.import.search_failed",
		"theme.import.import", "theme.import.importing", "theme.import.installs",
		"theme.import.success", "theme.import.skipped_include", "theme.import.failed", "theme.import.empty",
		"theme.import.no_results", "theme.import.imported", "theme.import.sync_note", "theme.import.close",
	}
	require.Len(t, keys, 19)
	for _, lang := range plugin.Langs {
		dict, ok := m.I18n[lang]
		require.True(t, ok, "缺 %s 字典", lang)
		for _, key := range keys {
			require.NotEmpty(t, dict[key], "%s 缺键 %s", lang, key)
		}
	}
	require.Equal(t, "搜索失败：{{message}}", m.I18n["zh"]["theme.import.search_failed"])
	require.Equal(t, "Search failed: {{message}}", m.I18n["en"]["theme.import.search_failed"])
	require.Equal(t, "{{n}} 次安装", m.I18n["zh"]["theme.import.installs"])
	require.Equal(t, "{{n}} installs", m.I18n["en"]["theme.import.installs"])

	// 逐字抄自主树 common.json 的 theme.import 块（1:1 判据），不许改写。
	require.Equal(t, "从 VS Code 商店导入主题", m.I18n["zh"]["theme.import.button"])
	require.Equal(t, "已导入 {{n}} 个主题", m.I18n["zh"]["theme.import.success"])
	require.Equal(t, "{{n}} 个主题依赖 include，暂不支持导入", m.I18n["zh"]["theme.import.skipped_include"])
	require.Equal(t, "{{n}} 个主题导入失败", m.I18n["zh"]["theme.import.failed"])
	require.Equal(t, "没有找到可导入的颜色主题", m.I18n["zh"]["theme.import.empty"])
	require.Equal(t, "已导入", m.I18n["zh"]["theme.import.imported"])
	require.Equal(t, "导入的配色会同步到你的所有设备", m.I18n["zh"]["theme.import.sync_note"])
	require.Equal(t, "Import theme from VS Code Marketplace", m.I18n["en"]["theme.import.button"])
	require.Equal(t, "Imported {{n}} theme(s)", m.I18n["en"]["theme.import.success"])
	require.Equal(t, "Imported colors sync to all your devices", m.I18n["en"]["theme.import.sync_note"])
}

func TestMeta(t *testing.T) {
	p := NewWithHost(sdk.NewHost())
	meta := p.Meta()

	require.Equal(t, pluginID, meta.ID)
	require.Equal(t, "0.0.1", meta.Version)
	require.Equal(t, "0.1.7", meta.SDKVersion)
	require.Equal(t, "1.4.9-dev.54", meta.MinHostVersion)
	require.Equal(t, "icon.svg", meta.Icon)
	require.Equal(t, plugin.TransportHTTP, meta.Transport)
	require.Equal(t, []string{"network", "theme.write"}, meta.Permissions)
	require.NotNil(t, meta.Network)
	require.Equal(t, []string{"marketplace.visualstudio.com", "gallerycdn.vsassets.io"}, meta.Network.Hosts)
	require.Contains(t, meta.Description, "删除已导入主题请到「外观」页")
	require.JSONEq(t, `{"$t":"title"}`, string(meta.Title))

	ids := make([]string, 0, 2)
	for _, action := range p.Actions() {
		ids = append(ids, action.ID())
	}
	require.ElementsMatch(t, []string{"search", "import"}, ids)
	require.Nil(t, p.SettingsSections())
	require.Nil(t, p.EntryProcessors())
	require.Nil(t, p.FetchClassifiers())
	require.Len(t, p.AreaContributions(), 1)
}

func TestActions_ExecuteRejected(t *testing.T) {
	p := NewWithHost(sdk.NewHost())
	for _, action := range p.Actions() {
		require.Error(t, action.Execute(context.Background(), plugin.ActionRequest{}),
			"动作 %s 只能在界面里调用", action.ID())
	}
}

// TestImportAction_NoFields 导入动作的 Execute 用不到手动入参（只在界面里走 Invoke），
// 所以 Fields() 必须是空的：设置页「试运行」不再显示一个点了必报错的扩展 id 输入框。
func TestImportAction_NoFields(t *testing.T) {
	p := NewWithHost(sdk.NewHost())
	found := false
	for _, action := range p.Actions() {
		if action.ID() != "import" {
			continue
		}
		found = true
		require.Empty(t, action.Fields())
	}
	require.True(t, found, "找不到 import 动作")
}

// ---------- 搜索 ----------

func TestSearch_GalleryRequest(t *testing.T) {
	host, p := newFakeHost(t, map[string][]fakeReply{
		testGalleryURL: {{status: 200, contentType: "application/json", body: galleryBody(galleryExt{
			PublisherName: "sdras", ExtensionName: "night-owl", DisplayName: "Night Owl",
		})}},
	})

	res, err := invoke(t, p, "search", plugin.InvokeRequest{Query: "  one dark  ", Lang: "zh"})
	require.NoError(t, err)
	payload := decodeData(t, res)
	require.Len(t, payload.Items, 1)
	require.Equal(t, 1, payload.Total)

	requests := host.seen()
	require.Len(t, requests, 1)
	require.Equal(t, testGalleryURL, requests[0].URL)
	require.Equal(t, "POST", requests[0].Method)
	require.Equal(t, "application/json;api-version=3.0-preview.1", requests[0].Headers["Accept"])
	require.Equal(t, "application/json", requests[0].Headers["Content-Type"])
	require.Equal(t, "Krss-ThemeMarketplace", requests[0].Headers["User-Agent"])
	require.Empty(t, requests[0].ResponseEncoding, "Gallery 查询是文本响应")

	body := decodeGalleryRequest(t, requests[0])
	require.Len(t, body.Filters, 1)
	filter := body.Filters[0]
	require.Equal(t, 1, filter.PageNumber)
	require.Equal(t, 40, filter.PageSize, "默认 limit 20 → pageSize 40")
	require.Equal(t, 4, filter.SortBy)
	require.Equal(t, 0, filter.SortOrder)
	require.Equal(t, 772, body.Flags)
	require.Equal(t, []struct {
		FilterType int    `json:"filterType"`
		Value      string `json:"value"`
	}{
		{8, "Microsoft.VisualStudio.Code"},
		{5, "Themes"},
		{12, "4096"},
		{10, "one dark"},
	}, filter.Criteria, "关键字要去首尾空白后作为 filterType 10 追加")
}

func TestSearch_EmptyQueryOmitsSearchCriterion(t *testing.T) {
	host, p := newFakeHost(t, map[string][]fakeReply{
		testGalleryURL: {{status: 200, body: galleryBody()}},
	})

	res, err := invoke(t, p, "search", plugin.InvokeRequest{Lang: "zh"})
	require.NoError(t, err)
	require.Empty(t, decodeData(t, res).Items)

	body := decodeGalleryRequest(t, host.seen()[0])
	require.Len(t, body.Filters[0].Criteria, 3, "空关键字 = 最热门的一批，不带 filterType 10")
}

func TestSearch_LimitClamp(t *testing.T) {
	cases := []struct {
		name         string
		params       map[string]any
		wantItems    int
		wantPageSize int
	}{
		{name: "缺省 20", params: nil, wantItems: 20, wantPageSize: 40},
		{name: "0 回落 20", params: map[string]any{"limit": float64(0)}, wantItems: 20, wantPageSize: 40},
		{name: "负数回落 20", params: map[string]any{"limit": float64(-3)}, wantItems: 20, wantPageSize: 40},
		{name: "解析不了回落 20", params: map[string]any{"limit": "abc"}, wantItems: 20, wantPageSize: 40},
		{name: "数字字符串", params: map[string]any{"limit": "7"}, wantItems: 7, wantPageSize: 14},
		{name: "1", params: map[string]any{"limit": float64(1)}, wantItems: 1, wantPageSize: 2},
		{name: "40", params: map[string]any{"limit": float64(40)}, wantItems: 40, wantPageSize: 50},
		{name: "超上限夹到 40", params: map[string]any{"limit": float64(100)}, wantItems: 40, wantPageSize: 50},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			exts := make([]galleryExt, 0, 60)
			for i := 0; i < 60; i++ {
				exts = append(exts, galleryExt{
					PublisherName: "pub", ExtensionName: fmt.Sprintf("theme-%02d", i),
					DisplayName: fmt.Sprintf("Theme %02d", i),
				})
			}
			host, p := newFakeHost(t, map[string][]fakeReply{
				testGalleryURL: {{status: 200, body: galleryBody(exts...)}},
			})

			res, err := invoke(t, p, "search", plugin.InvokeRequest{Params: tc.params, Lang: "zh"})
			require.NoError(t, err)
			payload := decodeData(t, res)
			require.Len(t, payload.Items, tc.wantItems)
			require.Equal(t, tc.wantItems, payload.Total)
			require.Equal(t, tc.wantPageSize, decodeGalleryRequest(t, host.seen()[0]).Filters[0].PageSize)
		})
	}
}

func TestSearch_IconThemeFilter(t *testing.T) {
	host, p := newFakeHost(t, map[string][]fakeReply{
		testGalleryURL: {{status: 200, body: galleryBody(
			galleryExt{PublisherName: "a", ExtensionName: "file-icons", DisplayName: "File Icons", Tags: []string{"icon-theme"}},
			galleryExt{PublisherName: "b", ExtensionName: "product-icons", DisplayName: "Product Icons", Tags: []string{"product-icon-theme"}},
			galleryExt{PublisherName: "c", ExtensionName: "icon-pack", DisplayName: "Icon Pack"},
			galleryExt{PublisherName: "d", ExtensionName: "material-icons", DisplayName: "Material Icon Theme"},
			galleryExt{PublisherName: "e", ExtensionName: "night-owl", DisplayName: "Night Owl", Description: "A theme for night owls"},
			galleryExt{PublisherName: "f", ExtensionName: "one-dark", DisplayName: "One Dark Pro", Tags: []string{"Theme"}},
		)}},
	})

	res, err := invoke(t, p, "search", plugin.InvokeRequest{Lang: "zh"})
	require.NoError(t, err)
	payload := decodeData(t, res)

	keys := make([]string, 0, len(payload.Items))
	for _, item := range payload.Items {
		keys = append(keys, item.Key)
	}
	require.Equal(t, []string{"e.night-owl", "f.one-dark"}, keys, "图标类主题（tag 与文案正则）都要过滤掉")
	require.Equal(t, 2, payload.Total)
	require.Len(t, host.seen(), 1)
}

func TestSearch_ItemProps(t *testing.T) {
	host, p := newFakeHost(t, map[string][]fakeReply{
		testGalleryURL: {{status: 200, body: galleryBody(
			galleryExt{
				PublisherName: "sdras", PublisherDisplay: "Night Owl Publisher", ExtensionName: "night-owl",
				DisplayName: "Night Owl", Description: "A theme for night owls", Installs: int64Ptr(1_234_567),
			},
			galleryExt{
				PublisherName: "johnpapa", ExtensionName: "winter-is-coming", DisplayName: "  ",
				Installs: int64Ptr(0),
			},
		)}},
	})

	res, err := invoke(t, p, "search", plugin.InvokeRequest{Lang: "zh"})
	require.NoError(t, err)
	payload := decodeData(t, res)
	require.Len(t, payload.Items, 2)

	first := payload.Items[0]
	require.Equal(t, "sdras.night-owl", first.Key)
	require.Equal(t, "sdras.night-owl", first.Props["extensionId"], "行内动作与「已导入」判定要用的全串")
	require.Equal(t, "Night Owl", first.Props["title"])
	require.Equal(t, "Night Owl Publisher", first.Props["subtitle"], "发布者展示名（没有才回落 publisherName）")
	require.Equal(t, "A theme for night owls", first.Props["description"])
	require.Equal(t, "1.2M 次安装", first.Props["badge"])

	second := payload.Items[1]
	require.Equal(t, "johnpapa.winter-is-coming", second.Key)
	require.Equal(t, "winter-is-coming", second.Props["title"], "displayName 空回落 extensionName")
	require.Equal(t, "johnpapa", second.Props["subtitle"])
	require.NotContains(t, second.Props, "description", "没有简介就不给这个键")
	require.NotContains(t, second.Props, "badge", "安装量为 0 不画徽标")

	require.Len(t, host.seen(), 1)
}

func TestSearch_BadgeText(t *testing.T) {
	cases := []struct {
		installs int64
		lang     string
		want     string
	}{
		{installs: 999, lang: "zh", want: "999 次安装"},
		{installs: 1_000, lang: "zh", want: "1K 次安装"},
		{installs: 1_234, lang: "zh", want: "1.2K 次安装"},
		{installs: 1_250, lang: "zh", want: "1.3K 次安装"},
		{installs: 1_999, lang: "zh", want: "2.0K 次安装"},
		{installs: 2_000_000, lang: "zh", want: "2M 次安装"},
		{installs: 1_234_567, lang: "zh", want: "1.2M 次安装"},
		{installs: 1_250_000, lang: "zh", want: "1.3M 次安装"},
		{installs: 1_234_567, lang: "en", want: "1.2M installs"},
	}

	for _, tc := range cases {
		t.Run(fmt.Sprintf("%d-%s", tc.installs, tc.lang), func(t *testing.T) {
			_, p := newFakeHost(t, map[string][]fakeReply{
				testGalleryURL: {{status: 200, body: galleryBody(galleryExt{
					PublisherName: "pub", ExtensionName: "theme", DisplayName: "Theme",
					Installs: int64Ptr(tc.installs),
				})}},
			})

			res, err := invoke(t, p, "search", plugin.InvokeRequest{Lang: tc.lang})
			require.NoError(t, err)
			require.Equal(t, tc.want, decodeData(t, res).Items[0].Props["badge"])
		})
	}
}

func TestSearch_ParamsQueryFallback(t *testing.T) {
	host, p := newFakeHost(t, map[string][]fakeReply{
		testGalleryURL: {{status: 200, body: galleryBody()}},
	})

	_, err := invoke(t, p, "search", plugin.InvokeRequest{Params: map[string]any{"query": "dracula"}})
	require.NoError(t, err)

	criteria := decodeGalleryRequest(t, host.seen()[0]).Filters[0].Criteria
	require.Len(t, criteria, 4)
	require.Equal(t, 10, criteria[3].FilterType)
	require.Equal(t, "dracula", criteria[3].Value)
}

func TestSearch_EmptyResults(t *testing.T) {
	_, p := newFakeHost(t, map[string][]fakeReply{
		testGalleryURL: {{status: 200, body: `{"results":[]}`}},
	})

	res, err := invoke(t, p, "search", plugin.InvokeRequest{Lang: "zh"})
	require.NoError(t, err)
	payload := decodeData(t, res)
	require.NotNil(t, payload.Items, "空结果也要是空数组，不是 null")
	require.Empty(t, payload.Items)
	require.Equal(t, 0, payload.Total)
}

func TestSearch_UpstreamFailures(t *testing.T) {
	cases := []struct {
		name  string
		reply fakeReply
	}{
		{name: "上游 500", reply: fakeReply{status: 500, body: "boom"}},
		{name: "上游 404", reply: fakeReply{status: 404, body: "nope"}},
		{name: "响应体不是 JSON", reply: fakeReply{status: 200, body: "<html>"}},
		{name: "响应被截断", reply: fakeReply{status: 200, body: galleryBody(), truncated: true}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, p := newFakeHost(t, map[string][]fakeReply{testGalleryURL: {tc.reply}})

			_, err := invoke(t, p, "search", plugin.InvokeRequest{Lang: "zh"})
			require.EqualError(t, err, "theme marketplace request failed")
		})
	}
}

func TestSearch_HostDenied(t *testing.T) {
	_, p := newFakeHost(t, map[string][]fakeReply{testGalleryURL: {{denied: true}}})

	_, err := invoke(t, p, "search", plugin.InvokeRequest{Lang: "zh"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "插件未获授权访问该域名")
	require.Contains(t, err.Error(), "marketplace.visualstudio.com")
	require.Contains(t, err.Error(), "插件")

	_, err = invoke(t, p, "search", plugin.InvokeRequest{Lang: "en"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "not granted access to this host")
}

func TestSearch_HostRateLimited(t *testing.T) {
	_, p := newFakeHost(t, map[string][]fakeReply{testGalleryURL: {{rateLimited: true}}})

	_, err := invoke(t, p, "search", plugin.InvokeRequest{Lang: "zh"})
	require.EqualError(t, err, "插件代抓被限速，请稍后再试")
}

func TestSearch_CanceledContext(t *testing.T) {
	_, p := newFakeHost(t, map[string][]fakeReply{testGalleryURL: {{status: 200, body: galleryBody()}}})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := invoker(t, p, "search").Invoke(ctx, plugin.InvokeRequest{Lang: "zh"})
	require.EqualError(t, err, "theme marketplace request failed", "超时 / 取消要收成插件自己的错误原因，不能让宿主报 502")
}

// ---------- 导入 ----------

func TestImport_InvalidID(t *testing.T) {
	cases := []struct {
		name  string
		param string
	}{
		{name: "空", param: ""},
		{name: "只有空白", param: "   "},
		{name: "没有点", param: "nightowl"},
		{name: "多段", param: "a.b.c"},
		{name: "带空格", param: "sdras night owl"},
		{name: "带斜杠", param: "sdras/night-owl"},
		{name: "带路径穿越", param: "../../etc/passwd"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host, p := newFakeHost(t, map[string][]fakeReply{})

			_, err := invoke(t, p, "import", plugin.InvokeRequest{
				Params: map[string]any{"extensionId": tc.param},
			})
			require.EqualError(t, err, "invalid: expected a marketplace id like publisher.extension")
			require.Empty(t, host.seen(), "id 非法就不该出网")
		})
	}
}

func TestImport_BadPayload(t *testing.T) {
	host, p := newFakeHost(t, map[string][]fakeReply{})

	_, err := invoke(t, p, "import", plugin.InvokeRequest{Payload: json.RawMessage(`{"key":`)})
	require.EqualError(t, err, "invalid request body")
	require.Empty(t, host.seen())
}

func TestImport_ExtensionIDSources(t *testing.T) {
	vsix := buildVSIX(t, zip.Deflate, map[string][]byte{
		"extension/package.json":          packageJSON(themeJSON("Night Owl", "vs-dark", "themes/night-owl.json", "")),
		"extension/themes/night-owl.json": []byte(`{"name":"Night Owl"}`),
	})

	cases := []struct {
		name string
		req  plugin.InvokeRequest
	}{
		{name: "行 payload props", req: plugin.InvokeRequest{Payload: json.RawMessage(
			`{"key":"sdras.night-owl","props":{"extensionId":"sdras.night-owl","title":"Night Owl"}}`)}},
		{name: "行 payload key 回落", req: plugin.InvokeRequest{Payload: json.RawMessage(
			`{"key":"sdras.night-owl","props":{"title":"Night Owl"}}`)}},
		{name: "payload 顶层", req: plugin.InvokeRequest{Payload: json.RawMessage(`{"extensionId":"sdras.night-owl"}`)}},
		{name: "params", req: plugin.InvokeRequest{Params: map[string]any{"extensionId": "sdras.night-owl"}}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, p := newFakeHost(t, map[string][]fakeReply{
				testGalleryURL: {{status: 200, body: galleryBody(galleryExt{
					PublisherName: "sdras", ExtensionName: "night-owl",
					Versions: [][]fileSpec{{{AssetType: vsixAsset, Source: vsixURL}}},
				})}},
				vsixURL: {{status: 200, contentType: "application/octet-stream", body: vsix}},
			})

			res, err := invoke(t, p, "import", tc.req)
			require.NoError(t, err)
			require.Equal(t, "sdras.night-owl", decodeEffects(t, res).ExtensionID)
		})
	}
}

func TestImport_ResolveNotFound(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{name: "没有结果", body: `{"results":[]}`},
		{name: "结果里没有扩展", body: `{"results":[{"extensions":[]}]}`},
		{name: "没有版本", body: galleryBody(galleryExt{PublisherName: "sdras", ExtensionName: "night-owl"})},
		{name: "版本里没有 vsix 资源", body: galleryBody(galleryExt{
			PublisherName: "sdras", ExtensionName: "night-owl",
			Versions: [][]fileSpec{{{AssetType: "Microsoft.VisualStudio.Services.VsixManifest", Source: vsixURL}}},
		})},
		{name: "vsix 地址为空", body: galleryBody(galleryExt{
			PublisherName: "sdras", ExtensionName: "night-owl",
			Versions: [][]fileSpec{{{AssetType: vsixAsset, Source: "   "}}},
		})},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host, p := newFakeHost(t, map[string][]fakeReply{testGalleryURL: {{status: 200, body: tc.body}}})

			_, err := invoke(t, p, "import", plugin.InvokeRequest{
				Params: map[string]any{"extensionId": "sdras.night-owl"},
			})
			require.EqualError(t, err, "theme extension not found")

			requests := host.seen()
			require.Len(t, requests, 1, "解析不到 vsix 就不该去下载")
			body := decodeGalleryRequest(t, requests[0])
			require.Len(t, body.Filters, 1)
			require.Equal(t, 1, body.Filters[0].PageSize)
			require.Equal(t, 914, body.Flags)
			require.Equal(t, []struct {
				FilterType int    `json:"filterType"`
				Value      string `json:"value"`
			}{{7, "sdras.night-owl"}}, body.Filters[0].Criteria)
		})
	}
}

func TestImport_HostEffects(t *testing.T) {
	vsix := buildVSIX(t, zip.Deflate, map[string][]byte{
		"extension/package.json": packageJSON(
			themeJSON("Night Owl", "vs-dark", "themes/night-owl.json", ""),
			themeJSON("Night Owl Light", "vs", "./themes/light.json", ""),
			themeJSON("Solarized", "hc-black", "themes/solarized.json", "themes/base.json"),
			themeJSON("  ", "weird-ui-theme", "themes/no-label.json", ""),
			themeJSON("Only Include", "vs-dark", "", "themes/base.json"),
			themeJSON("Missing File", "vs-dark", "themes/missing.json", ""),
		),
		"extension/themes/night-owl.json":   []byte("\uFEFF{\"name\":\"Night Owl\",\"colors\":{\"editor.background\":\"#011627\"}}"),
		"extension/themes/light.json":       []byte(`{"name":"Night Owl Light"}`),
		"extension/themes/solarized.json":   []byte(`{"name":"Solarized"}`),
		"extension/themes/no-label.json":    []byte(`{"name":"No Label"}`),
		"extension/themes/invalid-utf8.bin": {0xff, 0xfe, 0x41},
	})

	host, p := newFakeHost(t, map[string][]fakeReply{
		testGalleryURL: {{status: 200, body: galleryBody(galleryExt{
			PublisherName: "sdras", ExtensionName: "night-owl",
			Versions: [][]fileSpec{{
				{AssetType: "Microsoft.VisualStudio.Services.VsixManifest", Source: "https://example.com/manifest"},
				{AssetType: vsixAsset, Source: vsixURL},
			}},
		})}},
		vsixURL: {{status: 200, contentType: "application/octet-stream", body: vsix}},
	})

	res, err := invoke(t, p, "import", plugin.InvokeRequest{
		Payload: json.RawMessage(`{"key":"sdras.night-owl","props":{"extensionId":"sdras.night-owl"}}`),
		Lang:    "zh",
	})
	require.NoError(t, err)

	input := decodeEffects(t, res)
	require.Equal(t, "sdras.night-owl", input.ExtensionID)
	require.Len(t, input.Themes, 5, "缺文件的主题跳过；只有 include 的照样上报")

	require.Equal(t, "Night Owl", input.Themes[0].Name)
	require.Equal(t, "dark", input.Themes[0].Mode)
	require.False(t, input.Themes[0].HasInclude)
	require.Equal(t, `{"name":"Night Owl","colors":{"editor.background":"#011627"}}`, input.Themes[0].Colors, "BOM 要剥掉")

	require.Equal(t, "Night Owl Light", input.Themes[1].Name)
	require.Equal(t, "light", input.Themes[1].Mode)
	require.Equal(t, `{"name":"Night Owl Light"}`, input.Themes[1].Colors, "./ 前缀要归一成 extension/ 下的路径")

	require.Equal(t, "Solarized", input.Themes[2].Name)
	require.Equal(t, "dark", input.Themes[2].Mode, "hc-black 算深色")
	require.True(t, input.Themes[2].HasInclude, "带 include 的主题由宿主跳过")

	require.Equal(t, "VS Code Theme", input.Themes[3].Name, "label 空回落")
	require.Equal(t, "", input.Themes[3].Mode, "认不出的 uiTheme 留空")

	require.Equal(t, "Only Include", input.Themes[4].Name)
	require.True(t, input.Themes[4].HasInclude)
	require.Empty(t, input.Themes[4].Colors, "path 空的纯 include 主题不带配色原文")

	requests := host.seen()
	require.Len(t, requests, 2)
	require.Equal(t, testGalleryURL, requests[0].URL)
	require.Equal(t, vsixURL, requests[1].URL)
	require.Equal(t, "GET", requests[1].Method)
	require.Equal(t, plugin.NetEncodingBase64, requests[1].ResponseEncoding, "vsix 是二进制，必须走 base64 通道")
	require.Equal(t, "Krss-ThemeMarketplace", requests[1].Headers["User-Agent"])
}

func TestImport_ZipFailures(t *testing.T) {
	cases := []struct {
		name string
		vsix string
	}{
		{name: "不是 zip", vsix: "not a zip at all"},
		{name: "缺 extension/package.json", vsix: buildVSIX(t, zip.Store, map[string][]byte{
			"extension/themes/a.json": []byte(`{}`),
		})},
		{name: "package.json 不是 JSON", vsix: buildVSIX(t, zip.Store, map[string][]byte{
			"extension/package.json": []byte(`{"contributes":`),
		})},
		{name: "没有 contributes.themes", vsix: buildVSIX(t, zip.Store, map[string][]byte{
			"extension/package.json": []byte(`{"contributes":{}}`),
		})},
		{name: "themes 是空数组", vsix: buildVSIX(t, zip.Store, map[string][]byte{
			"extension/package.json": packageJSON(),
		})},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, p := newFakeHost(t, map[string][]fakeReply{
				testGalleryURL: {{status: 200, body: galleryBody(galleryExt{
					PublisherName: "sdras", ExtensionName: "night-owl",
					Versions: [][]fileSpec{{{AssetType: vsixAsset, Source: vsixURL}}},
				})}},
				vsixURL: {{status: 200, body: tc.vsix}},
			})

			_, err := invoke(t, p, "import", plugin.InvokeRequest{
				Params: map[string]any{"extensionId": "sdras.night-owl"},
			})
			require.EqualError(t, err, "theme marketplace request failed")
		})
	}
}

func TestImport_VSIXDownloadFailure(t *testing.T) {
	cases := []struct {
		name  string
		reply fakeReply
	}{
		{name: "vsix 404", reply: fakeReply{status: 404, body: "gone"}},
		{name: "宿主没给 base64", reply: fakeReply{status: 200, body: ""}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, p := newFakeHost(t, map[string][]fakeReply{
				testGalleryURL: {{status: 200, body: galleryBody(galleryExt{
					PublisherName: "sdras", ExtensionName: "night-owl",
					Versions: [][]fileSpec{{{AssetType: vsixAsset, Source: vsixURL}}},
				})}},
				vsixURL: {tc.reply},
			})

			_, err := invoke(t, p, "import", plugin.InvokeRequest{
				Params: map[string]any{"extensionId": "sdras.night-owl"},
			})
			require.EqualError(t, err, "theme marketplace request failed")
		})
	}
}

func TestImport_ThreeGates(t *testing.T) {
	t.Run("单条目超 16MiB 跳过", func(t *testing.T) {
		oversized := bytes.Repeat([]byte("a"), (16<<20)+1)
		vsix := buildVSIX(t, zip.Deflate, map[string][]byte{
			"extension/package.json": packageJSON(
				themeJSON("Small", "vs-dark", "themes/small.json", ""),
				themeJSON("Huge", "vs-dark", "themes/huge.json", ""),
			),
			"extension/themes/small.json": []byte(`{"name":"Small"}`),
			"extension/themes/huge.json":  oversized,
		})
		_, p := newFakeHost(t, map[string][]fakeReply{
			testGalleryURL: {{status: 200, body: galleryBody(galleryExt{
				PublisherName: "pub", ExtensionName: "ext",
				Versions: [][]fileSpec{{{AssetType: vsixAsset, Source: vsixURL}}},
			})}},
			vsixURL: {{status: 200, body: vsix}},
		})

		res, err := invoke(t, p, "import", plugin.InvokeRequest{
			Params: map[string]any{"extensionId": "pub.ext"},
		})
		require.NoError(t, err)
		input := decodeEffects(t, res)
		require.Len(t, input.Themes, 1, "超限条目跳过，不报错")
		require.Equal(t, "Small", input.Themes[0].Name)
	})

	t.Run("最多 64 条", func(t *testing.T) {
		themes := make([]string, 0, 70)
		files := map[string][]byte{}
		for i := 0; i < 70; i++ {
			name := fmt.Sprintf("themes/t%02d.json", i)
			themes = append(themes, themeJSON(fmt.Sprintf("Theme %02d", i), "vs-dark", name, ""))
			files["extension/"+name] = []byte(fmt.Sprintf(`{"name":"Theme %02d"}`, i))
		}
		files["extension/package.json"] = packageJSON(themes...)
		vsix := buildVSIX(t, zip.Deflate, files)

		_, p := newFakeHost(t, map[string][]fakeReply{
			testGalleryURL: {{status: 200, body: galleryBody(galleryExt{
				PublisherName: "pub", ExtensionName: "ext",
				Versions: [][]fileSpec{{{AssetType: vsixAsset, Source: vsixURL}}},
			})}},
			vsixURL: {{status: 200, body: vsix}},
		})

		res, err := invoke(t, p, "import", plugin.InvokeRequest{
			Params: map[string]any{"extensionId": "pub.ext"},
		})
		require.NoError(t, err)
		input := decodeEffects(t, res)
		require.Len(t, input.Themes, 64)
		require.Equal(t, "Theme 00", input.Themes[0].Name)
		require.Equal(t, "Theme 63", input.Themes[63].Name)
	})

	t.Run("解包总量超 64MiB 截断", func(t *testing.T) {
		// 6 个 16MiB 的主题文件（deflate 后很小）：吃满 64MiB 预算后剩下的条目不再解包。
		chunk := bytes.Repeat([]byte("a"), 16<<20)
		themes := make([]string, 0, 6)
		files := map[string][]byte{}
		for i := 0; i < 6; i++ {
			name := fmt.Sprintf("themes/t%d.json", i)
			themes = append(themes, themeJSON(fmt.Sprintf("Theme %d", i), "vs-dark", name, ""))
			files["extension/"+name] = chunk
		}
		files["extension/package.json"] = packageJSON(themes...)
		vsix := buildVSIX(t, zip.Deflate, files)

		_, p := newFakeHost(t, map[string][]fakeReply{
			testGalleryURL: {{status: 200, body: galleryBody(galleryExt{
				PublisherName: "pub", ExtensionName: "ext",
				Versions: [][]fileSpec{{{AssetType: vsixAsset, Source: vsixURL}}},
			})}},
			vsixURL: {{status: 200, body: vsix}},
		})

		res, err := invoke(t, p, "import", plugin.InvokeRequest{
			Params: map[string]any{"extensionId": "pub.ext"},
		})
		require.NoError(t, err)
		input := decodeEffects(t, res)
		// package.json 也吃预算，所以第 4 个 16MiB 条目已经装不下（剩余 < 16MiB ⇒ 超限跳过）。
		require.Len(t, input.Themes, 3, "总量闸门：64MiB 预算吃满就停")
		require.Equal(t, "Theme 0", input.Themes[0].Name)
		require.Equal(t, "Theme 2", input.Themes[2].Name)
	})
}

func TestImport_InvalidUTF8Colors(t *testing.T) {
	vsix := buildVSIX(t, zip.Store, map[string][]byte{
		"extension/package.json":       packageJSON(themeJSON("Broken", "vs-dark", "themes/broken.json", "")),
		"extension/themes/broken.json": {0x7b, 0x22, 0x61, 0x22, 0x3a, 0x22, 0xff, 0xfe, 0x22, 0x7d},
	})
	_, p := newFakeHost(t, map[string][]fakeReply{
		testGalleryURL: {{status: 200, body: galleryBody(galleryExt{
			PublisherName: "pub", ExtensionName: "ext",
			Versions: [][]fileSpec{{{AssetType: vsixAsset, Source: vsixURL}}},
		})}},
		vsixURL: {{status: 200, body: vsix}},
	})

	res, err := invoke(t, p, "import", plugin.InvokeRequest{
		Params: map[string]any{"extensionId": "pub.ext"},
	})
	require.NoError(t, err)
	input := decodeEffects(t, res)
	require.Len(t, input.Themes, 1)
	require.Contains(t, input.Themes[0].Colors, "\uFFFD", "非法 UTF-8 换成替换字符，载荷仍是合法 JSON")
}
