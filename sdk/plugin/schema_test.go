package plugin_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/plugin"
)

// TestSchemaActionsToContributions_MapsFields 校验 schema.groups[].actions[] → settings.section
// Contribution 的核心归一：Surface / Action / ID / Selection / RequirePermissions / Confirm 全部对位。
func TestSchemaActionsToContributions_MapsFields(t *testing.T) {
	groups := []plugin.SchemaGroup{
		{
			ID: "account",
			Actions: []plugin.SchemaAction{
				{
					ID:          "login",
					Label:       "登录",
					Icon:        "log-in",
					Permissions: []string{"feeds:write"},
					Confirm:     &plugin.SchemaConfirm{Title: "确认登录", Body: "会打开浏览器", Danger: false},
					Fields: []plugin.Field{
						{Key: "cookie", Label: "Cookie", Type: "password", Required: true},
					},
				},
			},
		},
	}

	got := plugin.SchemaActionsToContributions("bilibili", groups)
	require.Len(t, got, 1)
	c := got[0]
	require.Equal(t, "bilibili", c.Plugin)
	require.Equal(t, "settings.account.login", c.ID)
	require.Equal(t, plugin.SurfaceSettingsSection, c.Surface)
	require.Equal(t, plugin.SelectionNone, c.Selection)
	require.Equal(t, "login", c.Action)
	require.Equal(t, "登录", c.Label)
	require.Equal(t, "log-in", c.Icon)
	require.Equal(t, []string{"feeds:write"}, c.RequirePermissions)
	require.Equal(t, "确认登录", c.Confirm)
	require.Len(t, c.Fields, 1)
	require.Equal(t, "cookie", c.Fields[0].Key)
}

// TestSchemaActionsToContributions_DedupesAndSkipsEmpty 动作 id 空或重复时只留第一条；
// 空 id 直接丢弃（否则前端挂点会错配）。
func TestSchemaActionsToContributions_DedupesAndSkipsEmpty(t *testing.T) {
	groups := []plugin.SchemaGroup{
		{
			ID: "g1",
			Actions: []plugin.SchemaAction{
				{ID: "", Label: "无 id"},
				{ID: "dup", Label: "第一条"},
				{ID: "dup", Label: "第二条"},
				{ID: "ok", Label: "正常"},
			},
		},
	}

	got := plugin.SchemaActionsToContributions("p", groups)
	require.Len(t, got, 2)
	require.Equal(t, "dup", got[0].Action)
	require.Equal(t, "第一条", got[0].Label, "重复 id 只保留第一条")
	require.Equal(t, "ok", got[1].Action)
}

// TestSchemaActionsToContributions_PermissionNormalize 权限去空、去重、保序。
func TestSchemaActionsToContributions_PermissionNormalize(t *testing.T) {
	groups := []plugin.SchemaGroup{
		{
			ID: "g",
			Actions: []plugin.SchemaAction{
				{ID: "a", Permissions: []string{" feeds:write ", "", "feeds:write", "network"}},
				{ID: "b", Permissions: nil},
			},
		},
	}

	got := plugin.SchemaActionsToContributions("p", groups)
	require.Equal(t, []string{"feeds:write", "network"}, got[0].RequirePermissions)
	require.Nil(t, got[1].RequirePermissions, "空权限不落成空切片")
}

// TestContribution_RequirePermissionsJSON 动作级权限用 requirePermissions 标签，空则省略。
func TestContribution_RequirePermissionsJSON(t *testing.T) {
	withPerm, err := json.Marshal(plugin.Contribution{
		ID: "settings.g.a", Surface: plugin.SurfaceSettingsSection, Action: "a",
		Selection: plugin.SelectionNone, RequirePermissions: []string{"feeds:write"},
	})
	require.NoError(t, err)
	require.Contains(t, string(withPerm), `"requirePermissions":["feeds:write"]`)

	noPerm, err := json.Marshal(plugin.Contribution{
		ID: "settings.g.b", Surface: plugin.SurfaceSettingsSection, Action: "b",
		Selection: plugin.SelectionNone,
	})
	require.NoError(t, err)
	require.NotContains(t, string(noPerm), "requirePermissions")
}

// TestInvokeRequest_ParamsJSON Params 走 params 标签、按需省略；与旧 Config 并存。
func TestInvokeRequest_ParamsJSON(t *testing.T) {
	withParams, err := json.Marshal(plugin.InvokeRequest{
		Surface: plugin.SurfaceSettingsSection,
		Params:  map[string]any{"url": "https://example.com/rss"},
	})
	require.NoError(t, err)
	require.Contains(t, string(withParams), `"params":{"url":"https://example.com/rss"}`)

	noParams, err := json.Marshal(plugin.InvokeRequest{Surface: plugin.SurfaceSettingsSection})
	require.NoError(t, err)
	require.NotContains(t, string(noParams), `"params"`)
}

// TestInvokeResult_KindPayloadJSON Kind/Payload 原样透传；空 Kind 时省略。
func TestInvokeResult_KindPayloadJSON(t *testing.T) {
	result := plugin.InvokeResult{
		Kind:    "qr",
		Payload: json.RawMessage(`{"url":"https://example.com/qr","actionId":"poll"}`),
		Message: "请扫码",
	}
	data, err := json.Marshal(result)
	require.NoError(t, err)
	require.Contains(t, string(data), `"kind":"qr"`)
	require.Contains(t, string(data), `"payload":{"url":"https://example.com/qr","actionId":"poll"}`)

	legacy, err := json.Marshal(plugin.InvokeResult{Message: "ok"})
	require.NoError(t, err)
	require.NotContains(t, string(legacy), `"kind"`)
	require.NotContains(t, string(legacy), `"payload"`)
}

