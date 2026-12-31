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
	"net/http/cookiejar"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/skip2/go-qrcode"
)

// 知乎扫码登录的常量。
//
// 知乎网页端登录走「扫码」这条：拉起登录二维码 -> 用户用知乎 App 扫 -> 轮询 scan_info。
// 与 B 站不同，知乎接口要靠 Web 会话 cookie（_xsrf / d_c0）配合，且 d_c0 是后续
// x-zse-96 签名（发评论等）必须的，所以一个二维码对应一份独立的 cookie jar，全程复用。
const (
	zhihuBaseURL   = "https://www.zhihu.com"
	zhihuDesktopUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/122.0.0.0 Safari/537.36"

	// zhihuSessionTTL 是一个二维码会话（cookie jar）在内存里的保留时长。
	// 留足 10 分钟：触发安全验证时用户要在内嵌验证页停留一会儿，验证完还要用同一 jar 续扫。
	zhihuSessionTTL = 10 * time.Minute
)

// errZhihuLoginFailed 汇总知乎登录服务层的错误。
var errZhihuLoginFailed = errors.New("zhihu login service failed")

// zhihuLoginService 用知乎网页端扫码登录换取 Cookie。
//
// 每个 CreateQRCode 建一个带独立 cookie jar 的 http.Client，预取 _xsrf/Web 会话后
// 拉起二维码，并把这个会话按 token 存进内存 map（mutex + TTL），供 PollQRCode 复用
// 同一份会话。这样扫码前后的 cookie 才连贯，成功时才能拿到 z_c0 / d_c0。
//
// 刻意不 import 宿主的 network.ClientFactory：插件是独立进程，用标准 net/http + cookiejar。
type zhihuLoginService struct {
	base string

	mu       sync.Mutex
	sessions map[string]*zhihuLoginSession
}

type zhihuLoginSession struct {
	client    *http.Client
	createdAt time.Time
}

func newZhihuLoginService() *zhihuLoginService {
	return &zhihuLoginService{
		base:     zhihuBaseURL,
		sessions: make(map[string]*zhihuLoginSession),
	}
}

// WithBase 只给单测用，把 base 指到本地 fixture server。
func (s *zhihuLoginService) WithBase(base string) *zhihuLoginService {
	s.base = strings.TrimRight(base, "/")
	return s
}

// newSessionClient 建一个带独立 cookie jar 的会话客户端。
func (s *zhihuLoginService) newSessionClient() *http.Client {
	client := &http.Client{Timeout: 15 * time.Second}
	if jar, err := cookiejar.New(nil); err == nil {
		client.Jar = jar
	}
	return client
}

// setZhihuHeaders 是知乎接口需要的桌面端登录头。
func setZhihuHeaders(req *http.Request, xsrf string) {
	req.Header.Set("User-Agent", zhihuDesktopUA)
	req.Header.Set("Origin", "https://www.zhihu.com")
	req.Header.Set("Referer", "https://www.zhihu.com/signin?next=%2F")
	req.Header.Set("x-requested-with", "fetch")
	req.Header.Set("content-type", "application/json;charset=UTF-8")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	// sec-ch-ua 客户端提示：缺了更容易被知乎反爬判成脚本（对齐参考实现的桌面头）。
	req.Header.Set("sec-ch-ua", `"Not:A-Brand";v="99", "Google Chrome";v="145", "Chromium";v="145"`)
	req.Header.Set("sec-ch-ua-mobile", "?0")
	req.Header.Set("sec-ch-ua-platform", `"Windows"`)
	if xsrf != "" {
		req.Header.Set("x-xsrftoken", xsrf)
	}
}

// do 发一个请求并读回响应体（限 1MB）。extra 用来临时补充请求头；cookie 由 client.Jar 自动收发。
func (s *zhihuLoginService) do(ctx context.Context, client *http.Client, method, endpoint, body string, extra map[string]string) (*http.Response, []byte, error) {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, nil, err
	}
	setZhihuHeaders(req, extra["x-xsrftoken"])
	for k, v := range extra {
		if k == "x-xsrftoken" {
			continue
		}
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp, nil, err
	}
	return resp, data, nil
}

