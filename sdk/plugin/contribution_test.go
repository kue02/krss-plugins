package plugin_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/plugin"
)

// TestSurfaces 宿主暴露的插入位置名单：无重复、且每个都被 IsSupportedSurface 认可。
func TestSurfaces(t *testing.T) {
	seen := make(map[plugin.Surface]bool, len(plugin.Surfaces))
	for _, s := range plugin.Surfaces {
		require.False(t, seen[s], "surface 重复：%s", s)
		seen[s] = true
		require.True(t, plugin.IsSupportedSurface(s), "列在 Surfaces 里的必须被认可：%s", s)
	}
	require.NotEmpty(t, plugin.Surfaces)
	require.True(t, plugin.IsSupportedSurface(plugin.SurfaceFolderContextMenu))
	require.True(t, plugin.IsSupportedSurface(plugin.SurfaceFilterContextMenu))
	require.True(t, plugin.IsSupportedSurface(plugin.SurfaceFeedContextMenu))
	require.True(t, plugin.IsSupportedSurface(plugin.SurfaceAddFeedSource))
	require.True(t, plugin.IsSupportedSurface(plugin.SurfaceReaderSidebar))
	require.True(t, plugin.IsSupportedSurface(plugin.SurfaceEntryDetailSidebar))
	// 新挂点都在 Surfaces 名单里，且取值与前端 surfaces.ts 对齐。
	require.Contains(t, plugin.Surfaces, plugin.SurfaceAddFeedSource)
	require.Contains(t, plugin.Surfaces, plugin.SurfaceReaderSidebar)
	require.Contains(t, plugin.Surfaces, plugin.SurfaceEntryDetailSidebar)
}

// TestSurfaces_UnknownRejected 名单外的一律不认（插件不能自造插入位置）。
func TestSurfaces_UnknownRejected(t *testing.T) {
	require.False(t, plugin.IsSupportedSurface("entry.whatever"))
	require.False(t, plugin.IsSupportedSurface(""))
}

// TestSelection 选区是否为空：判断口径要严（任一字段有值就不算空）。
func TestSelection(t *testing.T) {
	require.True(t, plugin.Selection{}.IsEmpty(), "全空的选区算空")

	require.False(t, plugin.Selection{EntryIDs: []int64{1}}.IsEmpty())
	require.False(t, plugin.Selection{FeedIDs: []int64{2}}.IsEmpty())

	filterID := int64(3)
	require.False(t, plugin.Selection{FilterID: &filterID}.IsEmpty())

	folderID := int64(5)
	require.False(t, plugin.Selection{FolderID: &folderID}.IsEmpty(), "folder.contextmenu 的 folderId 不能算空选区")

	viewID := int64(4)
	require.False(t, plugin.Selection{ViewID: &viewID}.IsEmpty())

	require.False(t, plugin.Selection{TextRange: &plugin.TextRange{Start: 0, End: 2, Text: "ab"}}.IsEmpty())
}

// TestSelection_UnmarshalAcceptsStringIDs 宿主发字符串 id（int64 安全），
// 手写 curl 发数字也得认；19 位 id 必须原样还原。
func TestSelection_UnmarshalAcceptsStringIDs(t *testing.T) {
	var got plugin.Selection
	require.NoError(t, json.Unmarshal([]byte(`{"entryIds":["2114685590489272320"],"feedIds":[1],"filterId":"2100484683115532288","folderId":"2100484683115532999","viewId":2}`), &got))
	require.Equal(t, []int64{2114685590489272320}, got.EntryIDs)
	require.Equal(t, []int64{1}, got.FeedIDs)
	require.NotNil(t, got.FilterID)
	require.Equal(t, int64(2100484683115532288), *got.FilterID)
	require.NotNil(t, got.FolderID)
	require.Equal(t, int64(2100484683115532999), *got.FolderID)
	require.NotNil(t, got.ViewID)
	require.Equal(t, int64(2), *got.ViewID)

	// 数字形式也认。
	var numeric plugin.Selection
	require.NoError(t, json.Unmarshal([]byte(`{"folderId":42}`), &numeric))
	require.NotNil(t, numeric.FolderID)
	require.Equal(t, int64(42), *numeric.FolderID)
}

