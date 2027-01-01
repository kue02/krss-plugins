package conformance_test

import (
	"context"
	"testing"

	"github.com/kue02/krss/sdk/plugin"
	"github.com/kue02/krss/sdk/plugin/conformance"
	"github.com/stretchr/testify/require"
)

func cliJSONFixture(permissions []string, spec *plugin.CliJSONSpec) *fixture {
	p := goodFixture()
	p.meta.Transport = plugin.TransportCLIJSON
	p.meta.Permissions = permissions
	p.meta.CLI = spec
	return p
}

func TestRun_CLIJSON合规通过(t *testing.T) {
	spec := &plugin.CliJSONSpec{
		Contract: plugin.CliJSONContractTranslate,
		Command:  "./translate.sh",
		Provider: &plugin.CliJSONProviderSpec{ID: "demo", Label: "Demo"},
	}
	report := conformance.Run(context.Background(), cliJSONFixture(
		[]string{plugin.PermissionFeedsRead, plugin.PermissionTranslateText}, spec), conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
	require.True(t, report.OK(), "%s", report.Error())
}

func TestRun_CLIJSON缺权限词报错(t *testing.T) {
	spec := &plugin.CliJSONSpec{
		Contract: plugin.CliJSONContractTranslate,
		Command:  "./translate.sh",
	}
	report := conformance.Run(context.Background(), cliJSONFixture(nil, spec), conformance.Options{})
	require.False(t, report.OK())
	require.Contains(t, report.Error(), plugin.PermissionTranslateText)
}

func TestRun_CLIJSON非法命令路径报错(t *testing.T) {
	spec := &plugin.CliJSONSpec{
		Contract: plugin.CliJSONContractTranslate,
		Command:  "../escape.sh",
	}
	report := conformance.Run(context.Background(), cliJSONFixture(
		[]string{plugin.PermissionTranslateText}, spec), conformance.Options{})
	require.False(t, report.OK())
	require.Contains(t, report.Error(), "cli")
}

func TestRun_CLIJSONFavorite权限词(t *testing.T) {
	spec := &plugin.CliJSONSpec{
		Contract: plugin.CliJSONContractFavorite,
		Command:  "./fav.py",
		Provider: &plugin.CliJSONProviderSpec{ID: "demo", Label: "Demo"},
	}
	// 缺任一收藏权限词都判失败。
	for _, perms := range [][]string{
		nil,
		{plugin.PermissionFavoritesSync},
		{plugin.PermissionFavoritesWrite},
	} {
		report := conformance.Run(context.Background(), cliJSONFixture(perms, spec), conformance.Options{})
		require.False(t, report.OK(), "perms=%v 应失败", perms)
	}
	// 读写双词齐全通过。
	report := conformance.Run(context.Background(), cliJSONFixture(
		[]string{plugin.PermissionFeedsRead, plugin.PermissionFavoritesSync, plugin.PermissionFavoritesWrite}, spec),
		conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
	require.True(t, report.OK(), "%s", report.Error())
}

func TestRun_CLIJSONSync权限词(t *testing.T) {
	spec := &plugin.CliJSONSpec{
		Contract: plugin.CliJSONContractSync,
		Command:  "./sync.py",
	}
	report := conformance.Run(context.Background(), cliJSONFixture(nil, spec), conformance.Options{})
	require.False(t, report.OK())
	require.Contains(t, report.Error(), plugin.PermissionSyncSource)

	report = conformance.Run(context.Background(), cliJSONFixture(
		[]string{plugin.PermissionFeedsRead, plugin.PermissionSyncSource}, spec),
		conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
	require.True(t, report.OK(), "%s", report.Error())
}
