package main

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss-plugins/plugins/share-links/internal/sharelinks"
	"github.com/kue02/krss/sdk/plugin"
	"github.com/kue02/krss/sdk/plugin/conformance"
)

type testManifest struct {
	ID             string                       `json:"id"`
	Name           string                       `json:"name"`
	Description    string                       `json:"description"`
	Version        string                       `json:"version"`
	SDKVersion     string                       `json:"sdkVersion"`
	MinHostVersion string                       `json:"minHostVersion"`
	Transport      string                       `json:"transport"`
	Icon           string                       `json:"icon"`
	Permissions    []string                     `json:"permissions"`
	PublicRoutes   []plugin.PublicRoute         `json:"publicRoutes"`
	Contributions  []plugin.Contribution        `json:"contributions"`
	Settings       json.RawMessage              `json:"settings"`
	Areas          []plugin.AreaContribution    `json:"areas"`
	I18n           map[string]map[string]string `json:"i18n"`
	Network        *plugin.NetworkConfig        `json:"network"`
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

func TestPluginConformance(t *testing.T) {
	m := loadManifest(t)
	p := sharelinks.New(nil, nil)
	report := conformance.Run(context.Background(), p, conformance.Options{
		Areas: m.Areas,
		I18n:  m.I18n,
		Hosts: manifestHosts(m.Network),
	})
	require.True(t, report.OK(), "%s", report.Error())
}

func manifestHosts(n *plugin.NetworkConfig) []string {
	if n == nil {
		return nil
	}
	return n.Hosts
}

func TestManifestMatchesPluginDeclaration(t *testing.T) {
	m := loadManifest(t)
	p := sharelinks.New(nil, nil)
	meta := p.Meta()

	require.Equal(t, meta.ID, m.ID)
	require.Equal(t, meta.Name, m.Name)
	require.Equal(t, meta.Description, m.Description)
	require.Equal(t, meta.Version, m.Version)
	require.Equal(t, meta.SDKVersion, m.SDKVersion)
	require.Equal(t, meta.MinHostVersion, m.MinHostVersion)
	require.Equal(t, meta.Icon, m.Icon)
	require.Equal(t, meta.Transport, m.Transport)
	require.Equal(t, meta.Permissions, m.Permissions)
	require.Equal(t, meta.PublicRoutes, m.PublicRoutes)
	require.Equal(t, p.Contributions(), m.Contributions)

	// 不声明 settings.schema.groups：插件设置页落到 settings.section 的宿主声明式面板。
	require.Empty(t, m.Settings)
	// share-links 已首次收录发布：manifest 不写 publish:false，允许进入 registry。
	if m.Publish != nil {
		require.True(t, *m.Publish)
	}

	// publicRoutes / 权限口径与宿主校验保持一致。
	require.NoError(t, plugin.ValidatePublicRoutes(m.PublicRoutes))
	require.Contains(t, m.Permissions, plugin.PermissionPublicHTTP)
	require.Contains(t, m.Permissions, plugin.PermissionEntriesFull)
	require.Contains(t, m.Permissions, plugin.PermissionData)
	// 界面全部交给宿主声明式 UI 渲染，不再需要 ui:custom 或沙箱页面。
	require.NotContains(t, m.Permissions, plugin.PermissionUICustom)

	var panel *plugin.Contribution
	for i := range m.Contributions {
		c := &m.Contributions[i]
		require.Empty(t, c.Page, "分享插件不应再带沙箱页面贡献")
		if c.Surface == plugin.SurfaceSettingsSection && c.Panel {
			panel = c
		}
	}
	require.NotNil(t, panel)
	require.Equal(t, "panel", panel.ID)
	require.Equal(t, "settingsPanel", panel.Action)
	require.True(t, panel.Panel)
	require.Equal(t, plugin.SelectionNone, panel.Selection)
}
