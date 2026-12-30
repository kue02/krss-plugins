package sdk

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/plugin"
)

// lifecycleServePlugin 最小实现 LifecycleHandler 的插件桩（用于验证 SDK /lifecycle 路由）。
type lifecycleServePlugin struct {
	uiTestPlugin
	got []plugin.LifecycleEvent
	err error
}

func (p *lifecycleServePlugin) Meta() plugin.Meta {
	return plugin.Meta{ID: "life-demo", Name: "life-demo"}
}

func (p *lifecycleServePlugin) HandleLifecycle(_ context.Context, ev plugin.LifecycleEvent) error {
	p.got = append(p.got, ev)
	return p.err
}

func TestServerLifecycle_NoHandlerReturnsEmptyOK(t *testing.T) {
	h := newCapHandler(t, plainTestPlugin{})
	rec := capPost(t, h, plugin.RouteLifecycle, map[string]any{"event": plugin.LifecycleEventEnable})
	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `{}`, rec.Body.String())
}

func TestServerLifecycle_DecodesEventAndFillsPluginID(t *testing.T) {
	p := &lifecycleServePlugin{}
	h := newCapHandler(t, p)
	rec := capPost(t, h, plugin.RouteLifecycle, map[string]any{
		"event":       plugin.LifecycleEventUpgrade,
		"fromVersion": "1.0.0",
		"toVersion":   "1.1.0",
	})
	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `{}`, rec.Body.String())
	require.Len(t, p.got, 1)
	require.Equal(t, plugin.LifecycleEventUpgrade, p.got[0].Event)
	require.Equal(t, "life-demo", p.got[0].PluginID, "空 pluginId 由 SDK 补齐为当前插件 id")
	require.Equal(t, "1.0.0", p.got[0].FromVersion)
	require.Equal(t, "1.1.0", p.got[0].ToVersion)

	// 宿主显式传入的 pluginId 原样透传（不覆盖）。
	p.got = nil
	rec = capPost(t, h, plugin.RouteLifecycle, map[string]any{
		"event":    plugin.LifecycleEventInstall,
		"pluginId": "explicit-id",
	})
	require.Equal(t, http.StatusOK, rec.Code)
	require.Len(t, p.got, 1)
	require.Equal(t, "explicit-id", p.got[0].PluginID)
}

func TestServerLifecycle_HandlerErrorAndMethod(t *testing.T) {
	p := &lifecycleServePlugin{err: errors.New("boom")}
	h := newCapHandler(t, p)
	rec := capPost(t, h, plugin.RouteLifecycle, map[string]any{"event": plugin.LifecycleEventDisable})
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "boom")

	req := httptest.NewRequest(http.MethodGet, plugin.RouteLifecycle, strings.NewReader(""))
	req.Header.Set("X-Krss-Plugin-Token", capTestToken)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusMethodNotAllowed, rec.Code)
}
