package plugin_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/plugin"
)

// viewStub 一个只会注册视图的插件。
type viewStub struct {
	meta  plugin.Meta
	views []plugin.View
}

func (v viewStub) Meta() plugin.Meta                          { return v.meta }
func (v viewStub) Actions() []plugin.Action                   { return nil }
func (v viewStub) SettingsSections() []plugin.SettingsSection { return nil }
func (v viewStub) EntryProcessors() []plugin.EntryProcessor   { return nil }
func (v viewStub) FetchClassifiers() []plugin.FetchClassifier { return nil }
func (v viewStub) Views() []plugin.View                       { return v.views }

// TestAllViews_InjectsPermissions 视图清单要带上插件声明的权限（56-32）。
//
// 少了这一步，沙箱里的 bridge 拿不到 data / entries:read，插件视图会直接报
// 「permission denied: data」—— 现象是「视图打开了但一片空白」，很难往回追。
func TestAllViews_InjectsPermissions(t *testing.T) {
	registry := plugin.NewRegistry()
	require.NoError(t, registry.Register(viewStub{
		meta: plugin.Meta{
			ID:          "annotate",
			Name:        "标注",
			Permissions: []string{"ui:custom", "data", "entries:read"},
		},
		views: []plugin.View{{
			ID:    "annotations",
			Label: "标注",
			Kind:  plugin.ViewKindCustom,
			Entry: "index.html",
		}},
	}))
	registry.SetEnabled("annotate", true)

	views := registry.AllViews()
	require.Len(t, views, 1)
	require.Equal(t, "annotate", views[0].Plugin, "归属插件由宿主注入")
	require.ElementsMatch(t, []string{"ui:custom", "data", "entries:read"}, views[0].Permissions,
		"权限必须原样带给前端，否则沙箱 bridge 全拒")
}

// TestAllViews_空白权限词规范化 manifest 权限词带前后空白时：custom 视图仍被宿主认到（" ui:custom "），
// 注入给沙箱 bridge 的 Permissions 是裁空白 + 去重 + 丢空串的规范词。
//
// 修复前：DeclaresPermission 精确比对 ⇒ custom 视图被 sanitizeViews 整条丢弃；
// 即使留下，注入的也是带空白的原样词（bridge 用 new Set(permissions) 精确匹配 ⇒ 等于不给权限）。
func TestAllViews_空白权限词规范化(t *testing.T) {
	registry := plugin.NewRegistry()
	require.NoError(t, registry.Register(viewStub{
		meta: plugin.Meta{
			ID:   "padded",
			Name: "带空白",
			Permissions: []string{
				"  " + plugin.PermissionUICustom + "\t",
				" " + plugin.PermissionData + " ",
				plugin.PermissionData,
				"   ",
			},
		},
		views: []plugin.View{{
			ID:    "panel",
			Label: "面板",
			Kind:  plugin.ViewKindCustom,
			Entry: "index.html",
		}},
	}))

	views := registry.AllViews()
	require.Len(t, views, 1, "带空白的 \" ui:custom \" 必须被宿主认到（修复前整条视图被丢）")
	require.Equal(t, []string{plugin.PermissionUICustom, plugin.PermissionData}, views[0].Permissions,
		"注入给 bridge 的必须是规范词：裁空白 + 去重 + 丢空串")
}

// TestDeclaresPermission_两侧裁空白 声明词与查询词两侧都先裁空白再比；裁完是空串一律不认（不放宽）。
func TestDeclaresPermission_两侧裁空白(t *testing.T) {
	meta := plugin.Meta{ID: "padded", Name: "带空白", Permissions: []string{" " + plugin.PermissionUICustom + " "}}
	require.True(t, plugin.DeclaresPermission(meta, plugin.PermissionUICustom), "声明词带空白也要认")
	require.True(t, plugin.DeclaresPermission(meta, "  "+plugin.PermissionUICustom+"\t"), "查询词带空白也要认")
	require.False(t, plugin.DeclaresPermission(meta, ""), "空串一律不认（不放宽）")
	require.False(t, plugin.DeclaresPermission(meta, "   "), "纯空白裁完是空串，一律不认")
	require.False(t, plugin.DeclaresPermission(meta, plugin.PermissionNetwork), "没声明的词不认")

	blank := plugin.Meta{ID: "blank", Name: "纯空白", Permissions: []string{"   ", "\t"}}
	require.False(t, plugin.DeclaresPermission(blank, plugin.PermissionUICustom), "声明词裁完是空串不算声明")
	require.False(t, plugin.DeclaresPermission(blank, ""), "两侧都是空串也不认")
}
