package conformance_test

import (
	"context"
	"testing"

	"github.com/kue02/krss/sdk/plugin"
	"github.com/kue02/krss/sdk/plugin/conformance"
	"github.com/stretchr/testify/require"
)

// TestRun_自定义能力key声明合规 本插件命名空间的自定义 key 写进 provides、登记到注册表 ⇒ 合规。
func TestRun_自定义能力key声明合规(t *testing.T) {
	p := goodFixture()
	p.meta.Permissions = append(p.meta.Permissions, plugin.PermissionThemeWrite)
	p.meta.Provides = []string{plugin.PermissionThemeWrite, "fixture.notify"}
	p.capKey = "fixture.notify"
	report := conformance.Run(context.Background(), p, conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
	require.True(t, report.OK(), "%s", report.Error())
}

// TestRun_provides跨命名空间拒绝 provides 里写了别的插件命名空间的自定义 key ⇒ 报错。
func TestRun_provides跨命名空间拒绝(t *testing.T) {
	p := goodFixture()
	p.meta.Provides = []string{"other.notify"}
	report := conformance.Run(context.Background(), p, conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
	require.False(t, report.OK())
	require.Contains(t, report.Error(), "不属于本插件命名空间")
}

// TestRun_provides非法key拒绝 既不是内置词、也不符合自定义 key 格式 ⇒ 报错。
func TestRun_provides非法key拒绝(t *testing.T) {
	p := goodFixture()
	p.meta.Provides = []string{"theme.write!", "bark/notify"}
	report := conformance.Run(context.Background(), p, conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
	require.False(t, report.OK())
	require.Contains(t, report.Error(), "不是宿主内置词，也不是合法的自定义 key")
}

// TestRun_登记自定义key未在provides声明 注册表登记了自定义 key，但 provides 没声明 ⇒ 报错。
func TestRun_登记自定义key未在provides声明(t *testing.T) {
	p := goodFixture()
	p.capKey = "fixture.notify"
	report := conformance.Run(context.Background(), p, conformance.Options{Areas: goodAreas(), I18n: goodI18n()})
	require.False(t, report.OK())
	require.Contains(t, report.Error(), "Meta.Provides 没声明它")
}