// TestSelection_UnmarshalRejectsGarbage 非数字 id 要报错，不能静默变 0。
func TestSelection_UnmarshalRejectsGarbage(t *testing.T) {
	var got plugin.Selection
	require.Error(t, json.Unmarshal([]byte(`{"entryIds":["abc"]}`), &got))
}

// TestContribution_HeightAndInvokeBaseURL 通用小补齐：富面板 height、动作直调 baseUrl。
func TestContribution_HeightAndInvokeBaseURL(t *testing.T) {
	raw, err := json.Marshal(plugin.Contribution{ID: "panel", Surface: plugin.SurfaceSettingsSection, Page: "index.html", Height: 520})
	require.NoError(t, err)
	require.Contains(t, string(raw), `"height":520`)

	raw, err = json.Marshal(plugin.InvokeRequest{Action: "share", BaseURL: "https://krss.example"})
	require.NoError(t, err)
	require.Contains(t, string(raw), `"baseUrl":"https://krss.example"`)

	// 旧结果（message only）保持无多余字段。
	raw, err = json.Marshal(plugin.InvokeResult{Kind: plugin.ResultKindDialog, Payload: json.RawMessage(`{"title":"t","copy":"https://x"}`)})
	require.NoError(t, err)
	require.Contains(t, string(raw), `"kind":"dialog"`)
}

// TestInvokeResult_FilesJSON 导出文件走 InvokeResult.Files（56-30）：
// 键名固定、空结果不多出 files（老前端/老插件互不影响）。
func TestInvokeResult_FilesJSON(t *testing.T) {
	raw, err := json.Marshal(plugin.InvokeResult{
		Message: "已导出",
		Files: []plugin.ExportFile{{
			Filename: "krss/2026-10-27 一只猫.md",
			Content:  "# 一只猫\n",
			MIME:     "text/markdown",
		}},
	})
	require.NoError(t, err)
	require.JSONEq(t, `{"message":"已导出","files":[{"filename":"krss/2026-10-27 一只猫.md","content":"# 一只猫\n","mime":"text/markdown"}]}`, string(raw))

	empty, err := json.Marshal(plugin.InvokeResult{Message: "ok"})
	require.NoError(t, err)
	require.JSONEq(t, `{"message":"ok"}`, string(empty))
}

// TestContribution_UnmarshalMatchString 旧行为：match 是字符串 → 进 Match，MatchSpec 保持 nil。
func TestContribution_UnmarshalMatchString(t *testing.T) {
	var got plugin.Contribution
	require.NoError(t, json.Unmarshal([]byte(`{"id":"comments","surface":"entry.detail.footer","action":"","label":"评论","page":"index.html","match":"bilibili.com"}`), &got))
	require.Equal(t, "bilibili.com", got.Match)
	require.Nil(t, got.MatchSpec)
	require.Equal(t, "index.html", got.Page)
}

// TestContribution_UnmarshalMatchObject 新行为：match 是对象谓词 → 进 MatchSpec（types/feedIds/hosts），Match 保持空。
func TestContribution_UnmarshalMatchObject(t *testing.T) {
	var got plugin.Contribution
	require.NoError(t, json.Unmarshal([]byte(`{"id":"comments","surface":"entry.detail.footer","action":"","label":"评论","page":"index.html","match":{"types":["video","article"],"feedIds":[12,34],"hosts":["bilibili.com","youtube.com"]}}`), &got))
	require.Empty(t, got.Match)
	require.NotNil(t, got.MatchSpec)
	require.Equal(t, []string{"video", "article"}, got.MatchSpec.Types)
	require.Equal(t, []int64{12, 34}, got.MatchSpec.FeedIDs)
	require.Equal(t, []string{"bilibili.com", "youtube.com"}, got.MatchSpec.Hosts)
}

