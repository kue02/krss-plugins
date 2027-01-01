package conformance_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/kue02/krss/sdk/plugin"
	"github.com/kue02/krss/sdk/plugin/conformance"
	"github.com/stretchr/testify/require"
)

// fixture 一个合规插件的最小实现：两个动作（都实现 Invoker）+ 一个可选能力。
type fixture struct {
	meta    plugin.Meta
	actions []plugin.Action
	capKey  string
	capErr  error
}

func (p *fixture) Meta() plugin.Meta                          { return p.meta }
func (p *fixture) Actions() []plugin.Action                   { return p.actions }
func (p *fixture) SettingsSections() []plugin.SettingsSection { return nil }
func (p *fixture) EntryProcessors() []plugin.EntryProcessor   { return nil }
func (p *fixture) FetchClassifiers() []plugin.FetchClassifier { return nil }

func (p *fixture) RegisterCapabilities(_ context.Context, reg *plugin.CapabilityRegistrar) error {
	if p.capKey != "" {
		if err := reg.Register(p.capKey, func(context.Context, plugin.CapabilityRequest) (plugin.CapabilityResult, error) {
			return plugin.CapabilityResult{}, nil
		}); err != nil {
			return err
		}
	}
	return p.capErr
}

type fixtureAction struct{ id string }

func (a fixtureAction) ID() string             { return a.id }
func (a fixtureAction) Label() string          { return a.id }
func (a fixtureAction) Fields() []plugin.Field { return nil }
func (a fixtureAction) Execute(context.Context, plugin.ActionRequest) error {
	return nil
}
func (a fixtureAction) Invoke(context.Context, plugin.InvokeRequest) (plugin.InvokeResult, error) {
	return plugin.InvokeResult{Kind: plugin.ResultKindToast, Message: "ok"}, nil
}

func goodFixture() *fixture {
	return &fixture{
		meta: plugin.Meta{
			ID:          "fixture",
			Name:        "Fixture",
			Version:     "0.0.1",
			Transport:   plugin.TransportHTTP,
			Permissions: []string{plugin.PermissionFeedsRead, plugin.PermissionNetwork},
			Network:     &plugin.NetworkConfig{Hosts: []string{"example.com"}},
		},
		actions: []plugin.Action{fixtureAction{"check"}, fixtureAction{"open"}},
	}
}

func goodAreas() []plugin.AreaContribution {
	return []plugin.AreaContribution{
		{
			ID:                 "health",
			Area:               plugin.AreaSettingsGeneral,
			Title:              plugin.T("title"),
			Description:        plugin.T("description"),
			Icon:               "gauge",
			Order:              10,
			RequirePermissions: []string{plugin.PermissionFeedsRead},
			Query: &plugin.DataSource{
				Action:      "check",
				Auto:        boolPtr(true),
				Placeholder: plugin.T("search.placeholder"),
				Item:        plugin.ItemSpec{Component: plugin.ComponentListItem},
				Actions:     []plugin.RowAction{{ID: "open", Label: plugin.T("row.open"), Icon: "info"}},
				States: plugin.DataStates{
					Empty: &plugin.StateSpec{Title: plugin.T("state.empty.title"), Icon: "inbox"},
				},
			},
		},
		{
			ID:                 "entry-menu",
			Area:               plugin.AreaEntryContextMenu,
			Title:              plugin.Plain("打开"),
			Icon:               "info",
			RequirePermissions: []string{plugin.PermissionFeedsRead},
			Modal: &plugin.ModalSpec{
				Title: plugin.T("modal.title"),
				Size:  "md",
				Body: []plugin.ComponentNode{
					{Type: plugin.ComponentAlert, Props: map[string]any{"tone": "info", "title": plugin.T("modal.hint")}},
					{Type: plugin.ComponentList, Children: []plugin.ComponentNode{
						{Type: plugin.ComponentListItem, Props: map[string]any{"title": "一行"}},
					}},
				},
			},
			Selection: plugin.SelectionSingle,
		},
	}
}

