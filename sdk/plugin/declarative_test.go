package plugin_test

import (
	"encoding/json"
	"testing"

	"github.com/kue02/krss/sdk/plugin"
	"github.com/stretchr/testify/require"
)

func TestDeclarative_ResultKindsRegistered(t *testing.T) {
	for _, kind := range []string{plugin.ResultKindFormModal, plugin.ResultKindLinkResult, plugin.ResultKindPanel} {
		require.True(t, plugin.IsResultKind(kind), "kind %s 必须在 ResultKinds 里", kind)
	}
	require.Equal(t, "formModal", plugin.ResultKindFormModal)
	require.Equal(t, "linkResult", plugin.ResultKindLinkResult)
	require.Equal(t, "panel", plugin.ResultKindPanel)
}

func TestDeclarative_ActionDisabledMarshal(t *testing.T) {
	spec := plugin.ActionSpec{Action: "share", Disabled: true}
	raw, err := json.Marshal(spec)
	require.NoError(t, err)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(raw, &decoded))
	require.Equal(t, "share", decoded["action"])
	require.Equal(t, true, decoded["disabled"])
}

func TestDeclarative_FormFieldTypes(t *testing.T) {
	for _, kind := range []string{"select", "multiSelect", "switch", "text", "textarea", "number", "url"} {
		require.True(t, plugin.IsFormFieldType(kind), "字段类型 %s 必须被 SDK 认识", kind)
	}
	require.False(t, plugin.IsFormFieldType("html"))
	require.False(t, plugin.IsFormFieldType(""))
}

func TestDeclarative_PayloadsMarshalPlainJSON(t *testing.T) {
	spec := plugin.FormSpec{
		Title: plugin.Plain("分享「技术」"),
		Fields: []plugin.FormField{
			{
				Key: "target", Type: "select", Label: plugin.Plain("分享目标"),
				Sections: []plugin.DeclarativeOptionGroup{{
					Label:   plugin.Plain("内置视图"),
					Options: []plugin.DeclarativeOption{{Value: "view:article", Label: plugin.Plain("文章")}},
				}},
				ExclusiveGroup: "target",
			},
			{Key: "feeds", Type: "multiSelect", Label: plugin.Plain("或选择订阅"), Searchable: true, ExclusiveGroup: "target"},
			{Key: "expiryDays", Type: "select", Default: "30", Options: []plugin.DeclarativeOption{{Value: "30", Label: plugin.Plain("30 天")}}},
			{Key: "webEnabled", Type: "switch", Default: true},
		},
		Rules:  []plugin.FormRule{{Type: "anyOf", Keys: []string{"target", "feeds"}, Message: plugin.Plain("请选择分享目标")}},
		Submit: plugin.ActionSpec{Action: "createLink", Label: plugin.Plain("生成"), Surface: "settings.section", Params: map[string]any{"targetType": "folder"}},
	}
	raw, err := json.Marshal(spec)
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal(raw, &got))
	require.Equal(t, "分享「技术」", got["title"])
	fields, ok := got["fields"].([]any)
	require.True(t, ok)
	require.Len(t, fields, 4)
	switchField := fields[3].(map[string]any)
	require.Equal(t, true, switchField["default"])
	require.Equal(t, "createLink", got["submit"].(map[string]any)["action"])
	require.NotContains(t, string(raw), "<")

	link := plugin.LinkResultSpec{
		Title: plugin.Plain("已生成"),
		Items: []plugin.LinkItemSpec{{Label: plugin.Plain("网页"), URL: "https://example.test/share/x", Open: true}},
	}
	raw, err = json.Marshal(link)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"url":"https://example.test/share/x"`)
	require.Contains(t, string(raw), `"open":true`)

	panel := plugin.PanelSpec{
		Sections: []plugin.PanelSection{
			{
				Type: "form", Title: plugin.Plain("新建分享"), Fields: spec.Fields, Rules: spec.Rules,
				Submit: &plugin.ActionSpec{Action: "createLink"},
			},
			{
				Type: "linkList", Title: plugin.Plain("已有链接"), Count: plugin.Plain("1 条"),
				Rows: []plugin.PanelRow{{
					Key: "abc", Title: plugin.Plain("技术"),
					Badges: []plugin.PanelBadge{{Label: plugin.Plain("文件夹")}, {Label: plugin.Plain("有效"), Tone: "success"}},
					Links:  []plugin.LinkItemSpec{{Label: plugin.Plain("网页"), URL: "https://example.test/share/abc", Open: true}},
					Actions: []plugin.ActionSpec{{
						ID: "revoke", Action: "revokeLink", Label: plugin.Plain("撤销"), Style: "danger",
					}},
				}},
				EmptyTitle: plugin.Plain("还没有分享链接"),
			},
		},
		Refresh: &plugin.ActionSpec{Action: "settingsPanel"},
	}
	raw, err = json.Marshal(panel)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"type":"linkList"`)
	require.Contains(t, string(raw), `"action":"settingsPanel"`)
}

func TestDeclarative_PanelTabsAndEditableInfoFieldsMarshal(t *testing.T) {
	panel := plugin.PanelSpec{
		Sections: []plugin.PanelSection{{
			Type: "tabs",
			Tabs: []plugin.PanelTabSpec{{
				Key:   "fever",
				Title: plugin.Plain("Fever API"),
				Sections: []plugin.PanelSection{{
					Type: "info",
					Groups: []plugin.InfoGroupSpec{{
						Key:   "fever",
						Title: plugin.Plain("Fever API 配置"),
						Items: []plugin.InfoItemSpec{{Key: "fever-url", Label: plugin.Plain("服务器地址"), Value: "https://example.test/fever/", Copyable: true}},
						Fields: []plugin.FormField{
							{Key: "feverUsername", Type: "text", Label: plugin.Plain("用户名"), Default: "krss", Required: true, Copyable: true},
							{Key: "feverPassword", Type: "text", Label: plugin.Plain("密码"), Default: "secret", Required: true, Copyable: true},
						},
						Submit: &plugin.ActionSpec{Action: "saveSettings", Label: plugin.Plain("保存 Fever API 设置"), Surface: plugin.SurfaceSettingsSection},
						Toggle: &plugin.PanelToggleSpec{Key: "feverEnabled", Checked: true, Action: plugin.ActionSpec{Action: "saveSettings"}},
					}},
				}},
			}},
		}},
	}
	raw, err := json.Marshal(panel)
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal(raw, &got))
	section := got["sections"].([]any)[0].(map[string]any)
	require.Equal(t, "tabs", section["type"])
	tab := section["tabs"].([]any)[0].(map[string]any)
	require.Equal(t, "fever", tab["key"])
	group := tab["sections"].([]any)[0].(map[string]any)["groups"].([]any)[0].(map[string]any)
	fields := group["fields"].([]any)
	require.Len(t, fields, 2)
	require.Equal(t, true, fields[0].(map[string]any)["copyable"])
	require.Equal(t, "saveSettings", group["submit"].(map[string]any)["action"])
}
