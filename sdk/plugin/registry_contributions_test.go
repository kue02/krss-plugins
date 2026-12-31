package plugin_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/plugin"
)

// contributionPlugin test-only 假插件：只贡献界面项，其它扩展点全空。
type contributionPlugin struct {
	id    string
	items []plugin.Contribution
}

func (p contributionPlugin) Meta() plugin.Meta {
	return plugin.Meta{ID: p.id, Name: p.id, Builtin: true}
}
func (p contributionPlugin) Actions() []plugin.Action                   { return nil }
func (p contributionPlugin) SettingsSections() []plugin.SettingsSection { return nil }
func (p contributionPlugin) EntryProcessors() []plugin.EntryProcessor   { return nil }
func (p contributionPlugin) FetchClassifiers() []plugin.FetchClassifier { return nil }
func (p contributionPlugin) Contributions() []plugin.Contribution       { return p.items }

// pluginAAA 四条：1 条合法 + 1 条未知 surface + 1 条没 action + 1 条与合法项同 surface 同 id 的重复项。
func pluginAAA() contributionPlugin {
	return contributionPlugin{id: "aaa-demo", items: []plugin.Contribution{
		{ID: "a-open", Surface: plugin.SurfaceEntryContextMenu, Action: "open", Label: "打开"},
		{ID: "a-unknown", Surface: plugin.Surface("entry.whatever"), Action: "open", Label: "自造位置"},
		{ID: "a-noaction", Surface: plugin.SurfaceEntryListToolbar, Label: "没有动作"},
		{ID: "a-open", Surface: plugin.SurfaceEntryContextMenu, Action: "dup", Label: "重复 id"},
	}}
}

func pluginBBB() contributionPlugin {
	return contributionPlugin{id: "bbb-demo", items: []plugin.Contribution{
		{ID: "b-open", Surface: plugin.SurfaceEntryListToolbar, Action: "open", Label: "B 的按钮", Selection: plugin.SelectionMulti},
	}}
}

// TestRegistry_Contributions_Sanitize 未知 surface / 空 action / 同 surface 同 id 重复项全部丢掉，Selection 兜底 none。
func TestRegistry_Contributions_Sanitize(t *testing.T) {
	r := plugin.NewRegistry()
	require.NoError(t, r.Register(pluginAAA()))
	require.NoError(t, r.Register(pluginBBB()))

	surfaces := r.AllContributions()

	require.Len(t, surfaces[plugin.SurfaceEntryContextMenu], 1, "A 的四条只能剩一条")
	a := surfaces[plugin.SurfaceEntryContextMenu][0]
	require.Equal(t, "a-open", a.ID)
	require.Equal(t, "open", a.Action, "重复项里的 dup 不该顶掉先到的那条")
	require.Equal(t, plugin.SelectionNone, a.Selection, "没声明 selection 时补 none")
	require.NotEmpty(t, a.Plugin, "归属插件必须由宿主注入")

	b := surfaces[plugin.SurfaceEntryListToolbar]
	require.Len(t, b, 1, "B 的合法项要在册，A 的空 action 项不在")
	require.Equal(t, "b-open", b[0].ID)
	require.Equal(t, plugin.SelectionMulti, b[0].Selection, "插件自己声明的 selection 不许被覆盖")

	_, hasUnknown := surfaces[plugin.Surface("entry.whatever")]
	require.False(t, hasUnknown, "未知 surface 不许出现在清单里")

	total := 0
	for _, items := range surfaces {
		total += len(items)
	}
	require.Equal(t, 2, total)
}

// TestRegistry_Contributions_OnlyEnabled 停用即从清单消失，再启用回来。
func TestRegistry_Contributions_OnlyEnabled(t *testing.T) {
	r := plugin.NewRegistry()
	require.NoError(t, r.Register(pluginAAA()))
	require.NoError(t, r.Register(pluginBBB()))

	require.True(t, r.SetEnabled("bbb-demo", false))
	require.Empty(t, r.AllContributions()[plugin.SurfaceEntryListToolbar], "B 停用后它的按钮要消失")
	require.Len(t, r.AllContributions()[plugin.SurfaceEntryContextMenu], 1, "A 还在")

	require.True(t, r.SetEnabled("aaa-demo", false))
	require.Empty(t, r.AllContributions(), "都停用后清单是空的（不是崩）")

	require.True(t, r.SetEnabled("bbb-demo", true))
	require.Len(t, r.AllContributions()[plugin.SurfaceEntryListToolbar], 1, "重新启用后回来")
}

