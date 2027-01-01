// 插件进程访问宿主的客户端（K0 · F2）。
//
// 插件不碰网络：出网一律由宿主代抓（域名白名单 + 逐域名授权 + 限速 + 审计）。
// 宿主 spawn 插件时注入三样东西（与数据通道同一套）：
//
//	KRSS_PLUGIN_API    宿主 HTTP 基址（http://127.0.0.1:8082）
//	KRSS_PLUGIN_TOKEN  本次 spawn 的随机 token（认证中间件只放行 /api/plugins/<自己>/{data,net}）
//	KRSS_PLUGIN_ID     插件 id
package sdk

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/kue02/krss/sdk/plugin"
)

// Host 宿主通道。零值不可用，用 NewHost 构造。
type Host struct {
	api      string
	token    string
	pluginID string
	client   *http.Client
}

// hostNetTimeout 插件 → 宿主代抓的超时：5 分钟。
//
// 与宿主代抓那一层（backend/internal/service/plugin_net_service.go 的 pluginNetTimeout）
// 和宿主 → 插件的动作直调预算（sdk/plugin 的 remoteActionInvokeTimeout）同值：一次代抓要
// 下载最多 40MiB（宿主上限 pluginNetMaxBytes），按 512KiB/s 的慢链路要 ≈80s，再加 base64
// 编码回传（≈53MiB）。这一层不比上面两层短，否则「本来能成」的大包会先在这里被判超时。
const hostNetTimeout = 5 * time.Minute

// NewHost 读宿主注入的环境变量。缺 API/TOKEN/ID 时返回的 Host 会在每次调用上报错
// （不 panic：插件可能被单独跑起来做冒烟）。
func NewHost() *Host {
	return &Host{
		api:      strings.TrimRight(strings.TrimSpace(os.Getenv("KRSS_PLUGIN_API")), "/"),
		token:    strings.TrimSpace(os.Getenv("KRSS_PLUGIN_TOKEN")),
		pluginID: strings.TrimSpace(os.Getenv("KRSS_PLUGIN_ID")),
		client:   &http.Client{Timeout: hostNetTimeout},
	}
}

// Usable 宿主环境是否齐（缺就说明插件是单独跑起来的）。
func (h *Host) Usable() bool {
	return h != nil && h.api != "" && h.token != "" && h.pluginID != ""
}

// HostError 宿主拒绝了一次调用。Status 是宿主 HTTP 状态码，Reason 是宿主给的原话。
type HostError struct {
	Op     string
	Status int
	Reason string
}

func (e *HostError) Error() string {
	return fmt.Sprintf("宿主 %s: HTTP %d %s", e.Op, e.Status, e.Reason)
}

// NotGranted 是不是「没授权」（403：能力词或域名没在插件页逐条启用）。
func (e *HostError) NotGranted() bool { return e != nil && e.Status == http.StatusForbidden }

// RateLimited 是不是被限速 / 冷却（429；Retry-After 头里有秒数）。
func (e *HostError) RateLimited() bool { return e != nil && e.Status == http.StatusTooManyRequests }

// Net 让宿主代抓一次。请求与响应的形状是 sdk/plugin.NetRequest / NetResponse（与宿主同一份定义）。
//
// 宿主那一侧的顺序：能力词 network + 逐域名授权 → 私网/回环拒绝 → 限速与冷却 → 真发请求。
// 没授权回 *HostError（NotGranted），被限速回 *HostError（RateLimited）。
func (h *Host) Net(ctx context.Context, req plugin.NetRequest) (plugin.NetResponse, error) {
	if !h.Usable() {
		return plugin.NetResponse{}, fmt.Errorf("宿主通道不可用：宿主没有注入 KRSS_PLUGIN_API/TOKEN/ID")
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return plugin.NetResponse{}, err
	}
	target := h.api + "/api/plugins/" + url.PathEscape(h.pluginID) + "/net"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(raw))
	if err != nil {
		return plugin.NetResponse{}, err
	}
	httpReq.Header.Set("X-Krss-Plugin-Token", h.token)
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := h.client.Do(httpReq)
	if err != nil {
		return plugin.NetResponse{}, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if resp.StatusCode >= 400 {
		var failure struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &failure)
		reason := strings.TrimSpace(failure.Error)
		if reason == "" {
			reason = strings.TrimSpace(string(body))
		}
		return plugin.NetResponse{}, &HostError{Op: "net", Status: resp.StatusCode, Reason: reason}
	}
	var out plugin.NetResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return plugin.NetResponse{}, err
	}
	return out, nil
}

