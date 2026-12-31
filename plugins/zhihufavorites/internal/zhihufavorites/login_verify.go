package zhihufavorites

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

// 内嵌安全验证（宿主代理壳 + 插件动作）：
// 宿主在二维码轮询得到 risk_control 时，按 verify 描述给弹窗内嵌一个同源代理 iframe；
// 代理把页面与接口请求转给 login.verify 动作，本插件用该二维码会话的 cookie jar 去访问知乎。
// 验证通过后的 cookie 落在同一个 jar 里，宿主随后调 login.resume 续扫，新二维码即可直接扫码登录。

const zhihuVerifyEntryFallback = "/account/unhuman"

// zhihuVerifyAllowedPrefixes 约束代理只能访问知乎站内安全验证相关路径，避免变成任意 URL 代理。
var zhihuVerifyAllowedPrefixes = []string{
	"/account/",
	"/api/",
	"/antispam/",
	"/zbst/",
	"/udid",
	"/sc-profiler",
	"/favicon.ico",
}

// qrVerifySpec 随 risk_control 轮询结果下发给宿主的内嵌验证描述。
type qrVerifySpec struct {
	ActionID            string         `json:"actionId"`
	ResumeActionID      string         `json:"resumeActionId"`
	Params              map[string]any `json:"params,omitempty"`
	Origin              string         `json:"origin"`
	AllowedOrigins      []string       `json:"allowedOrigins,omitempty"`
	EntryPath           string         `json:"entryPath,omitempty"`
	AllowedPathPrefixes []string       `json:"allowedPathPrefixes,omitempty"`
	SuccessTexts        []string       `json:"successTexts,omitempty"`
}

// newZhihuVerifySpec 按轮询得到的 redirect 拼验证描述（入口路径尽量沿用知乎给的跳转地址）。
func newZhihuVerifySpec(key, redirect string) *qrVerifySpec {
	return &qrVerifySpec{
		ActionID:            "login.verify",
		ResumeActionID:      "login.resume",
		Params:              map[string]any{"qrcodeKey": key},
		Origin:              strings.TrimRight(zhihuLogin.base, "/"),
		AllowedOrigins:      []string{"https://captcha.zhihu.com"},
		EntryPath:           zhihuVerifyEntryPath(zhihuLogin.base, redirect),
		AllowedPathPrefixes: append([]string(nil), zhihuVerifyAllowedPrefixes...),
		SuccessTexts:        []string{"验证成功", "验证通过"},
	}
}

// zhihuVerifyEntryPath 从 redirect 里抽验证页路径（同源绝对地址或根相对路径；非法/空回落默认入口）。
func zhihuVerifyEntryPath(base, redirect string) string {
	redirect = strings.TrimSpace(redirect)
	if redirect == "" {
		return zhihuVerifyEntryFallback
	}
	if parsed, err := url.Parse(redirect); err == nil && parsed.IsAbs() {
		baseURL, baseErr := url.Parse(base)
		if baseErr == nil && strings.EqualFold(parsed.Host, baseURL.Host) {
			path := parsed.RequestURI()
			if validZhihuVerifyPath(path) {
				return path
			}
		}
		return zhihuVerifyEntryFallback
	}
	if validZhihuVerifyPath(redirect) {
		return redirect
	}
	return zhihuVerifyEntryFallback
}

