package main

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/kue02/krss-plugins/plugins/reader-api/internal/readerapi"
	"github.com/kue02/krss/sdk/plugin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type manifestFile struct {
	ID             string                `json:"id"`
	Name           string                `json:"name"`
	Description    string                `json:"description"`
	Version        string                `json:"version"`
	SDKVersion     string                `json:"sdkVersion"`
	MinHostVersion string                `json:"minHostVersion"`
	Transport      string                `json:"transport"`
	Entrypoint     string                `json:"entrypoint"`
	Autostart      bool                  `json:"autostart"`
	Capabilities   []string              `json:"capabilities"`
	Icon           string                `json:"icon"`
	Permissions    []string              `json:"permissions"`
	APIRoutes      []plugin.APIRoute     `json:"apiRoutes"`
	Contributions  []plugin.Contribution `json:"contributions"`
	Publish        bool                  `json:"publish"`
}

func TestManifestMatchesMeta(t *testing.T) {
	raw, err := os.ReadFile("plugin.json")
	require.NoError(t, err)
	var manifest manifestFile
	require.NoError(t, json.Unmarshal(raw, &manifest))

	p := readerapi.New(nil, nil)
	meta := p.Meta()

	assert.Equal(t, "reader-api", manifest.ID)
	assert.Equal(t, meta.ID, manifest.ID)
	assert.Equal(t, meta.Name, manifest.Name)
	assert.Equal(t, meta.Description, manifest.Description)
	assert.Equal(t, meta.Version, manifest.Version)
	assert.Equal(t, meta.SDKVersion, manifest.SDKVersion)
	assert.Equal(t, meta.MinHostVersion, manifest.MinHostVersion)
	assert.Equal(t, meta.Icon, manifest.Icon)
	assert.Equal(t, "http", meta.Transport)
	assert.Equal(t, meta.Transport, manifest.Transport)
	assert.Equal(t, "./reader-api", manifest.Entrypoint)
	assert.False(t, manifest.Autostart)
	assert.False(t, manifest.Publish)

	assert.ElementsMatch(t, []string{"action", "settings", "api-http"}, manifest.Capabilities)
	assert.Equal(t, meta.Permissions, manifest.Permissions)
	require.NoError(t, plugin.ValidateAPIRoutes(manifest.APIRoutes))
	assert.Equal(t, meta.APIRoutes, manifest.APIRoutes)

	// 每个界面贡献的动作都存在，Meta/Contributions 与 manifest 一致
	actionIDs := map[string]bool{}
	for _, action := range p.Actions() {
		actionIDs[action.ID()] = true
	}
	require.Len(t, manifest.Contributions, 4)
	for _, contrib := range manifest.Contributions {
		assert.True(t, actionIDs[contrib.Action], "contribution action %q must exist", contrib.Action)
	}
	assert.Equal(t, p.Contributions(), manifest.Contributions)
	assert.True(t, manifest.Contributions[0].Panel)
	assert.Equal(t, plugin.SurfaceSettingsSection, manifest.Contributions[0].Surface)
}
