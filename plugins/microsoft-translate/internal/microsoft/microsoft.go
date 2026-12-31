// Package microsoft 官方外部插件：免密钥的微软翻译通道（translate.text）。
//
// 出网一律走宿主 Net 代抓（域名白名单 + 逐域名授权），插件进程自己不碰标准库网络；
// 请求带 FeedID 以走该订阅生效的代理链。body 是 HTML 转义后的字符串数组，译文再反转义。
package microsoft

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

const (
	pluginID       = "microsoft-translate"
	providerID     = "microsoft"
	pluginVersion  = "0.0.1"
	sdkVersion     = "0.1.8"
	minHostVersion = "1.4.9-dev.55"

	endpoint  = "https://edge.microsoft.com/translate/translatetext"
	userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

// NetClient 插件对宿主代抓通道的最小依赖面（*sdk.Host 天然满足）。
type NetClient interface {
	Net(ctx context.Context, req plugin.NetRequest) (plugin.NetResponse, error)
}

// Plugin 微软翻译插件本体；依赖经 New 注入，测试可替换 fake Net。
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
		Name:           "微软翻译（FREE）",
		Description:    "免密钥的微软翻译通道（由插件经宿主代抓出网）",
		Version:        pluginVersion,
		SDKVersion:     sdkVersion,
		MinHostVersion: minHostVersion,
		Builtin:        false,
		Transport:      plugin.TransportHTTP,
		Permissions:    []string{plugin.PermissionTranslateText, plugin.PermissionNetwork},
		Network: &plugin.NetworkConfig{Hosts: []string{
			"edge.microsoft.com",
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
		Label: "微软翻译（FREE）",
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

// Translate 翻译一批文本：空串原样保留，数组整体 POST 一次，保持原顺序。
func (p *Plugin) Translate(ctx context.Context, req plugin.TranslateRequest) (plugin.TranslateResponse, error) {
	if strings.TrimSpace(req.ProviderID) != "" && strings.TrimSpace(req.ProviderID) != providerID {
		return plugin.TranslateResponse{}, fmt.Errorf("不支持的微软 Provider：%s", req.ProviderID)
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
	translated, err := p.translateBatch(ctx, nonEmpty, req.TargetLang, req.FeedID)
	if err != nil {
		return plugin.TranslateResponse{}, err
	}
	if len(translated) != len(nonEmpty) {
		return plugin.TranslateResponse{}, fmt.Errorf("微软翻译返回 %d 条译文，期望 %d 条", len(translated), len(nonEmpty))
	}
	for i, pos := range positions {
		out[pos] = strings.TrimSpace(translated[i])
	}
	return plugin.TranslateResponse{Texts: out}, nil
}

// translateBatch 用 JSON 字符串数组一次翻译一批；edge 端点原生支持数组并保持顺序。
func (p *Plugin) translateBatch(ctx context.Context, texts []string, targetLang string, feedID int64) ([]string, error) {
	endpoint := endpoint + "?from=&to=" +
		url.QueryEscape(normalizeLangForMicrosoft(targetLang)) + "&isEnterpriseClient=false"

	escaped := make([]string, len(texts))
	for i, text := range texts {
		escaped[i] = html.EscapeString(text)
	}
	body, err := json.Marshal(escaped)
	if err != nil {
		return nil, fmt.Errorf("微软翻译编码：%w", err)
	}
	respBody, err := p.netCall(ctx, feedID, plugin.NetRequest{
		URL:    endpoint,
		Method: http.MethodPost,
		Headers: map[string]string{
			"Accept":       "application/json",
			"Content-Type": "application/json",
			"User-Agent":   userAgent,
		},
		Body: string(body),
	})
	if err != nil {
		return nil, err
	}
	var payload []struct {
		Translations []struct {
			Text string `json:"text"`
		} `json:"translations"`
	}
	if err := json.Unmarshal([]byte(respBody), &payload); err != nil {
		return nil, fmt.Errorf("微软翻译解码：%w", err)
	}
	if len(payload) != len(texts) {
		return nil, fmt.Errorf("微软翻译：返回 %d 条译文，期望 %d 条", len(payload), len(texts))
	}
	out := make([]string, len(texts))
	for i, item := range payload {
		if len(item.Translations) == 0 {
			return nil, fmt.Errorf("微软翻译：第 %d 条无译文", i)
		}
		translated := strings.TrimSpace(html.UnescapeString(item.Translations[0].Text))
		if translated == "" {
			return nil, fmt.Errorf("微软翻译：第 %d 条译文为空", i)
		}
		out[i] = translated
	}
	return out, nil
}

// netCall 经宿主代抓一次；非 2xx / 截断 / 通道异常都归为可读错误。
func (p *Plugin) netCall(ctx context.Context, feedID int64, req plugin.NetRequest) (string, error) {
	if p.net == nil {
		return "", errors.New("宿主通道不可用，请重启插件后重试")
	}
	req.FeedID = feedID
	resp, err := p.net.Net(ctx, req)
	if err != nil {
		return "", fmt.Errorf("微软翻译请求失败：%w", err)
	}
	if resp.Truncated {
		return "", errors.New("微软翻译响应被截断")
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
		return fmt.Sprintf("微软翻译失败（HTTP %d）：%s", e.StatusCode, detail)
	}
	return fmt.Sprintf("微软翻译失败（HTTP %d）", e.StatusCode)
}

// normalizeLangForMicrosoft 微软翻译用 BCP-47：简/繁中文、塞尔维亚语要给明确书写体系，其余原样透传。
func normalizeLangForMicrosoft(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "", "zh", "zh-cn", "zh-hans", "zh-chs":
		return "zh-Hans"
	case "zh-tw", "zh-hant", "zh-hk", "zh-cht":
		return "zh-Hant"
	case "sr":
		return "sr-Cyrl"
	default:
		return strings.TrimSpace(lang)
	}
}