// hostGet 插件 token 域 GET：按路径取 JSON 出参；4xx/5xx 回 *HostError。
func (h *Host) hostGet(ctx context.Context, target string, out any) error {
	if !h.Usable() {
		return fmt.Errorf("宿主通道不可用：宿主没有注入 KRSS_PLUGIN_API/TOKEN/ID")
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	httpReq.Header.Set("X-Krss-Plugin-Token", h.token)
	resp, err := h.client.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if resp.StatusCode >= 400 {
		return hostErrorFromBody("host", resp.StatusCode, body)
	}
	return json.Unmarshal(body, out)
}

// hostDelete 插件 token 域 DELETE；成功无 body。
func (h *Host) hostDelete(ctx context.Context, target string) error {
	if !h.Usable() {
		return fmt.Errorf("宿主通道不可用：宿主没有注入 KRSS_PLUGIN_API/TOKEN/ID")
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodDelete, target, nil)
	if err != nil {
		return err
	}
	httpReq.Header.Set("X-Krss-Plugin-Token", h.token)
	resp, err := h.client.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if resp.StatusCode >= 400 {
		return hostErrorFromBody("host", resp.StatusCode, body)
	}
	return nil
}

// hostErrorFromBody 从失败响应体解出错误说明。
func hostErrorFromBody(op string, status int, body []byte) error {
	var failure struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(body, &failure)
	reason := strings.TrimSpace(failure.Error)
	if reason == "" {
		reason = strings.TrimSpace(string(body))
	}
	return &HostError{Op: op, Status: status, Reason: reason}
}

// HostThemes 列出宿主主题库条目（需 theme:read 授权）。
func (h *Host) HostThemes(ctx context.Context) ([]plugin.HostTheme, error) {
	target := h.api + "/api/plugins/" + url.PathEscape(h.pluginID) + "/host/themes"
	var resp plugin.HostThemesResponse
	if err := h.hostGet(ctx, target, &resp); err != nil {
		return nil, err
	}
	if resp.Themes == nil {
		resp.Themes = []plugin.HostTheme{}
	}
	return resp.Themes, nil
}

// HostTheme 读取一条主题详情（需 theme:read 授权）。
func (h *Host) HostTheme(ctx context.Context, themeID string) (plugin.HostThemeDetail, error) {
	target := h.api + "/api/plugins/" + url.PathEscape(h.pluginID) + "/host/themes/" + url.PathEscape(themeID)
	var out plugin.HostThemeDetail
	if err := h.hostGet(ctx, target, &out); err != nil {
		return plugin.HostThemeDetail{}, err
	}
	return out, nil
}

// HostDeleteTheme 删除一条导入主题（需 theme.write 授权；内置主题不可删）。
func (h *Host) HostDeleteTheme(ctx context.Context, themeID string) error {
	target := h.api + "/api/plugins/" + url.PathEscape(h.pluginID) + "/host/themes/" + url.PathEscape(themeID)
	return h.hostDelete(ctx, target)
}

// invokePluginRequest 跨插件调用请求（POST /api/plugins/<self>/host/invoke 的载荷）。
type invokePluginRequest struct {
	Target  string               `json:"target"`
	Key     string               `json:"key"`
	Payload json.RawMessage      `json:"payload,omitempty"`
	Chain   *plugin.InteropChain `json:"chain,omitempty"`
}

// InvokePluginCapability 调用另一个已启用插件对外派发的能力（插件间互调）。
//
// 门禁由宿主统一把关：
//   - 调用方必须声明 plugin.invoke 权限（没声明 ⇒ 403）；
//   - 目标插件必须存在且已启用；目标 key 必须是目标插件已声明并注册的能力；
//   - 宿主侧再按目标 key 走目标自己的声明 / 授权门禁；
//   - 调用链有深度上限与成环检测，超时由 ctx 控制（宿主另加一层有界预算兜底）。
//
// payload 是不透明 JSON；目标返回的错误原样带回到调用方。Builtin 插件不走本通道，
// 直接调宿主 service 层的同名方法。
func (h *Host) InvokePluginCapability(ctx context.Context, targetPluginID, key string, payload json.RawMessage) (plugin.CapabilityResult, error) {
	if !h.Usable() {
		return plugin.CapabilityResult{}, fmt.Errorf("宿主通道不可用：宿主没有注入 KRSS_PLUGIN_API/TOKEN/ID")
	}
	body := invokePluginRequest{Target: targetPluginID, Key: key, Payload: payload}
	// 带上调用链状态：插件 handler 收到的 ctx 里若已有上游链，继续跨跳累积；
	// 没有链（单跳 / 旧插件）时不带 chain 字段，宿主按零值处理。
	if chain := plugin.InteropChainFromContext(ctx); !chain.Empty() {
		body.Chain = &chain
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return plugin.CapabilityResult{}, err
	}
	target := h.api + "/api/plugins/" + url.PathEscape(h.pluginID) + "/host/invoke"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(raw))
	if err != nil {
		return plugin.CapabilityResult{}, err
	}
	httpReq.Header.Set("X-Krss-Plugin-Token", h.token)
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := h.client.Do(httpReq)
	if err != nil {
		return plugin.CapabilityResult{}, err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if resp.StatusCode >= 400 {
		return plugin.CapabilityResult{}, hostErrorFromBody("invoke", resp.StatusCode, respBody)
	}
	var out plugin.CapabilityResult
	if err := json.Unmarshal(respBody, &out); err != nil {
		return plugin.CapabilityResult{}, err
	}
	return out, nil
}