// TestRegistry_Contributions_StableOrder 同一 surface 上多插件按插件 id 排序（输出稳定，前端不会跳）。
func TestRegistry_Contributions_StableOrder(t *testing.T) {
	r := plugin.NewRegistry()
	// 故意反序注册，验证不是靠 map 迭代顺序凑出来的
	require.NoError(t, r.Register(pluginBBB()))
	require.NoError(t, r.Register(pluginAAA()))

	require.NoError(t, r.Register(contributionPlugin{id: "zzz-demo", items: []plugin.Contribution{
		{ID: "z-cmd", Surface: plugin.SurfaceAppCommand, Action: "run", Label: "Z"},
	}}))
	require.NoError(t, r.Register(contributionPlugin{id: "ccc-demo", items: []plugin.Contribution{
		{ID: "c-cmd", Surface: plugin.SurfaceAppCommand, Action: "run", Label: "C"},
	}}))

	items := r.AllContributions()[plugin.SurfaceAppCommand]
	require.Len(t, items, 2)
	require.Equal(t, "c-cmd", items[0].ID, "按插件 id（ccc < zzz）排序")
	require.Equal(t, "z-cmd", items[1].ID)
}

// TestRegistry_Contributions_SinglePlugin 单插件取用同一套清洗规则；没装/没贡献都返回空。
func TestRegistry_Contributions_SinglePlugin(t *testing.T) {
	r := plugin.NewRegistry()
	require.NoError(t, r.Register(pluginAAA()))

	items := r.PluginContributions("aaa-demo")
	require.Len(t, items, 1)
	require.Equal(t, "a-open", items[0].ID)

	require.Empty(t, r.PluginContributions("ghost"))
	// 没有 ContributionsProvider 的插件（这里用 registry_test.go 里的 fakePlugin）
	require.NoError(t, r.Register(fakePlugin{}))
	require.Empty(t, r.PluginContributions("demo"))
}

// panelPlugin 声明 ui:custom 的插件，用来验「带 Page 的沙箱面板能挂在哪些 surface」。
type panelPlugin struct {
	id    string
	items []plugin.Contribution
}

func (p panelPlugin) Meta() plugin.Meta {
	return plugin.Meta{ID: p.id, Name: p.id, Builtin: true, Permissions: []string{plugin.PermissionUICustom}}
}
func (p panelPlugin) Actions() []plugin.Action                   { return nil }
func (p panelPlugin) SettingsSections() []plugin.SettingsSection { return nil }
func (p panelPlugin) EntryProcessors() []plugin.EntryProcessor   { return nil }
func (p panelPlugin) FetchClassifiers() []plugin.FetchClassifier { return nil }
func (p panelPlugin) Contributions() []plugin.Contribution       { return p.items }

// TestRegistry_Contributions_PanelSurfaces 契约 v2：settings.section / entry.detail.footer
// 允许带 Page 走沙箱 HTML 面板；view.toolbar 是 app 级动作挂点，带 Page 一律丢；按钮类 surface 带 Page 仍丢；不安全路径丢。
func TestRegistry_Contributions_PanelSurfaces(t *testing.T) {
	r := plugin.NewRegistry()
	require.NoError(t, r.Register(panelPlugin{id: "panel-demo", items: []plugin.Contribution{
		{ID: "settings", Surface: plugin.SurfaceSettingsSection, Page: "settings/index.html", Label: "设置"},
		{ID: "toolbar", Surface: plugin.SurfaceViewToolbar, Page: "toolbar.html", Label: "工具栏"},
		{ID: "detail", Surface: plugin.SurfaceEntryDetailFooter, Page: "detail.html", Label: "详情"},
		// 以下都该被丢
		{ID: "bad-surface", Surface: plugin.SurfaceEntryContextMenu, Page: "menu.html", Label: "按钮带面板"},
		{ID: "traversal", Surface: plugin.SurfaceSettingsSection, Page: "../secret.html", Label: "穿越"},
		{ID: "absolute", Surface: plugin.SurfaceSettingsSection, Page: "/etc/passwd", Label: "绝对路径"},
		{ID: "scheme", Surface: plugin.SurfaceSettingsSection, Page: "https://evil.example/x.html", Label: "带协议"},
		{ID: "encoded", Surface: plugin.SurfaceViewToolbar, Page: "%2e%2e/escape.html", Label: "编码穿越"},
	}}))

	surfaces := r.AllContributions()
	require.Len(t, surfaces[plugin.SurfaceSettingsSection], 1, "设置面板保留、穿越/绝对/协议路径丢掉")
	require.Equal(t, "settings", surfaces[plugin.SurfaceSettingsSection][0].ID)
	require.Equal(t, "settings/index.html", surfaces[plugin.SurfaceSettingsSection][0].Page)
	require.Empty(t, surfaces[plugin.SurfaceViewToolbar], "工具栏是 app 级动作挂点，不承载 iframe 面板，带 Page 一律丢")
	require.Len(t, surfaces[plugin.SurfaceEntryDetailFooter], 1)
	require.Empty(t, surfaces[plugin.SurfaceEntryContextMenu], "按钮类 surface 带 Page 仍丢")
}