// TestView_V2PlaceholdersJSON 新占位字段按需省略、旧视图完全不变。
func TestView_V2PlaceholdersJSON(t *testing.T) {
	hosts := []string{"bilibili.com"}
	full := plugin.View{
		ID: "v", Label: "视图", Kind: plugin.ViewKindDeclarative,
		Query:  &plugin.ViewQuery{Hosts: hosts},
		Chrome: "badge",
		Render: &plugin.ViewRender{Preferred: "declarative", Fallback: "sandboxed"},
		Area:   "split",
	}
	data, err := json.Marshal(full)
	require.NoError(t, err)
	require.Contains(t, string(data), `"hosts":["bilibili.com"]`)
	require.Contains(t, string(data), `"chrome":"badge"`)
	require.Contains(t, string(data), `"render":{"preferred":"declarative","fallback":"sandboxed"}`)
	require.Contains(t, string(data), `"area":"split"`)

	legacyData, err := json.Marshal(plugin.View{ID: "v2", Label: "旧", Kind: plugin.ViewKindDeclarative})
	require.NoError(t, err)
	require.NotContains(t, string(legacyData), `"chrome"`)
	require.NotContains(t, string(legacyData), `"render"`)
	require.NotContains(t, string(legacyData), `"area"`)
}

// TestSettingsSection_DescriptionCompat 新增 description 字段向后兼容：空则省略，有则输出。
func TestSettingsSection_DescriptionCompat(t *testing.T) {
	empty, err := json.Marshal(plugin.SettingsSection{ID: "s", Title: "段", Fields: []plugin.Field{}})
	require.NoError(t, err)
	require.NotContains(t, string(empty), `"description"`)

	withDesc, err := json.Marshal(plugin.SettingsSection{ID: "s", Title: "段", Description: "说明", Fields: []plugin.Field{}})
	require.NoError(t, err)
	require.Contains(t, string(withDesc), `"description":"说明"`)
}

// TestPermissionFeedsWrite 新增的 feeds:write 权限常量值固定。
func TestPermissionFeedsWrite(t *testing.T) {
	require.Equal(t, "feeds:write", plugin.PermissionFeedsWrite)
}

// TestSchemaActionsToContributions_PollAction 扫码动作的 pollAction 额外生成一条隐藏的
// settings.section 贡献（只用于 invoke 门）：Selection=none、Label 空、权限继承父 qr action。
func TestSchemaActionsToContributions_PollAction(t *testing.T) {
	groups := []plugin.SchemaGroup{
		{
			ID: "account",
			Actions: []plugin.SchemaAction{
				{ID: "login.start", Label: "扫码登录", Result: "qr", Permissions: []string{"feeds:write"}, PollAction: "login.poll"},
			},
		},
	}
	got := plugin.SchemaActionsToContributions("bilibili", groups)
	require.Len(t, got, 2)

	start := got[0]
	require.Equal(t, "login.start", start.Action)
	require.Equal(t, "settings.account.login.start", start.ID)
	require.Equal(t, "扫码登录", start.Label)

	poll := got[1]
	require.Equal(t, "login.poll", poll.Action)
	require.Equal(t, "settings.account.login.poll", poll.ID)
	require.Equal(t, "bilibili", poll.Plugin)
	require.Equal(t, plugin.SurfaceSettingsSection, poll.Surface)
	require.Equal(t, plugin.SelectionNone, poll.Selection)
	require.Empty(t, poll.Label, "隐藏贡献不渲染标签")
	require.Equal(t, []string{"feeds:write"}, poll.RequirePermissions, "权限沿用父 qr action")
}

// TestSchemaActionsToContributions_PollActionEmpty 未声明 pollAction 不生成额外贡献。
func TestSchemaActionsToContributions_PollActionEmpty(t *testing.T) {
	groups := []plugin.SchemaGroup{
		{ID: "g", Actions: []plugin.SchemaAction{{ID: "login.start", Result: "qr"}}},
	}
	require.Len(t, plugin.SchemaActionsToContributions("p", groups), 1)
}

// TestSchemaActionsToContributions_PollActionDedup pollAction 与显式声明的同名 action 去重：
// action id 全局唯一，两条路径只保留一条贡献。
func TestSchemaActionsToContributions_PollActionDedup(t *testing.T) {
	groups := []plugin.SchemaGroup{
		{
			ID: "g",
			Actions: []plugin.SchemaAction{
				{ID: "login.start", Result: "qr", PollAction: "login.poll"},
				{ID: "login.poll", Label: "显式轮询"},
			},
		},
	}
	got := plugin.SchemaActionsToContributions("p", groups)
	// login.start + login.poll（隐藏，先占位）→ 显式 login.poll 被去重跳过，共 2 条。
	require.Len(t, got, 2)
	require.Equal(t, "login.start", got[0].Action)
	require.Equal(t, "login.poll", got[1].Action)
	require.Empty(t, got[1].Label, "先出现的隐藏贡献占位，显式同名被去重")
}

// TestSchemaAction_PollActionJSON pollAction 走 pollAction 标签、空则省略（omitempty）。
func TestSchemaAction_PollActionJSON(t *testing.T) {
	withPoll, err := json.Marshal(plugin.SchemaAction{ID: "login.start", Result: "qr", PollAction: "login.poll"})
	require.NoError(t, err)
	require.Contains(t, string(withPoll), `"pollAction":"login.poll"`)

	noPoll, err := json.Marshal(plugin.SchemaAction{ID: "login.start", Result: "qr"})
	require.NoError(t, err)
	require.NotContains(t, string(noPoll), `"pollAction"`)
}