// jarCookie 从会话 jar 里取某个 cookie 的值（按 base+path 匹配域）。
func (s *zhihuLoginService) jarCookie(client *http.Client, path, name string) string {
	if client.Jar == nil {
		return ""
	}
	u, err := url.Parse(s.base + path)
	if err != nil {
		return ""
	}
	for _, c := range client.Jar.Cookies(u) {
		if c.Name == name {
			return c.Value
		}
	}
	return ""
}

// prefetchZhihuSession 尽力预取 Web 会话 cookie 与 _xsrf，任何一步失败都不阻断主流程。
func (s *zhihuLoginService) prefetchZhihuSession(ctx context.Context, client *http.Client) {
	_, _, _ = s.do(ctx, client, http.MethodGet, s.base+"/signin?next=%2F", "", nil)
	_, _, _ = s.do(ctx, client, http.MethodPost, s.base+"/udid", "{}", map[string]string{
		"x-xsrftoken": s.jarCookie(client, "/", "_xsrf"),
	})
	_, _, _ = s.do(ctx, client, http.MethodGet, s.base+"/api/v3/oauth/captcha/v2?type=captcha_sign_in", "", nil)
}

// CreateQRCode 拉起知乎登录二维码并返回 (link, token, imageDataURL)。
//
// link 是要渲染成二维码的字符串，token 是轮询 key（也是后续 qrcodeKey）。
func (s *zhihuLoginService) CreateQRCode(ctx context.Context) (link string, key string, imageDataURL string, err error) {
	client := s.newSessionClient()
	link, key, imageDataURL, err = s.createQRCodeWithClient(ctx, client)
	if err != nil {
		return "", "", "", err
	}
	// 会话入库：token -> 带 jar 的 client，供 PollQRCode / ProxyVerify 复用同一会话
	s.storeSession(key, client)
	return link, key, imageDataURL, nil
}

// ResumeQRCode 在用户完成知乎安全验证后，复用同一个会话 cookie jar 重新拉起二维码。
//
// 与 CreateQRCode 的区别只在客户端：沿用旧会话的 client（验证通过后的 cookie 都在 jar 里），
// 重新预取 + 拉码，再把新 token 指向同一个 client；旧 token 随即失效。
func (s *zhihuLoginService) ResumeQRCode(ctx context.Context, key string) (link string, newKey string, imageDataURL string, err error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", "", "", fmt.Errorf("%w: empty qrcode key", errZhihuLoginFailed)
	}
	session := s.getSession(key)
	if session == nil {
		return "", "", "", fmt.Errorf("%w: qrcode session not found or expired", errZhihuLoginFailed)
	}
	link, newKey, imageDataURL, err = s.createQRCodeWithClient(ctx, session.client)
	if err != nil {
		return "", "", "", err
	}
	s.storeSession(newKey, session.client)
	s.deleteSession(key)
	return link, newKey, imageDataURL, nil
}

