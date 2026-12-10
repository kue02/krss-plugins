package bilicomments

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/plugin"
)

// useBiliServer 起一个 httptest 服务并让 passportBase 指过去（包内变量，仅测试用）。
func useBiliServer(t *testing.T, generate, poll string) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/x/passport-login/web/qrcode/generate", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(generate))
	})
	mux.HandleFunc("/x/passport-login/web/qrcode/poll", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(poll))
	})
	srv := httptest.NewServer(mux)
	old := passportBase
	passportBase = srv.URL
	t.Cleanup(func() {
		passportBase = old
		srv.Close()
	})
}

// TestLoginStartInvoke 校验 login.start 返回 image / poll / statusMap。
func TestLoginStartInvoke(t *testing.T) {
	useBiliServer(t,
		`{"code":0,"data":{"url":"https://passport.bilibili.com/qr?k=1","qrcode_key":"key-123"}}`,
		`{}`,
	)
	res, err := loginStartAction{}.Invoke(context.Background(), plugin.InvokeRequest{})
	require.NoError(t, err)
	require.Equal(t, "qr", res.Kind)

	var payload qrStartPayload
	require.NoError(t, json.Unmarshal(res.Payload, &payload))
	require.Equal(t, "qr", payload.Kind)
	require.True(t, strings.HasPrefix(payload.Image, "data:image/png;base64,"), "二维码要是 PNG data URL")
	require.Equal(t, "login.poll", payload.Poll.ActionID)
	require.Equal(t, "key-123", payload.Poll.Params["qrcodeKey"])
	require.Equal(t, 1500, payload.Poll.IntervalMs)
	require.Equal(t, "请用 B 站 App 扫码", payload.StatusMap["not_scanned"])
	require.Equal(t, "登录成功", payload.StatusMap["success"])
	require.Equal(t, "二维码已过期，请重试", payload.StatusMap["expired"])
	require.Equal(t, "登录失败", payload.StatusMap["error"])
}

// TestLoginPollStatusMap 覆盖 not_scanned / scanned / expired / success 四个状态。
func TestLoginPollStatusMap(t *testing.T) {
	const successPoll = `{"code":0,"data":{"code":0,"url":"https://passport.bilibili.com/login?SESSDATA=sess,1,abc&DedeUserID=42&sid=sid1"}}`
	cases := []struct {
		name       string
		poll       string
		wantStatus string
	}{
		{"not_scanned", `{"code":0,"data":{"code":86101}}`, "not_scanned"},
		{"scanned", `{"code":0,"data":{"code":86090}}`, "scanned"},
		{"expired", `{"code":0,"data":{"code":86038,"message":"二维码已失效"}}`, "expired"},
		{"success", successPoll, "success"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useBiliServer(t, `{}`, tc.poll)
			res, err := loginPollAction{}.Invoke(context.Background(), plugin.InvokeRequest{
				Params: map[string]any{"qrcodeKey": "key-123"},
			})
			require.NoError(t, err)
			require.Empty(t, res.Kind, "轮询结果不带 Kind")

			var head struct {
				Status string `json:"status"`
			}
			require.NoError(t, json.Unmarshal(res.Payload, &head))
			require.Equal(t, tc.wantStatus, head.Status)
		})
	}
}

// TestLoginPollSuccessCredentials 校验成功 payload 带站点凭证。
func TestLoginPollSuccessCredentials(t *testing.T) {
	useBiliServer(t, `{}`, `{"code":0,"data":{"code":0,"url":"https://passport.bilibili.com/login?SESSDATA=sess,1,abc&DedeUserID=42&sid=sid1"}}`)
	res, err := loginPollAction{}.Invoke(context.Background(), plugin.InvokeRequest{
		Params: map[string]any{"qrcodeKey": "key-123"},
	})
	require.NoError(t, err)

	var payload qrPollSuccessPayload
	require.NoError(t, json.Unmarshal(res.Payload, &payload))
	require.Equal(t, "success", payload.Status)
	require.Equal(t, "bilibili", payload.Credentials.Site)
	require.Contains(t, payload.Credentials.Values["cookie"], "SESSDATA=sess,1,abc")
	require.Contains(t, payload.Credentials.Values["cookie"], "DedeUserID=42")
}

// TestLoginPollExpiredMessage 校验过期态带回 message。
func TestLoginPollExpiredMessage(t *testing.T) {
	useBiliServer(t, `{}`, `{"code":0,"data":{"code":86038,"message":"二维码已失效"}}`)
	res, err := loginPollAction{}.Invoke(context.Background(), plugin.InvokeRequest{
		Params: map[string]any{"qrcodeKey": "key-123"},
	})
	require.NoError(t, err)
	var payload qrPollStatusPayload
	require.NoError(t, json.Unmarshal(res.Payload, &payload))
	require.Equal(t, "expired", payload.Status)
	require.Contains(t, payload.Message, "已失效")
}

// TestCookieClearInvoke 校验清除动作回 toast。
func TestCookieClearInvoke(t *testing.T) {
	res, err := cookieClearAction{}.Invoke(context.Background(), plugin.InvokeRequest{})
	require.NoError(t, err)
	require.Equal(t, "toast", res.Kind)
	require.Equal(t, "已清除", res.Message)
}
