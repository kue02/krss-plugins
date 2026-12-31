// Package google 官方外部插件：免密钥的 Google 翻译通道（translate.text）。
//
// 出网一律走宿主 Net 代抓（域名白名单 + 逐域名授权），插件进程自己不碰标准库网络；
// 请求带 FeedID 以走该订阅生效的代理链。语言归一、锚点批量与回退策略 1:1 移植自宿主原内置实现。
package google

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/kue02/krss/sdk/plugin"
)

const (
	pluginID       = "google-translate"
	providerID     = "google"
	pluginVersion  = "0.0.1"
	sdkVersion     = "0.1.8"
	minHostVersion = "1.4.9-dev.55"

	endpoint = "https://translate.googleapis.com/translate_a/single"
)

// NetClient 插件对宿主代抓通道的最小依赖面（*sdk.Host 天然满足）。
type NetClient interface {
	Net(ctx context.Context, req plugin.NetRequest) (plugin.NetResponse, error)
}

// Plugin Google 翻译插件本体；依赖经 New 注入，测试可替换 fake Net。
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
		Name:           "Google 翻译（FREE）",
		Description:    "免密钥的 Google 翻译通道（由插件经宿主代抓出网）",
		Version:        pluginVersion,
		SDKVersion:     sdkVersion,
		MinHostVersion: minHostVersion,
		Builtin:        false,
		Transport:      plugin.TransportHTTP,
		Permissions:    []string{plugin.PermissionTranslateText, plugin.PermissionNetwork},
		Network: &plugin.NetworkConfig{Hosts: []string{
			"translate.googleapis.com",
		}},
	}
}