// TestContribution_UnmarshalOrder order 字段（排序权重）能解析，缺省为 0。
func TestContribution_UnmarshalOrder(t *testing.T) {
	var withOrder plugin.Contribution
	require.NoError(t, json.Unmarshal([]byte(`{"id":"c","surface":"entry.detail.footer","action":"","label":"c","order":7}`), &withOrder))
	require.Equal(t, 7, withOrder.Order)

	var noOrder plugin.Contribution
	require.NoError(t, json.Unmarshal([]byte(`{"id":"c","surface":"entry.detail.footer","action":"","label":"c"}`), &noOrder))
	require.Equal(t, 0, noOrder.Order)
}

// TestContribution_UnmarshalPreservesOtherFields 自定义 Unmarshal（为了 match 兼容）绝对不能丢其它字段：
// 用一条塞满字段的 JSON 解码后逐项断言，尤其 match 是对象时其余字段也要在。
func TestContribution_UnmarshalPreservesOtherFields(t *testing.T) {
	raw := `{
		"plugin":"bilicomments",
		"id":"comments",
		"surface":"entry.detail.footer",
		"op":"replace",
		"target":"host-element",
		"action":"openComments",
		"label":"评论",
		"icon":"message",
		"group":"footer",
		"confirm":"确定？",
		"fields":[{"key":"k","label":"L","type":"text","required":true,"placeholder":"p"}],
		"selection":"single",
		"refresh":["entries"],
		"page":"index.html",
		"match":{"hosts":["bilibili.com"]},
		"order":3,
		"permissions":["ui:custom","network"],
		"requirePermissions":["feeds:write"]
	}`
	var got plugin.Contribution
	require.NoError(t, json.Unmarshal([]byte(raw), &got))
	require.Equal(t, "bilicomments", got.Plugin)
	require.Equal(t, "comments", got.ID)
	require.Equal(t, plugin.SurfaceEntryDetailFooter, got.Surface)
	require.Equal(t, "replace", got.Op)
	require.Equal(t, "host-element", got.Target)
	require.Equal(t, "openComments", got.Action)
	require.Equal(t, "评论", got.Label)
	require.Equal(t, "message", got.Icon)
	require.Equal(t, "footer", got.Group)
	require.Equal(t, "确定？", got.Confirm)
	require.Len(t, got.Fields, 1)
	require.Equal(t, "k", got.Fields[0].Key)
	require.Equal(t, plugin.SelectionSingle, got.Selection)
	require.Equal(t, []string{"entries"}, got.Refresh)
	require.Equal(t, "index.html", got.Page)
	require.NotNil(t, got.MatchSpec)
	require.Equal(t, []string{"bilibili.com"}, got.MatchSpec.Hosts)
	require.Equal(t, 3, got.Order)
	require.Equal(t, []string{"ui:custom", "network"}, got.Permissions)
	require.Equal(t, []string{"feeds:write"}, got.RequirePermissions)
}

// TestContribution_UnmarshalMatchNullAndUnknown null / 未知标量 / 缺省都安全：不报错、不动字段。
func TestContribution_UnmarshalMatchNullAndUnknown(t *testing.T) {
	var withNull plugin.Contribution
	require.NoError(t, json.Unmarshal([]byte(`{"id":"c","surface":"entry.detail.footer","action":"","label":"c","match":null}`), &withNull))
	require.Empty(t, withNull.Match)
	require.Nil(t, withNull.MatchSpec)

	var withNumber plugin.Contribution
	require.NoError(t, json.Unmarshal([]byte(`{"id":"c","surface":"entry.detail.footer","action":"","label":"c","match":123}`), &withNumber))
	require.Empty(t, withNumber.Match)
	require.Nil(t, withNumber.MatchSpec)
	require.Equal(t, "c", withNumber.Label)
}

