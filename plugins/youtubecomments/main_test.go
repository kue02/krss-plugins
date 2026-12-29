package main

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss-plugins/plugins/youtubecomments/internal/youtubecomments"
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
	Capabilities   []string                     `json:"capabilities"`
	Network        *plugin.NetworkConfig        `json:"network"`
	I18n           map[string]map[string]string `json:"i18n"`
	Areas          []plugin.AreaContribution    `json:"areas"`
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
	p := youtubecomments.NewPlugin(nil)
	report := conformance.Run(context.Background(), p, conformance.Options{
		Areas: m.Areas,
		I18n:  m.I18n,
		Hosts: manifestHosts(m.Network),
	})
	require.True(t, report.OK(), "%s", report.Error())
}

func TestManifestMatchesPluginDeclaration(t *testing.T) {
	m := loadManifest(t)
	p := youtubecomments.NewPlugin(nil)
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

	// 不再自带自绘界面 / iframe 面板：去掉 ui:custom 与沙箱页面贡献。
	require.NotContains(t, m.Permissions, plugin.PermissionUICustom)
	require.Contains(t, m.Permissions, plugin.PermissionNetwork)
	require.Contains(t, m.Permissions, plugin.PermissionCommentsProvider)

	infos := p.CommentProviders()
	require.Len(t, infos, 1)
	require.Equal(t, "youtubecomments", infos[0].ID)
	require.Equal(t, []string{"youtube.com", "youtu.be"}, infos[0].Hosts)
	require.Equal(t, []string{plugin.CommentSortHot, plugin.CommentSortNew}, infos[0].Sorts)
}

func manifestHosts(n *plugin.NetworkConfig) []string {
	if n == nil {
		return nil
	}
	return n.Hosts
}
