package main

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss-plugins/plugins/cloudflare-tunnel/internal/cf"
	"github.com/kue02/krss/sdk/plugin"
	"github.com/kue02/krss/sdk/plugin/conformance"
)

type testManifest struct {
	I18n    map[string]map[string]string `json:"i18n"`
	Network *plugin.NetworkConfig        `json:"network"`
}

func TestPluginConformance(t *testing.T) {
	raw, err := os.ReadFile("plugin.json")
	require.NoError(t, err)
	var m testManifest
	require.NoError(t, json.Unmarshal(raw, &m))

	p := pluginImpl{mgr: cf.NewManager(cf.Options{})}
	report := conformance.Run(context.Background(), p, conformance.Options{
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

// 编译期断言：入口实现 RemoteAccessProvider 与 SettingsReceiver。
var (
	_ plugin.RemoteAccessProvider = pluginImpl{}
	_ plugin.SettingsReceiver     = pluginImpl{}
)
