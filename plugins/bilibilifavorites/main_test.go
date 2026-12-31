package main

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss-plugins/plugins/bilibilifavorites/internal/bilibilifavorites"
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

	var hosts []string
	if m.Network != nil {
		hosts = m.Network.Hosts
	}
	report := conformance.Run(context.Background(), bilibilifavorites.New(nil), conformance.Options{
		Areas: m.Areas,
		I18n:  m.I18n,
		Hosts: hosts,
	})
	require.True(t, report.OK(), "%s", report.Error())
}
