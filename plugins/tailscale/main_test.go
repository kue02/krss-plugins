package main

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss-plugins/plugins/tailscale/internal/tailscale"
	"github.com/kue02/krss/sdk/plugin/conformance"
)

type testManifest struct {
	I18n map[string]map[string]string `json:"i18n"`
}

func TestPluginConformance(t *testing.T) {
	raw, err := os.ReadFile("plugin.json")
	require.NoError(t, err)
	var m testManifest
	require.NoError(t, json.Unmarshal(raw, &m))

	report := conformance.Run(context.Background(), tailscale.New(), conformance.Options{
		I18n: m.I18n,
	})
	require.True(t, report.OK(), "%s", report.Error())
}