func (s *zhihuLoginService) createQRCodeWithClient(ctx context.Context, client *http.Client) (link, key, imageDataURL string, err error) {
	// 1) 预取会话 cookie / _xsrf（尽力而为；续扫时也能刷新验证后的 cookie）
	s.prefetchZhihuSession(ctx, client)

	// 2) 拉起二维码
	resp, data, err := s.do(ctx, client, http.MethodPost, s.base+"/api/v3/account/api/login/qrcode", "{}", map[string]string{
		"x-xsrftoken": s.jarCookie(client, "/", "_xsrf"),
	})
	if err != nil {
		return "", "", "", fmt.Errorf("%w: %v", errZhihuLoginFailed, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", "", fmt.Errorf("%w: login qrcode http status %d", errZhihuLoginFailed, resp.StatusCode)
	}
	link, key = parseZhihuQRCode(data)
	if link == "" || key == "" {
		return "", "", "", fmt.Errorf("%w: missing link/token (body=%s)", errZhihuLoginFailed, truncateBody(data, 200))
	}
	png, err := qrcode.Encode(link, qrcode.Medium, 256)
	if err != nil {
		return "", "", "", fmt.Errorf("%w: qr encode: %v", errZhihuLoginFailed, err)
	}
	return link, key, "data:image/png;base64," + base64.StdEncoding.EncodeToString(png), nil
}

// PollQRCode 轮询扫码状态，返回 (status, cookie, message, redirect)。
//
// status ∈ not_scanned | scanned | success | expired | risk_control | error。
// 知乎反爬/风控（HTTP 403，常见 code=40352「网络环境存在异常」）单独回 risk_control，
// 并带回 redirect（安全验证跳转地址），绝不能误报成「二维码已过期」。
func (s *zhihuLoginService) PollQRCode(ctx context.Context, key string) (status, cookie, message, redirect string, err error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", "", "", "", fmt.Errorf("%w: empty qrcode key", errZhihuLoginFailed)
	}
	session := s.getSession(key)
	if session == nil {
		return "expired", "", "qrcode session not found or expired", "", nil
	}
	client := session.client

	endpoint := s.base + "/api/v3/account/api/login/qrcode/" + url.PathEscape(key) + "/scan_info"
	resp, data, err := s.do(ctx, client, http.MethodGet, endpoint, "", map[string]string{
		"x-zse-93":         "101_3_3.0",
		"x-requested-with": "fetch",
		"Accept":           "*/*",
		"sec-fetch-dest":   "empty",
		"sec-fetch-mode":   "cors",
		"sec-fetch-site":   "same-origin",
	})
	if err != nil {
		return "", "", "", "", fmt.Errorf("%w: %v", errZhihuLoginFailed, err)
	}
	if resp.StatusCode == http.StatusForbidden {
		msg, redirectURL := parseZhihuRiskControl(data)
		if msg == "" {
			msg = "知乎风控：当前网络环境需要安全验证，请改用「粘贴 Cookie」登录，或给知乎配置干净的代理后重试。"
		}
		return "risk_control", "", msg, redirectURL, nil
	}
	if resp.StatusCode == http.StatusNotFound {
		return "expired", "", "scan_info http status 404", "", nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "error", "", fmt.Sprintf("scan_info http status %d", resp.StatusCode), "", nil
	}

	status, jsonCookie, message := parseZhihuScanInfo(data)
	if status != "success" {
		return status, "", message, "", nil
	}

	finalCookie := s.finalizeZhihuCookie(ctx, client, jsonCookie)
	s.deleteSession(key)
	return "success", finalCookie, "", "", nil
}

// parseZhihuRiskControl 从 403 风控响应里抽 message 与安全验证跳转地址。
func parseZhihuRiskControl(body []byte) (message, redirect string) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return "", ""
	}
	em, ok := m["error"]
	if !ok {
		return "", ""
	}
	var e map[string]json.RawMessage
	if json.Unmarshal(em, &e) != nil {
		return "", ""
	}
	return rawString(e, "message", "msg"), rawString(e, "redirect", "redirect_url", "redirectUrl")
}

// finalizeZhihuCookie 成功后再补一次首页与 /api/v4/me，拿到 d_c0 / _xsrf 并合并所有 cookie。
func (s *zhihuLoginService) finalizeZhihuCookie(ctx context.Context, client *http.Client, jsonCookie string) string {
	_, _, _ = s.do(ctx, client, http.MethodGet, s.base+"/", "", nil)
	_, _, _ = s.do(ctx, client, http.MethodGet, s.base+"/api/v4/me", "", nil)

	merged := make(map[string]string)
	for k, v := range parseCookieString(jsonCookie) {
		if v != "" {
			merged[k] = v
		}
	}
	if client.Jar != nil {
		if u, err := url.Parse(s.base + "/"); err == nil {
			for _, c := range client.Jar.Cookies(u) {
				if c.Name != "" && c.Value != "" {
					merged[c.Name] = c.Value
				}
			}
		}
	}
	return joinZhihuCookie(merged)
}

