package zhihucomments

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

// zhihuFixture 是一个可配置 scan_info 响应的 httptest 服务。
type zhihuFixture struct {
	scanStatus int
	scanBody   string
}

func useZhihuServer(t *testing.T, fx *zhihuFixture) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v3/account/api/login/qrcode", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"link":"https://www.zhihu.com/qr/tok","token":"tok-1"}`))
	})
	mux.HandleFunc("/api/v3/account/api/login/qrcode/tok-1/scan_info", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(fx.scanStatus)
		_, _ = w.Write([]byte(fx.scanBody))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	})
	srv := httptest.NewServer(mux)
	old := zhihuLogin
	zhihuLogin = newZhihuLoginService().WithBase(srv.URL)
	t.Cleanup(func() {
		zhihuLogin = old
		srv.Close()
	})
}

// startZhihuQR 跑一次 login.start，返回解析后的载荷。
func startZhihuQR(t *testing.T) qrStartPayload {
	t.Helper()
	res, err := loginStartAction{}.Invoke(context.Background(), plugin.InvokeRequest{})
	require.NoError(t, err)
	require.Equal(t, "qr", res.Kind)
	var payload qrStartPayload
	require.NoError(t, json.Unmarshal(res.Payload, &payload))
	return payload
}

// TestZhihuLoginStart 校验 login.start 的 image / poll / statusMap（含 risk_control 文案）。
func TestZhihuLoginStart(t *testing.T) {
	useZhihuServer(t, &zhihuFixture{scanStatus: 200, scanBody: `{}`})
	payload := startZhihuQR(t)

	require.Equal(t, "qr", payload.Kind)
	require.True(t, strings.HasPrefix(payload.Image, "data:image/png;base64,"), "二维码要是 PNG data URL")
	require.Equal(t, "login.poll", payload.Poll.ActionID)
	require.Equal(t, "tok-1", payload.Poll.Params["qrcodeKey"])
	require.Equal(t, 1500, payload.Poll.IntervalMs)
	require.Equal(t, "触发风控，请稍后再试或手动粘贴 Cookie", payload.StatusMap["risk_control"])
	require.Equal(t, "请用知乎 App 扫码", payload.StatusMap["not_scanned"])
	require.Equal(t, "登录成功", payload.StatusMap["success"])
}

// TestZhihuPollSuccess 覆盖成功状态与站点凭证。
func TestZhihuPollSuccess(t *testing.T) {
	useZhihuServer(t, &zhihuFixture{scanStatus: 200, scanBody: `{"logged_in":true,"z_c0":"zc0v"}`})
	startZhihuQR(t)

	res, err := loginPollAction{}.Invoke(context.Background(), plugin.InvokeRequest{
		Params: map[string]any{"qrcodeKey": "tok-1"},
	})
	require.NoError(t, err)

	var payload qrPollSuccessPayload
	require.NoError(t, json.Unmarshal(res.Payload, &payload))
	require.Equal(t, "success", payload.Status)
	require.Equal(t, "zhihu", payload.Credentials.Site)
	require.Contains(t, payload.Credentials.Values["cookie"], "z_c0")
}

// TestZhihuPollExpired 覆盖二维码过期（scan_info 404）。
func TestZhihuPollExpired(t *testing.T) {
	useZhihuServer(t, &zhihuFixture{scanStatus: 404, scanBody: `not found`})
	startZhihuQR(t)

	res, err := loginPollAction{}.Invoke(context.Background(), plugin.InvokeRequest{
		Params: map[string]any{"qrcodeKey": "tok-1"},
	})
	require.NoError(t, err)
	var payload qrPollStatusPayload
	require.NoError(t, json.Unmarshal(res.Payload, &payload))
	require.Equal(t, "expired", payload.Status)
}

// TestZhihuPollRiskControl 覆盖 403 风控：status=risk_control 且带回 message/redirect。
func TestZhihuPollRiskControl(t *testing.T) {
	useZhihuServer(t, &zhihuFixture{
		scanStatus: 403,
		scanBody:   `{"error":{"code":40352,"message":"系统监测到您的网络环境存在异常","redirect":"https://www.zhihu.com/account/unhuman?type=S6E3V1"}}`,
	})
	startZhihuQR(t)

	res, err := loginPollAction{}.Invoke(context.Background(), plugin.InvokeRequest{
		Params: map[string]any{"qrcodeKey": "tok-1"},
	})
	require.NoError(t, err)
	var payload qrPollStatusPayload
	require.NoError(t, json.Unmarshal(res.Payload, &payload))
	require.Equal(t, "risk_control", payload.Status)
	require.Contains(t, payload.Message, "网络环境存在异常")
	require.Contains(t, payload.Redirect, "/account/unhuman")
}

// TestZhihuCookieClear 校验清除动作回 toast。
func TestZhihuCookieClear(t *testing.T) {
	res, err := cookieClearAction{}.Invoke(context.Background(), plugin.InvokeRequest{})
	require.NoError(t, err)
	require.Equal(t, "toast", res.Kind)
	require.Equal(t, "已清除", res.Message)
}