// TestContribution_MarshalMatchSpec 下发前端的形状：matchSpec 用驼峰键，order 只在非 0 时出现；
// 旧字符串 match 仍走 match 键；空的 MatchSpec/Order 不出现在 JSON 里。
func TestContribution_MarshalMatchSpec(t *testing.T) {
	raw, err := json.Marshal(plugin.Contribution{
		ID:        "comments",
		Surface:   plugin.SurfaceEntryDetailFooter,
		Action:    "",
		Label:     "评论",
		Page:      "index.html",
		MatchSpec: &plugin.MatchSpec{Types: []string{"video"}, FeedIDs: []int64{12}, Hosts: []string{"bilibili.com"}},
		Order:     2,
	})
	require.NoError(t, err)
	require.JSONEq(t, `{"id":"comments","surface":"entry.detail.footer","action":"","label":"评论","page":"index.html","selection":"","matchSpec":{"types":["video"],"feedIds":[12],"hosts":["bilibili.com"]},"order":2}`, string(raw))

	plain, err := json.Marshal(plugin.Contribution{ID: "x", Surface: plugin.SurfaceEntryDetailFooter, Action: "", Label: "x", Match: "bilibili.com"})
	require.NoError(t, err)
	require.JSONEq(t, `{"id":"x","surface":"entry.detail.footer","action":"","label":"x","selection":"","match":"bilibili.com"}`, string(plain))
}

// TestResultKinds 结果种类名单：无重复、升序、每一项都被 IsResultKind 认可。
// 前端 frontend/src/plugins/areaResult.test.ts 有一条「跨语言同源」断言：ResultKinds ⊆
// KNOWN_RESULT_KINDS ∪ AREA_KINDS、且 AREA_KINDS ⊆ ResultKinds —— 它用正则读 contribution.go，
// 不调用 IsResultKind。这里只保证 SDK 侧名单自洽；IsResultKind 没有运行时调用点，宿主不按它拒结果。
func TestResultKinds(t *testing.T) {
	seen := make(map[string]bool, len(plugin.ResultKinds))
	for i, kind := range plugin.ResultKinds {
		require.False(t, seen[kind], "结果种类重复：%s", kind)
		seen[kind] = true
		require.True(t, plugin.IsResultKind(kind), "列在 ResultKinds 里的必须被认可：%s", kind)
		if i > 0 {
			require.Less(t, plugin.ResultKinds[i-1], kind, "ResultKinds 要保持升序")
		}
	}
	require.NotEmpty(t, plugin.ResultKinds)
	require.Contains(t, plugin.ResultKinds, plugin.ResultKindHostEffects)
	require.Equal(t, "hostEffects", plugin.ResultKindHostEffects)
	require.Contains(t, plugin.ResultKinds, plugin.ResultKindPageModal)
	require.Equal(t, "pageModal", plugin.ResultKindPageModal)
	require.False(t, plugin.IsResultKind("host-effects"))
	require.False(t, plugin.IsResultKind(""))
}

// TestHostEffectsPayload 宿主副作用结果的下发形状：effects[]，每条 {effect, input}。
func TestHostEffectsPayload(t *testing.T) {
	payload := plugin.HostEffectsPayload{Effects: []plugin.HostEffect{
		{Effect: "theme.write", Input: json.RawMessage(`{"extensionId":"p.ext","themes":[]}`)},
	}}
	raw, err := json.Marshal(payload)
	require.NoError(t, err)
	require.JSONEq(t, `{"effects":[{"effect":"theme.write","input":{"extensionId":"p.ext","themes":[]}}]}`, string(raw))

	var back plugin.HostEffectsPayload
	require.NoError(t, json.Unmarshal([]byte(`{"effects":[{"effect":"theme.write"},{"effect":"x"}]}`), &back))
	require.Len(t, back.Effects, 2)
	require.Equal(t, "theme.write", back.Effects[0].Effect)
	require.Empty(t, back.Effects[0].Input, "input 可省略")
}