func validZhihuVerifyPath(pathAndQuery string) bool {
	if pathAndQuery == "" || !strings.HasPrefix(pathAndQuery, "/") || strings.HasPrefix(pathAndQuery, "//") {
		return false
	}
	path := pathAndQuery
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	if strings.Contains(path, "..") || strings.Contains(path, "\\") {
		return false
	}
	// 编码点/斜杠只限制在路径部分；查询串里常有 sessionId 等带 %2F 的合法参数。
	lowerPath := strings.ToLower(path)
	if strings.Contains(lowerPath, "%2e") || strings.Contains(lowerPath, "%2f") || strings.Contains(lowerPath, "%5c") {
		return false
	}
	for _, r := range pathAndQuery {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// zhihuVerifyPathAllowed 约束代理只能访问知乎站内页面与接口。
func zhihuVerifyPathAllowed(pathAndQuery string) bool {
	if !validZhihuVerifyPath(pathAndQuery) {
		return false
	}
	path := pathAndQuery
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	for _, prefix := range zhihuVerifyAllowedPrefixes {
		trimmed := strings.TrimSuffix(prefix, "/")
		if path == trimmed || strings.HasPrefix(path, trimmed+"/") {
			return true
		}
	}
	return false
}

type zhihuVerifyProxyResponse struct {
	Status      int
	ContentType string
	Location    string
	Body        []byte
}

// verifyOriginAllowed 限定验证代理只能访问知乎主站与验证码子域（避免变成任意 URL 代理）。
func (s *zhihuLoginService) verifyOriginAllowed(u *url.URL) bool {
	if u == nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return false
	}
	base, err := url.Parse(s.base)
	if err != nil {
		return false
	}
	if strings.EqualFold(u.Scheme, base.Scheme) && strings.EqualFold(u.Host, base.Host) {
		return true
	}
	return strings.EqualFold(base.Host, "www.zhihu.com") &&
		strings.EqualFold(u.Scheme, "https") && strings.EqualFold(u.Host, "captcha.zhihu.com")
}

// ProxyVerify 用指定二维码会话的 cookie jar 代理一次知乎主站安全验证请求。
func (s *zhihuLoginService) ProxyVerify(ctx context.Context, key, method, pathAndQuery string, headers map[string]string, body []byte) (*zhihuVerifyProxyResponse, error) {
	return s.ProxyVerifyURL(ctx, key, method, s.base+pathAndQuery, headers, body)
}

// ProxyVerifyURL 用指定二维码会话的 cookie jar 代理一次安全验证请求（主站或 captcha 子域）。
func (s *zhihuLoginService) ProxyVerifyURL(ctx context.Context, key, method, rawURL string, headers map[string]string, body []byte) (*zhihuVerifyProxyResponse, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, fmt.Errorf("%w: empty qrcode key", errZhihuLoginFailed)
	}
	session := s.getSession(key)
	if session == nil {
		return nil, fmt.Errorf("%w: qrcode session not found or expired", errZhihuLoginFailed)
	}
	target, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || !s.verifyOriginAllowed(target) {
		return nil, fmt.Errorf("%w: verify url origin not allowed", errZhihuLoginFailed)
	}
	pathAndQuery := target.RequestURI()
	if !zhihuVerifyPathAllowed(pathAndQuery) {
		return nil, fmt.Errorf("%w: path not allowed", errZhihuLoginFailed)
	}
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		method = http.MethodGet
	}
	var reader io.Reader
	if len(body) > 0 {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target.String(), reader)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errZhihuLoginFailed, err)
	}
	setZhihuHeaders(req, s.jarCookie(session.client, "/", "_xsrf"))
	req.Header.Set("Referer", s.base+"/account/unhuman")
	// 透传浏览器页面生成/携带的知乎请求头（x-zse-96 签名、x-zse-93、xsrf、fetch 元信息等）。
	for name, value := range headers {
		lower := strings.ToLower(strings.TrimSpace(name))
		if lower == "" || value == "" {
			continue
		}
		switch {
		case lower == "content-type" || lower == "accept" || lower == "accept-language":
			req.Header.Set(lower, value)
		case strings.HasPrefix(lower, "x-") || strings.HasPrefix(lower, "sec-"):
			if lower == "x-real-ip" || lower == "x-original-url" || lower == "x-rewrite-url" || strings.HasPrefix(lower, "x-forwarded-") {
				continue
			}
			req.Header.Set(lower, value)
		}
	}
	resp, err := session.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errZhihuLoginFailed, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errZhihuLoginFailed, err)
	}
	return &zhihuVerifyProxyResponse{
		Status:      resp.StatusCode,
		ContentType: resp.Header.Get("Content-Type"),
		Location:    resp.Header.Get("Location"),
		Body:        data,
	}, nil
}