func goodI18n() map[string]map[string]string {
	zh := map[string]string{
		"title": "健康检查", "description": "说明", "search.placeholder": "筛选",
		"row.open": "打开", "state.empty.title": "没有", "modal.title": "详情", "modal.hint": "提示",
	}
	en := map[string]string{
		"title": "Health", "description": "Desc", "search.placeholder": "Filter",
		"row.open": "Open", "state.empty.title": "None", "modal.title": "Details", "modal.hint": "Hint",
	}
	return map[string]map[string]string{"zh": zh, "en": en}
}

func boolPtr(value bool) *bool { return &value }

// confTaskHandler 契约测试用的任务处理器。
type confTaskHandler struct {
	id       string
	schedule *plugin.TaskSchedule
}

func (h *confTaskHandler) HandlerID() string { return h.id }

func (h *confTaskHandler) TaskSchedule() *plugin.TaskSchedule { return h.schedule }

func (h *confTaskHandler) Run(_ context.Context, _ plugin.TaskRequest) (plugin.TaskResult, error) {
	return plugin.TaskResult{}, nil
}

type confTaskFixture struct {
	*fixture
	handlers []plugin.TaskHandler
}

func (p *confTaskFixture) TaskHandlers() []plugin.TaskHandler { return p.handlers }

func TestRun_周期任务间隔过短要报(t *testing.T) {
	p := &confTaskFixture{
		fixture: goodFixture(),
		handlers: []plugin.TaskHandler{
			&confTaskHandler{id: "cron", schedule: &plugin.TaskSchedule{IntervalSeconds: 30}},
		},
	}
	report := conformance.Run(context.Background(), p, conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
	require.False(t, report.OK())
	require.Contains(t, report.Error(), "周期间隔")
}

func TestRun_周期任务间隔达标通过(t *testing.T) {
	p := &confTaskFixture{
		fixture: goodFixture(),
		handlers: []plugin.TaskHandler{
			&confTaskHandler{id: "cron", schedule: &plugin.TaskSchedule{IntervalSeconds: 60, RunOnStart: true}},
		},
	}
	report := conformance.Run(context.Background(), p, conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
	require.True(t, report.OK(), "%s", report.Error())
}

// TestPermissionTable_词与说明一一对应 权限词表的单一出处（sdk/plugin/permissions.go）：
// 每个词都必须有非空中英说明，说明表的键集合必须与 PermissionWords() 完全一致 ——
// 防止以后加词只加常量、漏了人话说明（多词 / 缺说明 / 空串都失败）。
func TestPermissionTable_词与说明一一对应(t *testing.T) {
	words := plugin.PermissionWords()
	require.Len(t, words, 36, "词表数量与既有契约一致；新增词需同步补中英说明")

	zh := plugin.PermissionDescriptions("zh")
	en := plugin.PermissionDescriptions("en")

	require.Equal(t, len(words), len(zh), "说明表键集合必须覆盖全部词")
	require.Equal(t, len(words), len(en), "说明表键集合必须覆盖全部词")

	for _, word := range words {
		require.True(t, plugin.IsValidPermission(word), "词表里的词必须通过 IsValidPermission")
		require.NotEmpty(t, zh[word], "%s 缺中文说明", word)
		require.NotEmpty(t, en[word], "%s 缺英文说明", word)

		text := plugin.PermissionDescription(word)
		require.Equal(t, zh[word], text.Zh)
		require.Equal(t, en[word], text.En)
		require.NotEmpty(t, text.Zh, "%s PermissionText 中文为空", word)
		require.NotEmpty(t, text.En, "%s PermissionText 英文为空", word)
	}

	// 内部词 settings 与自造词都不在词表内。
	require.False(t, plugin.IsValidPermission(plugin.PermissionSettings))
	require.False(t, plugin.IsValidPermission("comments.read"))
}

func TestRun_合规插件全过(t *testing.T) {
	report := conformance.Run(context.Background(), goodFixture(), conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
	require.True(t, report.OK(), "%s", report.Error())
	require.Positive(t, report.Checks)
	require.Empty(t, report.Error())
}

func TestRun_内置轨从实例上读贡献(t *testing.T) {
	report := conformance.Run(context.Background(), goodFixture(), conformance.Options{})
	require.True(t, report.OK(), "%s", report.Error())
}

func TestRun_声明过的能力词可以登记(t *testing.T) {
	p := goodFixture()
	p.meta.Permissions = append(p.meta.Permissions, plugin.PermissionThemeWrite)
	p.capKey = plugin.PermissionThemeWrite
	report := conformance.Run(context.Background(), p, conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
	require.True(t, report.OK(), "%s", report.Error())
}

func TestRun_syncSource能力词与权限词同名可登记(t *testing.T) {
	p := goodFixture()
	p.meta.Permissions = append(p.meta.Permissions, plugin.PermissionSyncSource)
	p.capKey = plugin.CapabilityKeySyncSource
	report := conformance.Run(context.Background(), p, conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
	require.True(t, report.OK(), "%s", report.Error())
	require.Equal(t, "sync.source", plugin.CapabilityKeySyncSource)
	require.True(t, plugin.IsValidPermission(plugin.PermissionSyncSource))
	require.NotEmpty(t, plugin.PermissionDescription(plugin.PermissionSyncSource).Zh)
	require.NotEmpty(t, plugin.PermissionDescription(plugin.PermissionSyncSource).En)
}

func TestRun_登记syncSource能力但未声明权限失败(t *testing.T) {
	p := goodFixture()
	p.capKey = plugin.CapabilityKeySyncSource
	report := conformance.Run(context.Background(), p, conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
	require.False(t, report.OK())
	require.Contains(t, report.Error(), "Meta.Permissions 没声明")
}

func TestRun_登记了没声明的能力词要报(t *testing.T) {
	p := goodFixture()
	p.capKey = plugin.PermissionThemeWrite
	report := conformance.Run(context.Background(), p, conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
	require.False(t, report.OK())
	require.Contains(t, report.Error(), "没声明")
}

func TestRun_不合规逐条报出(t *testing.T) {
	bad := goodFixture()
	bad.meta.ID = "不合法 id"
	bad.meta.Permissions = append(bad.meta.Permissions, "entries:everything")
	bad.meta.Network = nil
	bad.capKey = "comments.read"

	areas := goodAreas()
	areas[0].Query.Actions[0].ID = "nope"                                           // 引用不存在的动作
	areas[1].Modal.Body[1].Children[0].Props = map[string]any{"title": "<b>粗体</b>"} // 传 HTML

	dict := goodI18n()
	delete(dict["en"], "state.empty.title")
	dict["zh"]["extra"] = "只有中文"

	report := conformance.Run(context.Background(), bad, conformance.Options{Areas: areas, I18n: dict})
	require.False(t, report.OK())
	joined := report.Error()
	for _, want := range []string{
		"Meta.ID", "entries:everything", "network.hosts", "comments.read",
		"不存在的动作", "HTML", "state.empty.title", "extra",
	} {
		require.Contains(t, joined, want)
	}
}

func TestRun_贡献被宿主归一丢弃时失败(t *testing.T) {
	areas := goodAreas()
	areas[0].Area = plugin.Area("settings.unknown")
	report := conformance.Run(context.Background(), goodFixture(), conformance.Options{Areas: areas, I18n: goodI18n()})
	require.False(t, report.OK())
	require.Contains(t, report.Error(), "unsupported area")
}

func TestRun_旧轨area的丢弃原因不为空(t *testing.T) {
	areas := goodAreas()
	areas[0].Area = plugin.AreaViews
	report := conformance.Run(context.Background(), goodFixture(), conformance.Options{Areas: areas, I18n: goodI18n()})
	require.False(t, report.OK())
	require.Contains(t, report.Error(), "area views is rendered by the legacy track")
	require.NotContains(t, report.Error(), "会被宿主丢弃：\n")
}

func TestRun_空id的丢弃原因不为空(t *testing.T) {
	areas := goodAreas()
	areas[0].ID = "   "
	report := conformance.Run(context.Background(), goodFixture(), conformance.Options{Areas: areas, I18n: goodI18n()})
	require.False(t, report.OK())
	require.Contains(t, report.Error(), "empty id")
}

func TestRun_能力登记失败时仍逐条报出(t *testing.T) {
	p := goodFixture()
	p.capKey = "comments.read"    // 登记了一个不属于本插件命名空间的自定义 key
	p.capErr = errors.New("boom") // 然后登记过程整体失败
	report := conformance.Run(context.Background(), p, conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
	require.False(t, report.OK())
	require.Contains(t, report.Error(), "注册能力失败")
	require.Contains(t, report.Error(), `不属于本插件命名空间 "fixture"`)
}

func TestRun_省略requirePermissions的入口要报(t *testing.T) {
	areas := goodAreas()
	areas[1].RequirePermissions = nil
	report := conformance.Run(context.Background(), goodFixture(), conformance.Options{Areas: areas, I18n: goodI18n()})
	require.False(t, report.OK())
	require.Contains(t, report.Error(), `area 贡献 "entry-menu" 没声明 requirePermissions`)
	require.Contains(t, report.Error(), "声明即申请、授权才放行")
}

func TestRun_行内动作的requirePermissions可以省略(t *testing.T) {
	areas := goodAreas()
	areas[0].Query.Actions[0].RequirePermissions = nil
	report := conformance.Run(context.Background(), goodFixture(), conformance.Options{Areas: areas, I18n: goodI18n()})
	require.True(t, report.OK(), "%s", report.Error())
}

// Text 的 JSON 形状：纯字符串 ↔ {"$t":"key"}，契约测试靠它识别引用的文案键。
func TestText_序列化形状(t *testing.T) {
	raw, err := json.Marshal(plugin.T("title"))
	require.NoError(t, err)
	require.JSONEq(t, `{"$t":"title"}`, string(raw))

	raw, err = json.Marshal(plugin.Plain("标题"))
	require.NoError(t, err)
	require.JSONEq(t, `"标题"`, string(raw))

	var text plugin.Text
	require.NoError(t, json.Unmarshal([]byte(`{"$t":"k"}`), &text))
	require.Equal(t, "k", text.Key)
	require.NoError(t, json.Unmarshal([]byte(`"literal"`), &text))
	require.Equal(t, "literal", text.Literal)
}

// shellAreas 一条「入口变体 + 模态框外壳 + query」的贡献（K1 的统一形状）。
func shellAreas() []plugin.AreaContribution {
	return []plugin.AreaContribution{{
		ID:                 "shell",
		Area:               plugin.AreaSettingsAppearance,
		Variant:            "entry",
		Title:              plugin.T("title"),
		Icon:               "store",
		Order:              900,
		RequirePermissions: []string{plugin.PermissionNetwork, plugin.PermissionThemeWrite},
		Modal: &plugin.ModalSpec{
			Title:       plugin.T("modal.title"),
			Description: plugin.T("modal.desc"),
			Icon:        "store",
			Size:        "lg",
			Container:   "radix",
		},
		Query: &plugin.DataSource{
			Action: "check",
			Auto:   boolPtr(false),
			Search: &plugin.SearchSpec{Button: plugin.T("search.button"), SubmitOnEnter: boolPtr(true)},
			Item:   plugin.ItemSpec{Component: plugin.ComponentListItem, Props: map[string]any{"variant": "card", "avatarText": true}},
			RowState: &plugin.RowState{
				Effect:  "theme.write",
				KeyProp: "extensionId",
			},
			Actions: []plugin.RowAction{{
				ID:                 "open",
				Label:              plugin.T("row.open"),
				Icon:               "download",
				Style:              "secondary",
				RequirePermissions: []string{plugin.PermissionNetwork, plugin.PermissionThemeWrite},
				States: &plugin.RowActionStates{
					Pending: &plugin.RowActionState{Label: plugin.T("row.pending"), Icon: "loader2"},
					Done:    &plugin.RowActionState{Label: plugin.T("row.done"), Icon: "check", Disabled: boolPtr(true)},
				},
			}},
			States: plugin.DataStates{
				Idle:  &plugin.StateSpec{Title: plugin.T("state.idle"), Icon: "search", Variant: "dashed"},
				Empty: &plugin.StateSpec{Title: plugin.T("state.empty"), Icon: "store"},
				Error: &plugin.StateSpec{Title: plugin.T("state.error"), Icon: "triangle-alert"},
			},
			Footer:             &plugin.DataFooter{Note: plugin.T("footer.note"), Close: plugin.T("footer.close")},
			KeepResultsOnError: boolPtr(true),
		},
	}}
}

func shellI18n() map[string]map[string]string {
	return map[string]map[string]string{
		"zh": {
			"title": "入口", "modal.title": "面板", "modal.desc": "说明", "search.button": "搜索",
			"row.open": "导入", "row.pending": "导入中", "row.done": "已导入",
			"state.idle": "输入关键词", "state.empty": "没有结果", "state.error": "出错了",
			"footer.note": "备注", "footer.close": "关闭",
		},
		"en": {
			"title": "Entry", "modal.title": "Panel", "modal.desc": "Desc", "search.button": "Search",
			"row.open": "Import", "row.pending": "Importing", "row.done": "Imported",
			"state.idle": "Type a keyword", "state.empty": "No results", "state.error": "Failed",
			"footer.note": "Note", "footer.close": "Close",
		},
	}
}

// TestRun_modal外壳与query共存合规 统一形状：modal 只当 query 模态框的外壳（body 为空）也要过合规。
func TestRun_modal外壳与query共存合规(t *testing.T) {
	p := goodFixture()
	p.meta.Permissions = append(p.meta.Permissions, plugin.PermissionThemeWrite)
	report := conformance.Run(context.Background(), p, conformance.Options{Areas: shellAreas(), I18n: shellI18n()})
	require.True(t, report.OK(), "%s", report.Error())
}

// TestRun_新字段里引用的文案键缺失要报 新 knob（footer / search / 过渡态）里的 $t 同样要在每个语言里都有。
func TestRun_新字段里引用的文案键缺失要报(t *testing.T) {
	dict := shellI18n()
	delete(dict["en"], "footer.note")
	delete(dict["zh"], "row.done")
	report := conformance.Run(context.Background(), goodFixture(), conformance.Options{Areas: shellAreas(), I18n: dict})
	require.False(t, report.OK())
	require.Contains(t, report.Error(), "footer.note")
	require.Contains(t, report.Error(), "row.done")
}

// TestRun_modal没有body也没有query要报 只剩一个空壳 modal（既没有 body 也没有 query）不合规。
func TestRun_modal没有body也没有query要报(t *testing.T) {
	areas := shellAreas()
	areas[0].Query = nil
	report := conformance.Run(context.Background(), goodFixture(), conformance.Options{Areas: areas, I18n: shellI18n()})
	require.False(t, report.OK())
	require.Contains(t, report.Error(), "modal without body")
}

// TestRun_带空白的能力key与声明词按裁后词判 宿主 capabilityPermission 先裁空白再认能力 key，
// 契约自检同一口径：登记带空白的能力 key、Meta.Permissions 声明带空白的同一个词 ⇒ 合规。
func TestRun_带空白的能力key与声明词按裁后词判(t *testing.T) {
	p := goodFixture()
	padded := "  " + plugin.PermissionThemeWrite + "\t"
	p.meta.Permissions = append(p.meta.Permissions, padded)
	p.capKey = padded
	report := conformance.Run(context.Background(), p, conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
	require.True(t, report.OK(), "%s", report.Error())
}

// TestRun_带空白的声明词与requirePermissions按裁后词判 宿主 area 归一与 areaPermitted 都先裁空白：
// 声明词与 requirePermissions 两侧带空白 ⇒ 合规。
func TestRun_带空白的声明词与requirePermissions按裁后词判(t *testing.T) {
	p := goodFixture()
	p.meta.Permissions = []string{"  " + plugin.PermissionFeedsRead + "\t", plugin.PermissionNetwork}
	areas := goodAreas()
	areas[0].RequirePermissions = []string{" " + plugin.PermissionFeedsRead + " "}
	areas[0].Query.Actions[0].RequirePermissions = []string{"\t" + plugin.PermissionFeedsRead + "  "}
	report := conformance.Run(context.Background(), p, conformance.Options{Areas: areas, I18n: goodI18n()})
	require.True(t, report.OK(), "%s", report.Error())
}

// TestRun_裁空白不放宽 裁完是空串 / 自造词 / 含非法字符 / 裁后没声明的，契约自检照旧报。
func TestRun_裁空白不放宽(t *testing.T) {
	t.Run("能力key裁完是空串", func(t *testing.T) {
		p := goodFixture()
		p.capKey = "  \t "
		report := conformance.Run(context.Background(), p, conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
		require.False(t, report.OK())
		require.Contains(t, report.Error(), "登记了一个空的能力 key")
	})

	t.Run("能力key裁完是自造词", func(t *testing.T) {
		p := goodFixture()
		p.meta.Permissions = append(p.meta.Permissions, "  comments.read ")
		p.capKey = "  comments.read "
		report := conformance.Run(context.Background(), p, conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
		require.False(t, report.OK())
		require.Contains(t, report.Error(), "不是宿主能力词")
		// 形如 <a>.<b> 的自造词按自定义 key 判定：不属于本插件命名空间。
		require.Contains(t, report.Error(), `不属于本插件命名空间 "fixture"`)
	})

	t.Run("能力key裁完含非法字符", func(t *testing.T) {
		p := goodFixture()
		p.meta.Permissions = append(p.meta.Permissions, " theme.write! ")
		p.capKey = " theme.write! "
		report := conformance.Run(context.Background(), p, conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
		require.False(t, report.OK())
		require.Contains(t, report.Error(), "不是宿主能力词")
		require.Contains(t, report.Error(), `能力 key " theme.write! " 宿主不认识`)
	})

	t.Run("能力key裁后没在Meta声明", func(t *testing.T) {
		p := goodFixture()
		p.capKey = "  " + plugin.PermissionThemeWrite + "\t"
		report := conformance.Run(context.Background(), p, conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
		require.False(t, report.OK())
		require.Contains(t, report.Error(), "但 Meta.Permissions 没声明它")
	})

	t.Run("声明词裁完是空串", func(t *testing.T) {
		p := goodFixture()
		p.meta.Permissions = append(p.meta.Permissions, "   ")
		report := conformance.Run(context.Background(), p, conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
		require.False(t, report.OK())
		require.Contains(t, report.Error(), "不是宿主能力词")
	})

	t.Run("area要求裁后没在Meta声明", func(t *testing.T) {
		areas := goodAreas()
		areas[0].RequirePermissions = []string{" " + plugin.PermissionThemeWrite + " "}
		report := conformance.Run(context.Background(), goodFixture(), conformance.Options{Areas: areas, I18n: goodI18n()})
		require.False(t, report.OK())
		require.Contains(t, report.Error(), "但 Meta.Permissions 没声明它")
	})

	t.Run("行内动作要求裁后没在Meta声明", func(t *testing.T) {
		areas := goodAreas()
		areas[0].Query.Actions[0].RequirePermissions = []string{" " + plugin.PermissionThemeWrite + " "}
		report := conformance.Run(context.Background(), goodFixture(), conformance.Options{Areas: areas, I18n: goodI18n()})
		require.False(t, report.OK())
		require.Contains(t, report.Error(), "但它不是该插件声明的能力词")
	})

	t.Run("area要求裁完是自造词", func(t *testing.T) {
		areas := goodAreas()
		areas[0].RequirePermissions = []string{" comments.read "}
		report := conformance.Run(context.Background(), goodFixture(), conformance.Options{Areas: areas, I18n: goodI18n()})
		require.False(t, report.OK())
		require.Contains(t, report.Error(), "会被宿主丢弃")
	})
}

// TestRun_带空白的network声明按裁后词判 宿主按裁过的词认 network（DeclaresPermission / 授权链路），
// 契约自检同一口径：声明 " network " 却没有任何可代抓域名 ⇒ 照旧报。
//
// 修复前 checkNetwork 拿原样的词去比 ⇒ 认不到声明 ⇒ 整条检查被跳过（假绿）。
func TestRun_带空白的network声明按裁后词判(t *testing.T) {
	p := goodFixture()
	p.meta.Permissions = []string{plugin.PermissionFeedsRead, "  " + plugin.PermissionNetwork + "\t"}
	p.meta.Network = nil

	report := conformance.Run(context.Background(), p, conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
	require.False(t, report.OK(), "声明了带空白的 network 却没声明域名，必须报（修复前静默放过）")
	require.Contains(t, report.Error(), "network.hosts")

	// 对照组：补上域名就合规（裁空白不放宽、也不误报）。
	p.meta.Network = &plugin.NetworkConfig{Hosts: []string{"example.com"}}
	report = conformance.Run(context.Background(), p, conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
	require.True(t, report.OK(), "%s", report.Error())
}

// TestRun_图标写法不合法要报 外链 / 穿越路径图标直接判不合规。
func TestRun_图标写法不合法要报(t *testing.T) {
	areas := goodAreas()
	areas[0].Icon = "https://x/y.svg"
	report := conformance.Run(context.Background(), goodFixture(), conformance.Options{Areas: areas, I18n: goodI18n()})
	require.False(t, report.OK())
	require.Contains(t, report.Error(), "图标")

	areas[0].Icon = "../a.svg"
	report = conformance.Run(context.Background(), goodFixture(), conformance.Options{Areas: areas, I18n: goodI18n()})
	require.False(t, report.OK())
	require.Contains(t, report.Error(), "图标")
}

// TestRun_refresh未知目标要报 refresh 名单外的取值契约测试直接报错。
func TestRun_refresh未知目标要报(t *testing.T) {
	areas := goodAreas()
	areas[0].Refresh = []string{"comments"}
	report := conformance.Run(context.Background(), goodFixture(), conformance.Options{Areas: areas, I18n: goodI18n()})
	require.False(t, report.OK())
	require.Contains(t, report.Error(), "refresh")
}

// TestRun_包内图标资产文件存在性 给了 PluginDir 时校验文件存在；缺失 / 越界要报。
func TestRun_包内图标资产文件存在性(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "icons"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "icons/logo.svg"), []byte("<svg xmlns=\"http://www.w3.org/2000/svg\"/>"), 0o644))

	areas := goodAreas()
	areas[0].Icon = "icons/logo.svg"
	report := conformance.Run(context.Background(), goodFixture(), conformance.Options{Areas: areas, I18n: goodI18n(), PluginDir: dir})
	require.True(t, report.OK(), "%s", report.Error())

	// 声明了包内资产但文件缺失：报缺失。
	areas[0].Icon = "icons/missing.svg"
	report = conformance.Run(context.Background(), goodFixture(), conformance.Options{Areas: areas, I18n: goodI18n(), PluginDir: dir})
	require.False(t, report.OK())
	require.Contains(t, report.Error(), "缺失")

	// 穿越路径即使给了 PluginDir 也报写法不合法。
	areas[0].Icon = "icons/../../etc/passwd.svg"
	report = conformance.Run(context.Background(), goodFixture(), conformance.Options{Areas: areas, I18n: goodI18n(), PluginDir: dir})
	require.False(t, report.OK())
	require.Contains(t, report.Error(), "图标")
}
