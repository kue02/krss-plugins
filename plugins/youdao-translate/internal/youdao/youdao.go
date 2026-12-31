// Package youdao 官方外部插件：免密钥的有道翻译通道（translate.text）。
//
// 出网一律走宿主 Net 代抓（域名白名单 + 逐域名授权），插件进程自己不碰标准库网络；
// 请求带 FeedID 以走该订阅生效的代理链。有道没有批量接口，逐条请求并保持原顺序。
package youdao

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

const (
	pluginID       = "youdao-translate"
	providerID     = "youdao"
	pluginVersion  = "0.0.1"
	sdkVersion     = "0.1.8"
	minHostVersion = "1.4.9-dev.55"

	endpoint  = "https://aidemo.youdao.com/trans"
	referer   = "https://fanyi.youdao.com/"
	userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

// NetClient 插件对宿主代抓通道的最小依赖面（*sdk.Host 天然满足）。
type NetClient interface {
	Net(ctx context.Context, req plugin.NetRequest) (plugin.NetResponse, error)
}

// Plugin 有道翻译插件本体；依赖经 New 注入，测试可替换 fake Net。
type Plugin struct{ net NetClient }

var (
	_ plugin.Plugin             = (*Plugin)(nil)
	_ plugin.ProviderProvider   = (*Plugin)(nil)
	_ plugin.CapabilityProvider = (*Plugin)(nil)
)

// New 构造插件实例；net 由 main 注入 sdk.NewHost()。
func New(net NetClient) *Plugin { return &Plugin{net: net} }

// Meta 插件元信息（磁盘 manifest 为外部插件信任边界，这里与 plugin.json 保持一致）。
func (p *Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:             pluginID,
		Name:           "有道翻译（FREE）",
		Description:    "免密钥的有道翻译通道（由插件经宿主代抓出网）",
		Version:        pluginVersion,
		SDKVersion:     sdkVersion,
		MinHostVersion: minHostVersion,
		Builtin:        false,
		Transport:      plugin.TransportHTTP,
		Permissions:    []string{plugin.PermissionTranslateText, plugin.PermissionNetwork},
		Network: &plugin.NetworkConfig{Hosts: []string{
			"aidemo.youdao.com",
		}},
	}
}

