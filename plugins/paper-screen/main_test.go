package main

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss-plugins/plugins/paper-screen/internal/paperscreen"
	"github.com/kue02/krss/sdk/plugin"
)

type testManifest struct {
	ID             string                       `json:"id"`
	Name           string                       `json:"name"`
	Description    string                       `json:"description"`
	Version        string                       `json:"version"`
	Icon           string                       `json:"icon"`
	Transport      string                       `json:"transport"`
	Entrypoint     string                       `json:"entrypoint"`
	Autostart      bool                         `json:"autostart"`
	Capabilities   []string                     `json:"capabilities"`
	Permissions    []string                     `json:"permissions"`
	SDKVersion     string                       `json:"sdkVersion"`
	MinHostVersion string                       `json:"minHostVersion"`
	Areas          []plugin.AreaContribution    `json:"areas"`
	Contributions  []plugin.Contribution        `json:"contributions"`
	I18n           map[string]map[string]string `json:"i18n"`
	Publish        *bool                        `json:"publish"`
}

func loadManifest(t *testing.T) testManifest {
	t.Helper()
	raw, err := os.ReadFile("plugin.json")
	require.NoError(t, err)
	var m testManifest
	require.NoError(t, json.Unmarshal(raw, &m))
	return m
}

func newPlugin(t *testing.T) plugin.Plugin {
	t.Helper()
	raw, err := os.ReadFile("plugin.json")
	require.NoError(t, err)
	return paperscreen.New(raw)
}

// TestManifestFields 校验清单关键字段：身份、权限、外观入口、设置页沙箱面板、中英字典同步。
func TestManifestFields(t *testing.T) {
	m := loadManifest(t)
	require.Equal(t, "paper-screen", m.ID)
	require.Equal(t, "0.0.1", m.Version)
	require.Equal(t, "0.1.7", m.SDKVersion)
	require.Equal(t, "1.4.9-dev.54", m.MinHostVersion)
	require.Equal(t, plugin.TransportHTTP, m.Transport)
	require.Contains(t, m.Permissions, "ui:custom")
	require.Contains(t, m.Permissions, plugin.PermissionScreenWrite)
	require.True(t, plugin.IsValidPermission(plugin.PermissionScreenWrite))

	require.Len(t, m.Areas, 1)
	require.Equal(t, "settings.appearance", string(m.Areas[0].Area))
	require.Equal(t, "entry", m.Areas[0].Variant)
	require.Equal(t, "open", m.Areas[0].Action)
	require.Contains(t, m.Areas[0].RequirePermissions, plugin.PermissionScreenWrite)

	require.Len(t, m.Contributions, 1)
	require.Equal(t, plugin.SurfaceSettingsSection, m.Contributions[0].Surface)
	require.Equal(t, "index.html", m.Contributions[0].Page)
	require.Equal(t, 360, m.Contributions[0].Height)
	require.Empty(t, m.Contributions[0].Action)

	// 中英字典键集合必须一致。
	require.Len(t, m.I18n["zh"], len(m.I18n["en"]))
	for k := range m.I18n["zh"] {
		require.Contains(t, m.I18n["en"], k)
	}
	for k := range m.I18n["en"] {
		require.Contains(t, m.I18n["zh"], k)
	}
}

// TestMetaMatchesManifest 插件自报 Meta 与磁盘清单一致（宿主以磁盘清单为准，这里防两侧漂移）。
func TestMetaMatchesManifest(t *testing.T) {
	m := loadManifest(t)
	meta := newPlugin(t).Meta()
	require.Equal(t, m.ID, meta.ID)
	require.Equal(t, m.Name, meta.Name)
	require.Equal(t, m.Description, meta.Description)
	require.Equal(t, m.Version, meta.Version)
	require.Equal(t, m.Icon, meta.Icon)
	require.Equal(t, m.SDKVersion, meta.SDKVersion)
	require.Equal(t, m.MinHostVersion, meta.MinHostVersion)
	require.Equal(t, m.Transport, meta.Transport)
	require.Equal(t, m.Permissions, meta.Permissions)
	require.Equal(t, m.I18n, meta.I18n)
}

// TestOpenActionPayload 「打开」动作返回 pageModal：标题按语言、页面 index.html、尺寸 md。
func TestOpenActionPayload(t *testing.T) {
	p := newPlugin(t)
	var open plugin.Action
	for _, a := range p.Actions() {
		if a.ID() == "open" {
			open = a
		}
	}
	require.NotNil(t, open)
	invoker, ok := open.(plugin.Invoker)
	require.True(t, ok)

	for _, lang := range []string{"zh", "en", "zh-CN", "en-US"} {
		res, err := invoker.Invoke(context.Background(), plugin.InvokeRequest{Lang: lang})
		require.NoError(t, err)
		require.Equal(t, plugin.ResultKindPageModal, res.Kind)
		var payload struct {
			Title string `json:"title"`
			Page  string `json:"page"`
			Size  string `json:"size"`
		}
		require.NoError(t, json.Unmarshal(res.Payload, &payload))
		require.Equal(t, "index.html", payload.Page)
		require.Equal(t, "md", payload.Size)
		require.NotEmpty(t, payload.Title)
	}
}

// TestAreaActionDeclared 入口贡献引用的动作 id 必须在插件动作表里存在。
func TestAreaActionDeclared(t *testing.T) {
	m := loadManifest(t)
	p := newPlugin(t)
	actions := map[string]bool{}
	for _, a := range p.Actions() {
		actions[a.ID()] = true
	}
	for _, area := range m.Areas {
		require.True(t, actions[area.Action], "area %q 引用了不存在的动作 %q", area.ID, area.Action)
	}
}

// TestUIAssets 沙箱页面资源齐全：index.html / app.js / style.css。
func TestUIAssets(t *testing.T) {
	ui, ok := newPlugin(t).(plugin.UIAssets)
	require.True(t, ok)
	fsys := ui.UIAssets()
	for _, name := range []string{"index.html", "app.js", "core.js", "style.css"} {
		f, err := fsys.Open(name)
		require.NoError(t, err, "缺界面资源 %s", name)
		require.NoError(t, f.Close())
	}
}