// TestRegistry_Contributions_HostPanel panel 声明式面板：不需要 ui:custom；
// 支持 settings.section / feed.edit / folder.edit；其它挂点、带 Page 冲突、无 action 都丢弃。
func TestRegistry_Contributions_HostPanel(t *testing.T) {
	r := plugin.NewRegistry()
	require.NoError(t, r.Register(contributionPlugin{id: "host-panel", items: []plugin.Contribution{
		{ID: "panel", Surface: plugin.SurfaceSettingsSection, Action: "settingsPanel", Panel: true, Selection: plugin.SelectionNone},
		// 以下都该被丢：
		{ID: "wrong-surface", Surface: plugin.SurfaceFolderContextMenu, Action: "open", Panel: true, Label: "分享"},
		{ID: "page-conflict", Surface: plugin.SurfaceSettingsSection, Action: "settingsPanel", Panel: true, Page: "x.html"},
		{ID: "no-action", Surface: plugin.SurfaceSettingsSection, Panel: true, Selection: plugin.SelectionNone},
	}}))
	kept := r.AllContributions()[plugin.SurfaceSettingsSection]
	require.Len(t, kept, 1)
	require.Equal(t, "panel", kept[0].ID)
	require.True(t, kept[0].Panel)
	require.Equal(t, "settingsPanel", kept[0].Action)
	require.Empty(t, r.AllContributions()[plugin.SurfaceFolderContextMenu])
}

// TestRegistry_Contributions_EditDialogPanels 订阅/文件夹编辑弹窗的 panel 声明式面板：
// feed.edit 保留 Panel（也可混用 Page 沙箱页面），folder.edit 只保留 Panel；普通动作项仍丢弃。
func TestRegistry_Contributions_EditDialogPanels(t *testing.T) {
	r := plugin.NewRegistry()
	require.NoError(t, r.Register(contributionPlugin{id: "edit-panel", items: []plugin.Contribution{
		{ID: "feed-panel", Surface: plugin.SurfaceFeedEdit, Action: "feedPanel", Panel: true, Selection: plugin.SelectionSingle},
		{ID: "folder-panel", Surface: plugin.SurfaceFolderEdit, Action: "folderPanel", Panel: true, Selection: plugin.SelectionNone},
		// 以下都该被丢：
		{ID: "feed-action", Surface: plugin.SurfaceFeedEdit, Action: "open", Label: "无 Page/Panel 的动作"},
		{ID: "folder-action", Surface: plugin.SurfaceFolderEdit, Action: "open", Label: "folder.edit 不接受纯动作"},
		{ID: "folder-page", Surface: plugin.SurfaceFolderEdit, Page: "folder.html", Label: "folder.edit 不接受 Page"},
		{ID: "folder-panel-page", Surface: plugin.SurfaceFolderEdit, Action: "folderPanel", Panel: true, Page: "folder.html"},
		{ID: "folder-panel-no-action", Surface: plugin.SurfaceFolderEdit, Panel: true, Selection: plugin.SelectionNone},
	}}))
	surfaces := r.AllContributions()
	require.Len(t, surfaces[plugin.SurfaceFeedEdit], 1)
	require.Equal(t, "feed-panel", surfaces[plugin.SurfaceFeedEdit][0].ID)
	require.True(t, surfaces[plugin.SurfaceFeedEdit][0].Panel)
	require.Equal(t, plugin.SelectionSingle, surfaces[plugin.SurfaceFeedEdit][0].Selection)
	require.Len(t, surfaces[plugin.SurfaceFolderEdit], 1)
	require.Equal(t, "folder-panel", surfaces[plugin.SurfaceFolderEdit][0].ID)
	require.True(t, surfaces[plugin.SurfaceFolderEdit][0].Panel)
	require.Equal(t, plugin.SelectionNone, surfaces[plugin.SurfaceFolderEdit][0].Selection)
}

