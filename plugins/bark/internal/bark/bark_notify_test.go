package bark_test

// settings.schema 动作 notify.test（设置页「发送测试」按钮）的直调契约。

import (
	"context"
	"testing"

	"github.com/kue02/krss-plugins/plugins/bark/internal/bark"
	"github.com/kue02/krss/sdk/plugin"

	"github.com/stretchr/testify/require"
)

// notifyTestActionOf 取 notify.test 动作（且确认它实现了 plugin.Invoker）。
func notifyTestActionOf(t *testing.T) plugin.Invoker {
	t.Helper()
	for _, action := range bark.New().Actions() {
		if action.ID() != "notify.test" {
			continue
		}
		invoker, ok := action.(plugin.Invoker)
		require.True(t, ok, "notify.test 要实现 plugin.Invoker（设置页按钮直调）")
		return invoker
	}
	require.FailNow(t, "bark 插件没有 notify.test 动作")
	return nil
}

// TestNotifyTestAction_Invoke 有地址 + 自定义标题 → 发 1 条，返回 inline 结果。
func TestNotifyTestAction_Invoke(t *testing.T) {
	ctx := context.Background()
	srv, calls := newFakeBark(t, 200, `{"code":200}`)
	bark.Configure(srv.Client(), &fakeStore{values: map[string]string{"plugin.bark.url": srv.URL + "/KEY"}})

	result, err := notifyTestActionOf(t).Invoke(ctx, plugin.InvokeRequest{
		Action: "notify.test",
		Params: map[string]any{"title": "来自设置页的测试"},
	})
	require.NoError(t, err)
	require.Len(t, *calls, 1)
	require.Contains(t, (*calls)[0].body, "来自设置页的测试", "title 取自 Params")
	require.Equal(t, "inline", result.Kind)
	require.Equal(t, "测试推送已发出，请查看手机", result.Message)
	require.Equal(t, "krss-notify/1", (*calls)[0].ua)
}

// TestNotifyTestAction_NoURL 没填地址 → 报错且 0 请求。
func TestNotifyTestAction_NoURL(t *testing.T) {
	ctx := context.Background()
	srv, calls := newFakeBark(t, 200, `{"code":200}`)
	bark.Configure(srv.Client(), &fakeStore{})

	_, err := notifyTestActionOf(t).Invoke(ctx, plugin.InvokeRequest{Action: "notify.test"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "先填全局推送地址再测试")
	require.Empty(t, *calls, "没地址不该发请求")
}
