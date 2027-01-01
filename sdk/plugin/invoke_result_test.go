package plugin_test

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/plugin"
)

func TestInvokeResult_ErrorCodeOmitempty(t *testing.T) {
	// 旧插件不带 errorCode：序列化后不出现该字段（零回归）。
	raw, err := json.Marshal(plugin.InvokeResult{Kind: plugin.ResultKindToast, Message: "ok"})
	require.NoError(t, err)
	require.NotContains(t, string(raw), "errorCode")

	// 带错误码时原样下发。
	raw, err = json.Marshal(plugin.InvokeResult{
		Kind:      plugin.ResultKindToast,
		Message:   "未配置",
		ErrorCode: plugin.ErrorCodeNotConfigured,
	})
	require.NoError(t, err)
	require.JSONEq(t, `{"kind":"toast","message":"未配置","errorCode":"not_configured"}`, string(raw))

	var decoded plugin.InvokeResult
	require.NoError(t, json.Unmarshal(raw, &decoded))
	require.Equal(t, plugin.ErrorCodeNotConfigured, decoded.ErrorCode)
}

func TestCapabilityResult_ErrorCodeOmitempty(t *testing.T) {
	// 无错误码时序列化不落 errorCode（旧插件 / 旧行为零回归）。
	raw, err := json.Marshal(plugin.CapabilityResult{Payload: json.RawMessage(`{"texts":["a"]}`)})
	require.NoError(t, err)
	require.NotContains(t, string(raw), "errorCode")

	// 带合法错误码时原样透传。
	raw, err = json.Marshal(plugin.CapabilityResult{Payload: json.RawMessage(`{}`), ErrorCode: plugin.ErrorCodeAuthExpired})
	require.NoError(t, err)
	require.JSONEq(t, `{"payload":{},"errorCode":"auth_expired"}`, string(raw))

	var decoded plugin.CapabilityResult
	require.NoError(t, json.Unmarshal(raw, &decoded))
	require.Equal(t, plugin.ErrorCodeAuthExpired, decoded.ErrorCode)
}

func TestInvokeResult_NavigateOmitempty(t *testing.T) {
	// 旧插件不带 navigate：序列化后不出现该字段（零回归）。
	raw, err := json.Marshal(plugin.InvokeResult{Kind: plugin.ResultKindToast, Message: "ok"})
	require.NoError(t, err)
	require.NotContains(t, string(raw), "navigate")

	// 带导航目标时原样下发。
	raw, err = json.Marshal(plugin.InvokeResult{
		Kind:    plugin.ResultKindToast,
		Message: "ok",
		Navigate: &plugin.NavigateTarget{EntryID: "1024"},
	})
	require.NoError(t, err)
	require.JSONEq(t, `{"kind":"toast","message":"ok","navigate":{"entryId":"1024"}}`, string(raw))

	var decoded plugin.InvokeResult
	require.NoError(t, json.Unmarshal(raw, &decoded))
	require.Equal(t, "1024", decoded.Navigate.EntryID)
}

func TestNormalizeNavigateTarget(t *testing.T) {
	// 三选一 / 组合都保留，去空白。
	nav := plugin.NormalizeNavigateTarget(plugin.NavigateTarget{ViewID: "  stats "})
	require.NotNil(t, nav)
	require.Equal(t, "stats", nav.ViewID)
	require.Empty(t, nav.EntryID)
	require.False(t, nav.Settings)

	nav = plugin.NormalizeNavigateTarget(plugin.NavigateTarget{EntryID: " 1024 ", Settings: true})
	require.NotNil(t, nav)
	require.Equal(t, "1024", nav.EntryID)
	require.True(t, nav.Settings)

	// 三类都空 / 纯空白 ⇒ nil（视同没带导航）。
	require.Nil(t, plugin.NormalizeNavigateTarget(plugin.NavigateTarget{}))
	require.Nil(t, plugin.NormalizeNavigateTarget(plugin.NavigateTarget{ViewID: "   ", EntryID: ""}))

	// settings 非 true 忽略；空目标不保留 settings=false。
	nav = plugin.NormalizeNavigateTarget(plugin.NavigateTarget{Settings: false, EntryID: "7"})
	require.NotNil(t, nav)
	require.False(t, nav.Settings)
}

func TestNormalizeNavigateTarget_MultibyteTruncation(t *testing.T) {
	// 中文每字 3 字节：200 字节上限落在整字边界（66 字 = 198 字节），不切出尾字节。
	chinese := strings.Repeat("中", 200)
	nav := plugin.NormalizeNavigateTarget(plugin.NavigateTarget{ViewID: chinese})
	require.NotNil(t, nav)
	require.LessOrEqual(t, len(nav.ViewID), 200)
	require.True(t, utf8.ValidString(nav.ViewID))
	require.Equal(t, 66, utf8.RuneCountInString(nav.ViewID))

	// emoji 4 字节贴边：198 个 ASCII + 一个 emoji 共 202 字节，截断后不落孤立尾字节。
	withEmoji := strings.Repeat("a", 198) + "🎉"
	nav = plugin.NormalizeNavigateTarget(plugin.NavigateTarget{EntryID: withEmoji})
	require.NotNil(t, nav)
	require.LessOrEqual(t, len(nav.EntryID), 200)
	require.True(t, utf8.ValidString(nav.EntryID))
	require.Equal(t, strings.Repeat("a", 198), nav.EntryID)
}

func TestValidErrorCode(t *testing.T) {
	for _, code := range plugin.ErrorCodes {
		require.True(t, plugin.ValidErrorCode(code))
	}
	require.False(t, plugin.ValidErrorCode(""))
	require.False(t, plugin.ValidErrorCode("invalid"))
	require.False(t, plugin.ValidErrorCode(" not_configured"))
}