// Actions 无自动化规则动作。
func (p *Plugin) Actions() []plugin.Action                   { return nil }
func (p *Plugin) SettingsSections() []plugin.SettingsSection { return nil }
func (p *Plugin) EntryProcessors() []plugin.EntryProcessor   { return nil }
func (p *Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// Providers 声明一个 translate 类型的 Provider。
func (p *Plugin) Providers() []plugin.ProviderDescriptor {
	return []plugin.ProviderDescriptor{{
		Kind:  plugin.ProviderKindTranslate,
		ID:    providerID,
		Label: "有道翻译（FREE）",
		Caps:  []string{plugin.PermissionTranslateText},
	}}
}

// RegisterCapabilities 注册 translate.text 能力。
func (p *Plugin) RegisterCapabilities(_ context.Context, r *plugin.CapabilityRegistrar) error {
	return r.Register(plugin.PermissionTranslateText, p.handleTranslate)
}

func (p *Plugin) handleTranslate(ctx context.Context, req plugin.CapabilityRequest) (plugin.CapabilityResult, error) {
	var in plugin.TranslateRequest
	if len(req.Payload) > 0 {
		if err := json.Unmarshal(req.Payload, &in); err != nil {
			return plugin.CapabilityResult{}, fmt.Errorf("解析翻译请求失败：%w", err)
		}
	}
	out, err := p.Translate(ctx, in)
	if err != nil {
		return plugin.CapabilityResult{}, err
	}
	payload, err := json.Marshal(out)
	if err != nil {
		return plugin.CapabilityResult{}, fmt.Errorf("编码翻译结果失败：%w", err)
	}
	return plugin.CapabilityResult{Payload: payload}, nil
}

// Translate 翻译一批文本：空串原样保留，逐条请求有道并保持原顺序。
func (p *Plugin) Translate(ctx context.Context, req plugin.TranslateRequest) (plugin.TranslateResponse, error) {
	if strings.TrimSpace(req.ProviderID) != "" && strings.TrimSpace(req.ProviderID) != providerID {
		return plugin.TranslateResponse{}, fmt.Errorf("不支持的有道 Provider：%s", req.ProviderID)
	}
	if len(req.Texts) == 0 {
		return plugin.TranslateResponse{Texts: []string{}}, nil
	}
	out := make([]string, len(req.Texts))
	nonEmpty := make([]string, 0, len(req.Texts))
	positions := make([]int, 0, len(req.Texts))
	for i, text := range req.Texts {
		if strings.TrimSpace(text) == "" {
			out[i] = ""
			continue
		}
		nonEmpty = append(nonEmpty, strings.TrimSpace(text))
		positions = append(positions, i)
	}
	if len(nonEmpty) == 0 {
		return plugin.TranslateResponse{Texts: out}, nil
	}
	translated := make([]string, len(nonEmpty))
	for i, text := range nonEmpty {
		if err := ctx.Err(); err != nil {
			return plugin.TranslateResponse{}, err
		}
		one, err := p.translateOne(ctx, text, req.TargetLang, req.FeedID)
		if err != nil {
			return plugin.TranslateResponse{}, err
		}
		translated[i] = one
	}
	for i, pos := range positions {
		out[pos] = strings.TrimSpace(translated[i])
	}
	return plugin.TranslateResponse{Texts: out}, nil
}

// translateOne 翻译单段文本。
func (p *Plugin) translateOne(ctx context.Context, text, targetLang string, feedID int64) (string, error) {
	endpoint := endpoint + "?from=Auto&to=" +
		url.QueryEscape(normalizeLangForYoudao(targetLang)) + "&q=" + url.QueryEscape(text)
	body, err := p.netCall(ctx, feedID, plugin.NetRequest{
		URL:    endpoint,
		Method: http.MethodGet,
		Headers: map[string]string{
			"Accept":     "application/json",
			"Referer":    referer,
			"User-Agent": userAgent,
		},
	})
	if err != nil {
		return "", err
	}
	var payload struct {
		Translation []string `json:"translation"`
		// 有道这个字段有时是数字、有时是字符串（"0"），别写死类型。
		ErrorCode any `json:"errorCode"`
		// 2026-12 起 aidemo.youdao.com 改成返回 {"code":401,"msg":"not login"}（HTTP 仍 200），
		// 保留这两个字段是为了把上游原因如实报给用户，而不是含糊说「空译文」。
		Code any    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		return "", fmt.Errorf("有道翻译解码：%w", err)
	}
	// 有道限流时 HTTP 仍是 200，只在 errorCode 里给 411。
	if code := youdaoErrorCode(payload.ErrorCode); code == 411 {
		return "", errors.New("有道翻译请求过于频繁（errorCode=411），请稍后再试")
	}
	translated := strings.TrimSpace(strings.Join(payload.Translation, ""))
	if translated == "" {
		if payload.Code != nil && payload.Msg != "" {
			return "", fmt.Errorf("有道翻译暂不可用：上游返回 code=%v（%s）", payload.Code, payload.Msg)
		}
		return "", fmt.Errorf("有道翻译：空译文（errorCode=%v）", payload.ErrorCode)
	}
	return translated, nil
}

// netCall 经宿主代抓一次；非 2xx / 截断 / 通道异常都归为可读错误。
func (p *Plugin) netCall(ctx context.Context, feedID int64, req plugin.NetRequest) (string, error) {
	if p.net == nil {
		return "", errors.New("宿主通道不可用，请重启插件后重试")
	}
	req.FeedID = feedID
	resp, err := p.net.Net(ctx, req)
	if err != nil {
		return "", fmt.Errorf("有道翻译请求失败：%w", err)
	}
	if resp.Truncated {
		return "", errors.New("有道翻译响应被截断")
	}
	if resp.Status < 200 || resp.Status >= 300 {
		return "", &httpStatusError{StatusCode: resp.Status, Body: resp.Body}
	}
	return resp.Body, nil
}

// httpStatusError 非 200 响应的结构化错误。
type httpStatusError struct {
	StatusCode int
	Body       string
}

func (e *httpStatusError) Error() string {
	detail := strings.TrimSpace(e.Body)
	if len(detail) > 200 {
		detail = detail[:200]
	}
	if detail != "" {
		return fmt.Sprintf("有道翻译失败（HTTP %d）：%s", e.StatusCode, detail)
	}
	return fmt.Sprintf("有道翻译失败（HTTP %d）", e.StatusCode)
}

// youdaoErrorCode 把有道响应里「有时数字、有时字符串」的 errorCode 归一成 int；解析不出返回 0。
func youdaoErrorCode(v any) int {
	switch code := v.(type) {
	case float64:
		return int(code)
	case int:
		return code
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(code)); err == nil {
			return n
		}
	}
	return 0
}

// normalizeLangForYoudao 有道用 zh-CHS / zh-CHT / en 这类写法。
func normalizeLangForYoudao(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "", "zh", "zh-cn", "zh-hans", "zh-chs", "chinese":
		return "zh-CHS"
	case "zh-tw", "zh-hk", "zh-hant", "zh-cht":
		return "zh-CHT"
	case "en", "en-us", "en-gb":
		return "en"
	default:
		return lang
	}
}
