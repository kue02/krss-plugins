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
	Areas   []plugin.AreaContribution    `json:"areas"`
	I18n    map[string]map[string]string `json:"i18n"`
	Network *plugin.NetworkConfig        `json:"network"`
}

func TestPluginConformance(t *testing.T) {
	raw, err := os.ReadFile("plugin.json")
	require.NoError(t, err)
	var m testManifest
	require.NoError(t, json.Unmarshal(raw, &m))

	report := conformance.Run(context.Background(), youtubecomments.New(), conformance.Options{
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