// TestRegistry_Contributions_FeedEditSurface feed.edit 是订阅编辑弹窗的富面板挂点：
// 只接受带 Page（且安全相对路径、声明 ui:custom）的贡献；不带 Page 的动作类贡献丢弃并留 warn。
func TestRegistry_Contributions_FeedEditSurface(t *testing.T) {
	r := plugin.NewRegistry()
	require.NoError(t, r.Register(panelPlugin{id: "feed-edit-demo", items: []plugin.Contribution{
		{ID: "panel", Surface: plugin.SurfaceFeedEdit, Page: "feed.html", Label: "编辑面板"},
		{ID: "declarative", Surface: plugin.SurfaceFeedEdit, Action: "feedPanel", Panel: true, Selection: plugin.SelectionSingle},
		// 以下都该被丢：
		{ID: "action", Surface: plugin.SurfaceFeedEdit, Action: "open", Label: "不带 Page 的动作"},
		{ID: "traversal", Surface: plugin.SurfaceFeedEdit, Page: "../secret.html", Label: "穿越"},
		{ID: "absolute", Surface: plugin.SurfaceFeedEdit, Page: "/etc/passwd", Label: "绝对路径"},
		{ID: "scheme", Surface: plugin.SurfaceFeedEdit, Page: "https://evil.example/x.html", Label: "带协议"},
		{ID: "encoded", Surface: plugin.SurfaceFeedEdit, Page: "%2e%2e/escape.html", Label: "编码穿越"},
	}}))
	// 没声明 ui:custom：带 Page 也丢。
	require.NoError(t, r.Register(contributionPlugin{id: "feed-edit-no-custom", items: []plugin.Contribution{
		{ID: "no-custom", Surface: plugin.SurfaceFeedEdit, Page: "x.html", Label: "没权限"},
	}}))

	surfaces := r.AllContributions()
	kept := surfaces[plugin.SurfaceFeedEdit]
	require.Len(t, kept, 2, "带安全 Page 且声明 ui:custom 的沙箱面板与 Panel 声明式面板保留")
	require.Equal(t, "panel", kept[0].ID)
	require.Equal(t, "feed.html", kept[0].Page)
	require.NotEmpty(t, kept[0].Plugin, "归属插件必须由宿主注入")
	require.Equal(t, plugin.PermissionUICustom, kept[0].Permissions[0])
	require.Equal(t, "declarative", kept[1].ID)
	require.True(t, kept[1].Panel)
	require.Equal(t, "feedPanel", kept[1].Action)
}

// TestRegistry_Contributions_NewSidebarSurfaces 新增的三个挂点（add-feed.source /
// reader.sidebar / entry.detail.sidebar）：动作类贡献保留；带 Page 的沙箱面板在声明
// ui:custom 时保留，没声明 ui:custom 的 Page 项丢弃（动作类不受影响）。
func TestRegistry_Contributions_NewSidebarSurfaces(t *testing.T) {
	r := plugin.NewRegistry()
	require.NoError(t, r.Register(panelPlugin{id: "new-panel", items: []plugin.Contribution{
		{ID: "source-page", Surface: plugin.SurfaceAddFeedSource, Page: "source.html", Label: "来源面板"},
		{ID: "reader-page", Surface: plugin.SurfaceReaderSidebar, Page: "reader.html", Label: "阅读器侧栏"},
		{ID: "detail-page", Surface: plugin.SurfaceEntryDetailSidebar, Page: "detail.html", Label: "详情侧栏"},
		{ID: "source-action", Surface: plugin.SurfaceAddFeedSource, Action: "openSource", Label: "从插件添加"},
		{ID: "reader-action", Surface: plugin.SurfaceReaderSidebar, Action: "openReader", Label: "阅读器动作"},
		{ID: "detail-action", Surface: plugin.SurfaceEntryDetailSidebar, Action: "openDetail", Label: "详情动作"},
	}}))
	// 没声明 ui:custom：三个挂点上带 Page 的贡献都丢，动作类保留。
	require.NoError(t, r.Register(contributionPlugin{id: "new-no-custom", items: []plugin.Contribution{
		{ID: "nc-source", Surface: plugin.SurfaceAddFeedSource, Page: "x.html", Label: "没权限"},
		{ID: "nc-reader", Surface: plugin.SurfaceReaderSidebar, Page: "x.html", Label: "没权限"},
		{ID: "nc-detail", Surface: plugin.SurfaceEntryDetailSidebar, Page: "x.html", Label: "没权限"},
	}}))

	surfaces := r.AllContributions()
	require.Len(t, surfaces[plugin.SurfaceAddFeedSource], 2)
	require.Len(t, surfaces[plugin.SurfaceReaderSidebar], 2)
	require.Len(t, surfaces[plugin.SurfaceEntryDetailSidebar], 2)
}