// Actions 无自动化规则动作。
func (p *Plugin) Actions() []plugin.Action                   { return nil }
func (p *Plugin) SettingsSections() []plugin.SettingsSection { return nil }
func (p *Plugin) EntryProcessors() []plugin.EntryProcessor   { return nil }
func (p *Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// Providers 声明一个 translate 类型的 Provider（宿主 AI 设置里显示为插件翻译通道）。
func (p *Plugin) Providers() []plugin.ProviderDescriptor {
	return []plugin.ProviderDescriptor{{
		Kind:  plugin.ProviderKindTranslate,
		ID:    providerID,
		Label: "Google 翻译（FREE）",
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

// Translate 翻译一批文本：空串原样保留，非空项按锚点批量发送，返回同长度结果。
func (p *Plugin) Translate(ctx context.Context, req plugin.TranslateRequest) (plugin.TranslateResponse, error) {
	if strings.TrimSpace(req.ProviderID) != "" && strings.TrimSpace(req.ProviderID) != providerID {
		return plugin.TranslateResponse{}, fmt.Errorf("不支持的 Google Provider：%s", req.ProviderID)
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
		return plugin.TranslateResponse{}, fmt.Errorf("Google 返回 %d 条译文，期望 %d 条", len(translated), len(nonEmpty))
	}
	for i, pos := range positions {
		out[pos] = strings.TrimSpace(translated[i])
	}
	return plugin.TranslateResponse{Texts: out}, nil
}

// translateBatch 用 [i] 行锚点把一批句子拼成一次 gtx 请求；解析失败回退逐句并发请求。
func (p *Plugin) translateBatch(ctx context.Context, texts []string, targetLang string, feedID int64) ([]string, error) {
	if len(texts) == 1 {
		one, err := p.translateOne(ctx, texts[0], targetLang, feedID)
		if err != nil {
			return nil, err
		}
		return []string{one}, nil
	}
	lines := make([]string, len(texts))
	for i, text := range texts {
		lines[i] = fmt.Sprintf("[%d] %s", i, strings.Join(strings.Fields(text), " "))
	}
	joined := strings.Join(lines, "\n")
	translated, err := p.translateOne(ctx, joined, targetLang, feedID)
	if err == nil {
		if parsed, ok := parseAnchoredTranslations(translated, len(texts)); ok {
			return parsed, nil
		}
	}

	// 批量请求失败或锚点解析失败：逐句回退（最多 4 路并发，控制在单次尝试预算内）。
	out := make([]string, len(texts))
	type result struct {
		index int
		text  string
		err   error
	}
	sem := make(chan struct{}, 4)
	results := make(chan result, len(texts))
	for i, text := range texts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		sem <- struct{}{}
		go func(index int, input string) {
			defer func() { <-sem }()
			value, singleErr := p.translateOne(ctx, input, targetLang, feedID)
			results <- result{index: index, text: value, err: singleErr}
		}(i, text)
	}
	var firstErr error
	for range texts {
		res := <-results
		if res.err != nil {
			if firstErr == nil {
				firstErr = res.err
			}
			continue
		}
		out[res.index] = res.text
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

// translateOne 翻译单段文本；走宿主代抓，解析 gtx 嵌套数组响应。
func (p *Plugin) translateOne(ctx context.Context, text, targetLang string, feedID int64) (string, error) {
	endpoint := endpoint + "?client=gtx&dt=t&sl=auto&tl=" +
		url.QueryEscape(normalizeLangForGoogle(targetLang)) + "&q=" + url.QueryEscape(text)
	body, err := p.netCall(ctx, feedID, plugin.NetRequest{
		URL:    endpoint,
		Method: http.MethodGet,
		Headers: map[string]string{
			"Accept":          "application/json",
			"Accept-Language": "en-US,en;q=0.9",
		},
	})
	if err != nil {
		return "", err
	}
	var payload []json.RawMessage
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		return "", fmt.Errorf("Google 翻译解码：%w", err)
	}
	if len(payload) == 0 {
		return "", errors.New("Google 翻译：空响应")
	}
	var segments [][]json.RawMessage
	if err := json.Unmarshal(payload[0], &segments); err != nil {
		return "", fmt.Errorf("Google 翻译 segments：%w", err)
	}
	var out strings.Builder
	for _, segment := range segments {
		if len(segment) == 0 {
			continue
		}
		var piece string
		if err := json.Unmarshal(segment[0], &piece); err != nil {
			continue
		}
		out.WriteString(piece)
	}
	translated := strings.TrimSpace(out.String())
	if translated == "" {
		return "", errors.New("Google 翻译：响应无译文")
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
		return "", fmt.Errorf("Google 翻译请求失败：%w", err)
	}
	if resp.Truncated {
		return "", errors.New("Google 翻译响应被截断")
	}
	if resp.Status < 200 || resp.Status >= 300 {
		return "", &httpStatusError{StatusCode: resp.Status, Body: resp.Body}
	}
	return resp.Body, nil
}

// httpStatusError 非 200 响应的结构化错误，消息带状态码与有限正文。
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
		return fmt.Sprintf("Google 翻译失败（HTTP %d）：%s", e.StatusCode, detail)
	}
	return fmt.Sprintf("Google 翻译失败（HTTP %d）", e.StatusCode)
}

// normalizeLangForGoogle Google 要 zh-CN / en 这样的写法；空值回落 zh-CN。
func normalizeLangForGoogle(lang string) string {
	lang = strings.TrimSpace(lang)
	if lang == "" {
		return "zh-CN"
	}
	return lang
}

// parseAnchoredMarker 解析位于 s[i:] 开头的 [n] 或 【n】 锚点，返回编号和结束字节位置。
func parseAnchoredMarker(s string, i int) (int, int, bool) {
	if i < 0 || i >= len(s) {
		return 0, 0, false
	}
	j := i
	fullWidth := false
	if strings.HasPrefix(s[j:], "[") {
		j++
	} else if strings.HasPrefix(s[j:], "【") {
		j += len("【")
		fullWidth = true
	} else {
		return 0, 0, false
	}
	for j < len(s) && s[j] == ' ' {
		j++
	}
	digitStart := j
	for j < len(s) && s[j] >= '0' && s[j] <= '9' {
		j++
	}
	if j == digitStart {
		return 0, 0, false
	}
	index := 0
	for k := digitStart; k < j; k++ {
		index = index*10 + int(s[k]-'0')
	}
	for j < len(s) && s[j] == ' ' {
		j++
	}
	if !fullWidth {
		if j >= len(s) || s[j] != ']' {
			return 0, 0, false
		}
		return index, j + 1, true
	}
	if !strings.HasPrefix(s[j:], "】") {
		return 0, 0, false
	}
	return index, j + len("】"), true
}

// parseAnchoredTranslations 从 "[0] 译文一\n[1] 译文二" 中按顺序还原每句译文；
// 兼容翻译器把换行合并、括号换成全角的情况。
func parseAnchoredTranslations(text string, count int) ([]string, bool) {
	if count <= 1 {
		return nil, false
	}
	type hit struct {
		start      int
		contentBeg int
	}
	hits := make([]hit, 0, count)
	expected := 0
	for i := 0; i < len(text) && expected < count; {
		if idx, end, ok := parseAnchoredMarker(text, i); ok && idx == expected {
			hits = append(hits, hit{start: i, contentBeg: end})
			expected++
			i = end
			continue
		}
		_, size := utf8.DecodeRuneInString(text[i:])
		if size <= 0 {
			size = 1
		}
		i += size
	}
	if len(hits) != count {
		return nil, false
	}
	out := make([]string, count)
	for k := 0; k < count; k++ {
		end := len(text)
		if k+1 < count {
			end = hits[k+1].start
		}
		piece := text[hits[k].contentBeg:end]
		lines := strings.Split(piece, "\n")
		parts := make([]string, 0, len(lines))
		for _, line := range lines {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				parts = append(parts, trimmed)
			}
		}
		joined := strings.TrimSpace(strings.Join(parts, " "))
		if joined == "" {
			return nil, false
		}
		out[k] = joined
	}
	return out, true
}