func (s *zhihuLoginService) storeSession(key string, client *http.Client) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, v := range s.sessions {
		if now.Sub(v.createdAt) > zhihuSessionTTL {
			delete(s.sessions, k)
		}
	}
	s.sessions[key] = &zhihuLoginSession{client: client, createdAt: now}
}

func (s *zhihuLoginService) getSession(key string) *zhihuLoginSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[key]
	if !ok {
		return nil
	}
	if time.Since(session.createdAt) > zhihuSessionTTL {
		delete(s.sessions, key)
		return nil
	}
	return session
}

func (s *zhihuLoginService) deleteSession(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, key)
}

// parseZhihuQRCode 宽容解析拉起二维码的响应：token 兼容 qrcode_token，link 兼容 link/url，且允许被包在 data 里。
func parseZhihuQRCode(body []byte) (link, token string) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return "", ""
	}
	link = rawString(m, "link", "url", "qrcode")
	token = rawString(m, "token", "qrcode_token")
	if link == "" || token == "" {
		if dataRaw, ok := m["data"]; ok {
			var nested map[string]json.RawMessage
			if json.Unmarshal(dataRaw, &nested) == nil {
				if link == "" {
					link = rawString(nested, "link", "url", "qrcode")
				}
				if token == "" {
					token = rawString(nested, "token", "qrcode_token")
				}
			}
		}
	}
	return link, token
}

// parseZhihuScanInfo 宽容解析 scan_info 响应，判定扫码状态并抽出 JSON 里的 cookie。
func parseZhihuScanInfo(body []byte) (status string, cookie string, message string) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return "not_scanned", "", ""
	}

	message = rawString(m, "message", "msg")
	if errRaw, ok := m["error"]; ok && len(bytes.TrimSpace(errRaw)) > 0 && !bytes.Equal(bytes.TrimSpace(errRaw), []byte("null")) {
		var em map[string]json.RawMessage
		if json.Unmarshal(errRaw, &em) == nil {
			if msg := rawString(em, "message", "msg"); msg != "" {
				message = msg
			}
		}
	}

	cookies := extractZhihuCookies(m)

	loginStatus := strings.ToUpper(strings.TrimSpace(rawString(m, "login_status", "loginStatus")))
	successStatus := map[string]bool{
		"CONFIRMED": true, "LOGIN_SUCCESS": true, "SUCCESS": true, "OK": true, "LOGGED_IN": true,
	}
	expiredStatus := map[string]bool{
		"EXPIRED": true, "QR_CODE_EXPIRED": true, "LOGIN_EXPIRED": true,
	}

	if rawBool(m, "logged_in", "loggedIn") ||
		rawBool(m, "success", "is_success", "isSuccess") ||
		rawString(m, "userId", "user_id") != "" ||
		rawString(m, "access_token", "accessToken") != "" ||
		successStatus[loginStatus] ||
		cookies["z_c0"] != "" {
		return "success", joinZhihuCookie(cookies), message
	}

	statusNum, hasStatus := rawInt(m, "status", "code")
	if expiredStatus[loginStatus] {
		return "expired", "", message
	}
	if hasStatus && statusNum == 2 {
		return "expired", "", message
	}
	if hasStatus && statusNum == 1 {
		return "scanned", "", message
	}
	return "not_scanned", "", message
}