// TestRegistry_Contributions_PanelNeedsUICustom 带 Page 但没声明 ui:custom 一律丢。
func TestRegistry_Contributions_PanelNeedsUICustom(t *testing.T) {
	r := plugin.NewRegistry()
	require.NoError(t, r.Register(contributionPlugin{id: "no-custom", items: []plugin.Contribution{
		{ID: "settings", Surface: plugin.SurfaceSettingsSection, Page: "settings/index.html", Label: "设置"},
	}}))
	require.Empty(t, r.AllContributions()[plugin.SurfaceSettingsSection])
}

// paddedPanelPlugin 声明带前后空白的权限词（manifest 手写常见），用来验宿主注入的是规范词。
type paddedPanelPlugin struct {
	id    string
	items []plugin.Contribution
}

func (p paddedPanelPlugin) Meta() plugin.Meta {
	return plugin.Meta{ID: p.id, Name: p.id, Builtin: true, Permissions: []string{
		" " + plugin.PermissionUICustom + " ",
		" " + plugin.PermissionNetwork + "\t",
		plugin.PermissionNetwork,
		"  ",
	}}
}
func (p paddedPanelPlugin) Actions() []plugin.Action                   { return nil }
func (p paddedPanelPlugin) SettingsSections() []plugin.SettingsSection { return nil }
func (p paddedPanelPlugin) EntryProcessors() []plugin.EntryProcessor   { return nil }
func (p paddedPanelPlugin) FetchClassifiers() []plugin.FetchClassifier { return nil }
func (p paddedPanelPlugin) Contributions() []plugin.Contribution       { return p.items }

// TestRegistry_Contributions_空白权限词规范化 manifest 权限词带前后空白时：带 Page 的沙箱面板仍被认到
// （" ui:custom "），注入给 bridge 的 Permissions 是裁空白 + 去重 + 丢空串的规范词。
//
// 修复前：DeclaresPermission 精确比对 ⇒ 面板被 sanitizeContributions 整条丢弃；
// 按钮类贡献即使留下，注入的也是带空白的原样词（bridge 用 new Set(permissions) 精确匹配）。
func TestRegistry_Contributions_空白权限词规范化(t *testing.T) {
	want := []string{plugin.PermissionUICustom, plugin.PermissionNetwork}
	r := plugin.NewRegistry()
	require.NoError(t, r.Register(paddedPanelPlugin{id: "padded-demo", items: []plugin.Contribution{
		{ID: "settings", Surface: plugin.SurfaceSettingsSection, Page: "settings/index.html", Label: "设置"},
		{ID: "open", Surface: plugin.SurfaceEntryContextMenu, Action: "open", Label: "打开"},
	}}))

	surfaces := r.AllContributions()
	panel := surfaces[plugin.SurfaceSettingsSection]
	require.Len(t, panel, 1, "带空白的 \" ui:custom \" 必须被宿主认到（修复前整条面板被丢）")
	require.Equal(t, want, panel[0].Permissions, "注入给 bridge 的必须是规范词")

	button := surfaces[plugin.SurfaceEntryContextMenu]
	require.Len(t, button, 1)
	require.Equal(t, want, button[0].Permissions, "按钮类贡献同样注入规范词")

	// 单插件取用走同一条口径。
	single := r.PluginContributions("padded-demo")
	require.Len(t, single, 2)
	for _, item := range single {
		require.Equal(t, want, item.Permissions, "PluginContributions 也必须是规范词：%s", item.ID)
	}
}
