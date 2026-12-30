package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss-plugins/plugins/bilicomments/internal/bilicomments"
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

	report := conformance.Run(context.Background(), bilicomments.New(nil, nil), conformance.Options{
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

// TestLoginActionsDeclareSite 校验清单里所有扫码（result=="qr"）动作都声明了
// loginSite，且该站点属于本插件的 credentialSites：宿主只按这一类动作在收藏来源
// 弹窗挂「扫码登录」入口，站点留空或写错会导致入口丢失。
func TestLoginActionsDeclareSite(t *testing.T) {
	raw, err := os.ReadFile("plugin.json")
	require.NoError(t, err)
	var meta plugin.Meta
	require.NoError(t, json.Unmarshal(raw, &meta))

	require.NotNil(t, meta.Settings)
	for _, group := range meta.Settings.Groups {
		for _, action := range group.Actions {
			if action.Result != plugin.ResultKindQR {
				continue
			}
			require.NotEmpty(t, strings.TrimSpace(action.LoginSite),
				"扫码动作 %s 缺少 loginSite", action.ID)
			require.Contains(t, meta.CredentialSites, action.LoginSite,
				"扫码动作 %s 的 loginSite %q 不在 credentialSites 内", action.ID, action.LoginSite)
		}
	}
}
