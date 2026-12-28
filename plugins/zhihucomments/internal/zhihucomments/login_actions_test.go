package zhihucomments

import (
	"context"
	"encoding/base64"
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
	// tokens 按次返回的二维码 token；空 = 每次 tok-1。
	tokens []string
	// verifyHandler 安全验证接口的断言/响应钩子。
	verifyHandler func(w http.ResponseWriter, r *http.Request)
}

func useZhihuServer(t *testing.T, fx *zhihuFixture) *httptest.Server {
	t.Helper()
	var tokenCalls int
	nextToken := func() string {
		if len(fx.tokens) > 0 {
			idx := tokenCalls
			if idx >= len(fx.tokens) {
				idx = len(fx.tokens) - 1
			}
			tokenCalls++
			return fx.tokens[idx]
		}
		return "tok-1"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/signin", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "_xsrf", Value: "testxsrf", Path: "/"})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	})
	mux.HandleFunc("/api/v3/account/api/login/qrcode", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		tok := nextToken()
		_, _ = w.Write([]byte(`{"link":"https://www.zhihu.com/qr/` + tok + `","token":"` + tok + `"}`))
	})
	mux.HandleFunc("/api/v3/account/api/login/qrcode/tok-1/scan_info", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(fx.scanStatus)
		_, _ = w.Write([]byte(fx.scanBody))
	})
	mux.HandleFunc("/api/v3/account/api/login/qrcode/tok-2/scan_info", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	})
	mux.HandleFunc("/api/v4/verify_ok", func(w http.ResponseWriter, r *http.Request) {
		if fx.verifyHandler != nil {
			fx.verifyHandler(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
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
	return srv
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
	require.Equal(t, "触发风控，请完成安全验证后继续扫码", payload.StatusMap["risk_control"])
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

// TestZhihuPollRiskControl 覆盖 403 风控：status=risk_control 且带回 message/redirect/内嵌验证描述。
func TestZhihuPollRiskControl(t *testing.T) {
	srv := useZhihuServer(t, &zhihuFixture{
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
	require.NotNil(t, payload.Verify)
	require.Equal(t, "login.verify", payload.Verify.ActionID)
	require.Equal(t, "login.resume", payload.Verify.ResumeActionID)
	require.Equal(t, srv.URL, payload.Verify.Origin)
	require.Equal(t, "/account/unhuman", payload.Verify.EntryPath)
	require.Equal(t, "tok-1", payload.Verify.Params["qrcodeKey"])
	require.Contains(t, payload.Verify.AllowedPathPrefixes, "/api/")
	require.Contains(t, payload.Verify.SuccessTexts, "验证成功")
}

// TestZhihuVerifyProxyAndResume 验证代理动作：用同一二维码会话 jar 访问上游、带浏览器签名头、
// 拒绝站外 origin/路径；验证完成后 login.resume 复用同一 jar 拉起新二维码。
func TestZhihuVerifyProxyAndResume(t *testing.T) {
	var gotPath, gotMethod, gotSig, gotXSrf, gotBody string
	fx := &zhihuFixture{
		scanStatus: 403,
		scanBody:   `{"error":{"message":"risk","redirect":"/account/unhuman?type=S6E3V1"}}`,
		tokens:     []string{"tok-1", "tok-2"},
		verifyHandler: func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.RequestURI()
			gotMethod = r.Method
			gotSig = r.Header.Get("X-Zse-96")
			gotXSrf = r.Header.Get("X-Xsrftoken")
			buf := make([]byte, 64)
			n, _ := r.Body.Read(buf)
			gotBody = string(buf[:n])
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Set-Cookie", "z_c0=verified; Path=/")
			_, _ = w.Write([]byte(`{"verified":true}`))
		},
	}
	srv := useZhihuServer(t, fx)
	startZhihuQR(t)

	res, err := loginVerifyAction{}.Invoke(context.Background(), plugin.InvokeRequest{
		Params: map[string]any{
			"qrcodeKey": "tok-1",
			"request": map[string]any{
				"url":        srv.URL + "/api/v4/verify_ok?x=1",
				"method":     "POST",
				"headers":    map[string]any{"x-zse-96": "sig-96", "content-type": "application/json"},
				"bodyBase64": "eyJhIjoxfQ==",
			},
		},
	})
	require.NoError(t, err)
	require.Equal(t, "loginVerifyResponse", res.Kind)
	var payload verifyResponsePayload
	require.NoError(t, json.Unmarshal(res.Payload, &payload))
	require.Equal(t, 200, payload.Status)
	require.Equal(t, "application/json; charset=utf-8", payload.ContentType)
	require.Equal(t, "base64", payload.BodyEncoding)
	decoded, err := base64.StdEncoding.DecodeString(payload.Body)
	require.NoError(t, err)
	require.Equal(t, `{"verified":true}`, string(decoded))
	require.Equal(t, "/api/v4/verify_ok?x=1", gotPath)
	require.Equal(t, "POST", gotMethod)
	require.Equal(t, "sig-96", gotSig)
	require.Equal(t, "testxsrf", gotXSrf, "应带上同一二维码会话 jar 里的 _xsrf")
	require.Equal(t, `{"a":1}`, gotBody)

	// 站外 origin / 非白名单路径一律拒绝。
	_, err = loginVerifyAction{}.Invoke(context.Background(), plugin.InvokeRequest{
		Params: map[string]any{
			"qrcodeKey": "tok-1",
			"request":   map[string]any{"url": "https://evil.example/api/v4/x", "method": "GET", "headers": map[string]any{}},
		},
	})
	require.Error(t, err)
	_, err = loginVerifyAction{}.Invoke(context.Background(), plugin.InvokeRequest{
		Params: map[string]any{
			"qrcodeKey": "tok-1",
			"request":   map[string]any{"url": srv.URL + "/evil/path", "method": "GET", "headers": map[string]any{}},
		},
	})
	require.Error(t, err)
	_, err = loginVerifyAction{}.Invoke(context.Background(), plugin.InvokeRequest{
		Params: map[string]any{
			"qrcodeKey": "tok-1",
			"request":   map[string]any{"url": srv.URL + "/api/%2e%2e/evil", "method": "GET", "headers": map[string]any{}},
		},
	})
	require.Error(t, err)

	// 续扫：复用同一 cookie jar 拉起新的二维码 token。
	res, err = loginResumeAction{}.Invoke(context.Background(), plugin.InvokeRequest{
		Params: map[string]any{"qrcodeKey": "tok-1"},
	})
	require.NoError(t, err)
	require.Equal(t, "qr", res.Kind)
	var resumed qrStartPayload
	require.NoError(t, json.Unmarshal(res.Payload, &resumed))
	require.Equal(t, "tok-2", resumed.Poll.Params["qrcodeKey"])
	require.True(t, strings.HasPrefix(resumed.Image, "data:image/png;base64,"))
}

// TestZhihuCookieClear 校验清除动作回 toast。
func TestZhihuCookieClear(t *testing.T) {
	res, err := cookieClearAction{}.Invoke(context.Background(), plugin.InvokeRequest{})
	require.NoError(t, err)
	require.Equal(t, "toast", res.Kind)
	require.Equal(t, "已清除", res.Message)
}

func TestZhihuVerifyPathValidation(t *testing.T) {
	// 查询串里的编码斜杠（captcha sessionId 常带 %2F）允许；路径里的编码斜杠/点仍拒绝。
	require.True(t, validZhihuVerifyPath("/api/v1/captcha/js?sessionId=abc%2Fdef&x=1"))
	require.True(t, zhihuVerifyPathAllowed("/api/v1/captcha/js?sessionId=abc%2Fdef"))
	require.False(t, validZhihuVerifyPath("/api/%2fbad"))
	require.False(t, validZhihuVerifyPath("/api/%2ebad"))
	require.False(t, validZhihuVerifyPath("/api/v1/captcha/../secret"))
}