type verifyResponsePayload struct {
	Status       int    `json:"status"`
	ContentType  string `json:"contentType"`
	Location     string `json:"location,omitempty"`
	Body         string `json:"body"`
	BodyEncoding string `json:"bodyEncoding,omitempty"`
}

// loginVerifyAction 宿主验证代理调用的内部动作（不经 settings 界面直调，只由宿主代理壳转发）。
type loginVerifyAction struct{}

func (loginVerifyAction) ID() string             { return "login.verify" }
func (loginVerifyAction) Label() string          { return "代理安全验证请求" }
func (loginVerifyAction) Fields() []plugin.Field { return nil }

func (loginVerifyAction) Execute(context.Context, plugin.ActionRequest) error {
	return errors.New("login.verify 只由宿主内嵌验证代理调用")
}

func (loginVerifyAction) Invoke(ctx context.Context, req plugin.InvokeRequest) (plugin.InvokeResult, error) {
	key, _ := req.Params["qrcodeKey"].(string)
	requestMap, ok := req.Params["request"].(map[string]any)
	if !ok {
		return plugin.InvokeResult{}, errors.New("missing verify request")
	}
	rawURL, _ := requestMap["url"].(string)
	method, _ := requestMap["method"].(string)
	bodyB64, _ := requestMap["bodyBase64"].(string)
	var body []byte
	if bodyB64 != "" {
		var err error
		body, err = base64.StdEncoding.DecodeString(bodyB64)
		if err != nil {
			return plugin.InvokeResult{}, errors.New("invalid verify body")
		}
	}
	headers := map[string]string{}
	if rawHeaders, ok := requestMap["headers"].(map[string]any); ok {
		for name, value := range rawHeaders {
			if s, ok := value.(string); ok {
				headers[name] = s
			}
		}
	}
	resp, err := zhihuLogin.ProxyVerifyURL(ctx, key, method, rawURL, headers, body)
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	payload, err := json.Marshal(verifyResponsePayload{
		Status:       resp.Status,
		ContentType:  resp.ContentType,
		Location:     resp.Location,
		Body:         base64.StdEncoding.EncodeToString(resp.Body),
		BodyEncoding: "base64",
	})
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	return plugin.InvokeResult{Kind: "loginVerifyResponse", Payload: payload}, nil
}

// loginResumeAction 验证通过后用同一个 cookie jar 重新拉起二维码，返回新的 qr 首屏载荷。
type loginResumeAction struct{}

func (loginResumeAction) ID() string             { return "login.resume" }
func (loginResumeAction) Label() string          { return "续扫登录二维码" }
func (loginResumeAction) Fields() []plugin.Field { return nil }

func (loginResumeAction) Execute(context.Context, plugin.ActionRequest) error {
	return errors.New("login.resume 只由宿主内嵌验证流程调用")
}

func (loginResumeAction) Invoke(ctx context.Context, req plugin.InvokeRequest) (plugin.InvokeResult, error) {
	key, _ := req.Params["qrcodeKey"].(string)
	_, newKey, image, err := zhihuLogin.ResumeQRCode(ctx, key)
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	payload, err := marshalPayload(qrStartPayload{
		Kind:  "qr",
		Image: image,
		Poll: qrPollSpec{
			ActionID:   "login.poll",
			Params:     map[string]any{"qrcodeKey": newKey},
			IntervalMs: 1500,
		},
		StatusMap: zhihuStatusMap,
	})
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	return plugin.InvokeResult{Kind: "qr", Payload: payload}, nil
}

var (
	_ plugin.Action  = loginVerifyAction{}
	_ plugin.Action  = loginResumeAction{}
	_ plugin.Invoker = loginVerifyAction{}
	_ plugin.Invoker = loginResumeAction{}
)