// extractZhihuCookies 从 scan_info 的 JSON 里抽 cookie：cookie 串、cookies（串/对象/数组）、z_c0/d_c0/_xsrf 直给字段。
func extractZhihuCookies(m map[string]json.RawMessage) map[string]string {
	out := make(map[string]string)
	if raw, ok := m["cookie"]; ok {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			for k, v := range parseCookieString(s) {
				out[k] = v
			}
		}
	}
	if raw, ok := m["cookies"]; ok {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			for k, v := range parseCookieString(s) {
				out[k] = v
			}
		} else {
			var obj map[string]string
			if json.Unmarshal(raw, &obj) == nil {
				for k, v := range obj {
					if v != "" {
						out[k] = v
					}
				}
			} else {
				var arr []struct {
					Name  string `json:"name"`
					Value string `json:"value"`
				}
				if json.Unmarshal(raw, &arr) == nil {
					for _, c := range arr {
						if c.Name != "" && c.Value != "" {
							out[c.Name] = c.Value
						}
					}
				}
			}
		}
	}
	for _, k := range []string{"z_c0", "d_c0", "_xsrf"} {
		if v := rawString(m, k); v != "" {
			out[k] = v
		}
	}
	return out
}

// parseCookieString 把 "k=v; k2=v2" 解析成 map。
func parseCookieString(s string) map[string]string {
	out := make(map[string]string)
	for _, part := range strings.Split(s, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k != "" && v != "" {
			out[k] = v
		}
	}
	return out
}

// joinZhihuCookie 把 cookie map 拼成请求头格式，z_c0/d_c0/_xsrf 优先在前，其余按字母序。
func joinZhihuCookie(m map[string]string) string {
	preferred := []string{"z_c0", "d_c0", "_xsrf"}
	seen := make(map[string]bool, len(m))
	parts := make([]string, 0, len(m))
	for _, k := range preferred {
		if v := m[k]; v != "" {
			parts = append(parts, k+"="+v)
			seen[k] = true
		}
	}
	rest := make([]string, 0, len(m))
	for k, v := range m {
		if v == "" || seen[k] {
			continue
		}
		rest = append(rest, k)
	}
	sort.Strings(rest)
	for _, k := range rest {
		parts = append(parts, k+"="+m[k])
	}
	return strings.Join(parts, "; ")
}

// decodeRaw 用 UseNumber 解码单个字段，保留整数精度（userId 之类可能是大整数）。
func decodeRaw(raw json.RawMessage) any {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil
	}
	return v
}

// rawString 依次尝试多个 key，返回第一个非空字符串（数字转字符串）。
func rawString(m map[string]json.RawMessage, keys ...string) string {
	for _, k := range keys {
		raw, ok := m[k]
		if !ok || len(raw) == 0 {
			continue
		}
		switch t := decodeRaw(raw).(type) {
		case string:
			if t != "" {
				return t
			}
		case json.Number:
			return t.String()
		}
	}
	return ""
}

// rawBool 依次尝试多个 key，把 true/"true"/"1"/非零数字都当 true。
func rawBool(m map[string]json.RawMessage, keys ...string) bool {
	for _, k := range keys {
		raw, ok := m[k]
		if !ok || len(raw) == 0 {
			continue
		}
		switch t := decodeRaw(raw).(type) {
		case bool:
			return t
		case string:
			switch strings.ToLower(strings.TrimSpace(t)) {
			case "true", "1", "yes":
				return true
			}
		case json.Number:
			if t.String() != "" && t.String() != "0" {
				return true
			}
		}
	}
	return false
}

// rawInt 依次尝试多个 key，返回第一个可解析为整数的值。
func rawInt(m map[string]json.RawMessage, keys ...string) (int, bool) {
	for _, k := range keys {
		raw, ok := m[k]
		if !ok || len(raw) == 0 {
			continue
		}
		switch t := decodeRaw(raw).(type) {
		case json.Number:
			if i, err := t.Int64(); err == nil {
				return int(i), true
			}
		case float64:
			return int(t), true
		case string:
			var i int
			if _, err := fmt.Sscanf(strings.TrimSpace(t), "%d", &i); err == nil {
				return i, true
			}
		}
	}
	return 0, false
}

// truncateBody 只用于错误信息里截断响应体（避免把整页 HTML 打进日志）。
func truncateBody(body []byte, max int) string {
	s := strings.TrimSpace(string(body))
	if len(s) <= max {
		return s
	}
	return s[:max]
}
