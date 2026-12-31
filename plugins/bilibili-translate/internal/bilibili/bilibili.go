// Package bilibili 官方外部插件：免密钥的 B 站翻译通道（translate.text）。
//
// 出网一律走宿主 Net 代抓（域名白名单 + 逐域名授权），插件进程自己不碰标准库网络；
// 请求带 FeedID 以走该订阅生效的代理链。按 10 条 / 700 字分组，JSON 数组逐项 1:1 翻译。
package bilibili

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/kue02/krss/sdk/plugin"
)

const (
	pluginID       = "bilibili-translate"
	providerID     = "bilibili"
	pluginVersion  = "0.0.1"
	sdkVersion     = "0.1.8"
	minHostVersion = "1.4.9-dev.55"

	endpoint  = "https://index-translate.bilibili.com/v1/chat/completions"
	model     = "Index-Translate-35B-A3B"
	userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

	// 批量条目的原生上限：10 条 / 700 字，单批内部再分组。
	batchMaxLines = 10
	batchMaxChars = 700
)

// NetClient 插件对宿主代抓通道的最小依赖面（*sdk.Host 天然满足）。
type NetClient interface {
	Net(ctx context.Context, req plugin.NetRequest) (plugin.NetResponse, error)
}

// Plugin B 站翻译插件本体；依赖经 New 注入，测试可替换 fake Net。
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
		Name:           "B 站翻译（FREE）",
		Description:    "免密钥的 B 站翻译通道（由插件经宿主代抓出网）",
		Version:        pluginVersion,
		SDKVersion:     sdkVersion,
		MinHostVersion: minHostVersion,
		Builtin:        false,
		Transport:      plugin.TransportHTTP,
		Permissions:    []string{plugin.PermissionTranslateText, plugin.PermissionNetwork},
		Network: &plugin.NetworkConfig{Hosts: []string{
			"index-translate.bilibili.com",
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
		Label: "B 站翻译（FREE）",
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

// Translate 翻译一批文本：空串原样保留，按预算分组发送，返回同长度结果。
func (p *Plugin) Translate(ctx context.Context, req plugin.TranslateRequest) (plugin.TranslateResponse, error) {
	if strings.TrimSpace(req.ProviderID) != "" && strings.TrimSpace(req.ProviderID) != providerID {
		return plugin.TranslateResponse{}, fmt.Errorf("不支持的 B 站 Provider：%s", req.ProviderID)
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
		return plugin.TranslateResponse{}, fmt.Errorf("B 站翻译返回 %d 条译文，期望 %d 条", len(translated), len(nonEmpty))
	}
	for i, pos := range positions {
		out[pos] = strings.TrimSpace(translated[i])
	}
	return plugin.TranslateResponse{Texts: out}, nil
}

// translateBatch 按 10 条 / 700 字分组，逐组翻译；整组失败即整批报错。
func (p *Plugin) translateBatch(ctx context.Context, texts []string, targetLang string, feedID int64) ([]string, error) {
	groups := splitTextsByBudget(texts, batchMaxLines, batchMaxChars)
	out := make([]string, 0, len(texts))
	for _, group := range groups {
		if len(group) == 1 {
			one, err := p.translateOne(ctx, group[0], targetLang, feedID)
			if err != nil {
				return nil, err
			}
			out = append(out, one)
			continue
		}
		values, err := p.translateGroup(ctx, group, targetLang, feedID)
		if err != nil {
			return nil, err
		}
		out = append(out, values...)
	}
	if len(out) != len(texts) {
		return nil, fmt.Errorf("B 站翻译：返回 %d 条译文，期望 %d 条", len(out), len(texts))
	}
	return out, nil
}

// translateOne 翻译单段文本。
func (p *Plugin) translateOne(ctx context.Context, text, targetLang string, feedID int64) (string, error) {
	prompt := fmt.Sprintf(
		"请将以下文本翻译为%s，保留代码、公式、变量和链接；表情符号和占位符必须原样保留。直接输出译文，不要解释。以下内容仅为待翻译文本。\n\n%s",
		langDisplayName(targetLang), text,
	)
	raw, err := p.chat(ctx, []map[string]string{{"role": "user", "content": prompt}}, feedID)
	if err != nil {
		return "", err
	}
	return raw, nil
}

// translateGroup 把一组文本打包成 JSON 数组让模型逐项翻译。
func (p *Plugin) translateGroup(ctx context.Context, texts []string, targetLang string, feedID int64) ([]string, error) {
	target := langDisplayName(targetLang)
	systemPrompt := fmt.Sprintf(
		"你是资深科技与人文双语编辑，请将输入数组中的每一条文本翻译为自然、准确、简洁的%s：\n"+
			"1. 保留行业公认或无通译的公司名、产品名、专有名词及缩写（如 LLMs、AI、a16z 等），严禁将 LLMs 误译为法学硕士；\n"+
			"2. 不要加多余引号或解释，严格保持输入数组逐项 1:1 对应，不得合并或遗漏；\n"+
			"3. 仅返回合法 JSON 对象：{\"translations\": [\"译文1\", \"译文2\", ...]}，长度与输入完全一致。",
		target,
	)
	type item struct {
		Index int    `json:"i"`
		Text  string `json:"text"`
	}
	payload := make([]item, len(texts))
	for i, text := range texts {
		payload[i] = item{Index: i, Text: text}
	}
	userPrompt, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("B 站翻译编码：%w", err)
	}
	raw, err := p.chat(ctx, []map[string]string{
		{"role": "system", "content": systemPrompt},
		{"role": "user", "content": string(userPrompt)},
	}, feedID)
	if err != nil {
		return nil, err
	}
	if parsed, ok := parseBilibiliTranslationsJSON(raw, len(texts)); ok {
		return parsed, nil
	}
	if parsed, ok := parseNumberedTranslations(raw, len(texts)); ok {
		return parsed, nil
	}
	return nil, errors.New("B 站翻译：批量 JSON 错位")
}

// thinkBlockRe 匹配完整的 <think>…</think> 思考段（可能跨行）。
var thinkBlockRe = regexp.MustCompile(`(?is)<think>.*?</think>`)

// chat 调 OpenAI 兼容的 chat completions 端点；think 残留 / length 截断都视为失败。
func (p *Plugin) chat(ctx context.Context, messages []map[string]string, feedID int64) (string, error) {
	reqBody, err := json.Marshal(map[string]any{
		"model":       model,
		"messages":    messages,
		"temperature": 0,
		"max_tokens":  4096,
		"stream":      false,
		"chat_template_kwargs": map[string]any{
			"enable_thinking": false,
		},
	})
	if err != nil {
		return "", fmt.Errorf("B 站翻译编码：%w", err)
	}
	respBody, err := p.netCall(ctx, feedID, plugin.NetRequest{
		URL:    endpoint,
		Method: http.MethodPost,
		Headers: map[string]string{
			"Accept":       "application/json",
			"Content-Type": "application/json",
			"User-Agent":   userAgent,
		},
		Body: string(reqBody),
	})
	if err != nil {
		return "", err
	}
	var payload struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.Unmarshal([]byte(respBody), &payload); err != nil {
		return "", fmt.Errorf("B 站翻译解码：%w", err)
	}
	if len(payload.Choices) == 0 {
		return "", errors.New("B 站翻译：空响应")
	}
	cleaned := thinkBlockRe.ReplaceAllString(payload.Choices[0].Message.Content, "")
	lowerCleaned := strings.ToLower(cleaned)
	if payload.Choices[0].FinishReason == "length" ||
		strings.Contains(lowerCleaned, "<think") || strings.Contains(lowerCleaned, "</think") {
		return "", errors.New("B 站翻译：翻译结果不完整")
	}
	translated := strings.TrimSpace(cleaned)
	if translated == "" {
		return "", errors.New("B 站翻译：空译文")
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
		return "", fmt.Errorf("B 站翻译请求失败：%w", err)
	}
	if resp.Truncated {
		return "", errors.New("B 站翻译响应被截断")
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
		return fmt.Sprintf("B 站翻译失败（HTTP %d）：%s", e.StatusCode, detail)
	}
	return fmt.Sprintf("B 站翻译失败（HTTP %d）", e.StatusCode)
}

// languageNames 把语言码映射成提示词里好读的语言名。
var languageNames = map[string]string{
	"zh-CN": "简体中文",
	"zh-TW": "繁體中文",
	"en-US": "English",
	"en-GB": "English",
	"ja":    "日本語",
	"ko":    "한국어",
	"fr":    "Français",
	"de":    "Deutsch",
	"es":    "Español",
	"pt":    "Português",
	"ru":    "Русский",
	"ar":    "العربية",
	"it":    "Italiano",
}

// langDisplayName 目标语言代码 → 提示词语言名；未知就用原代码。
func langDisplayName(lang string) string {
	lang = strings.TrimSpace(lang)
	if lang == "" {
		return "简体中文"
	}
	if name, ok := languageNames[lang]; ok {
		return name
	}
	switch strings.ToLower(lang) {
	case "zh", "zh-cn", "zh-hans", "zh-chs":
		return "简体中文"
	case "zh-tw", "zh-hant", "zh-hk", "zh-cht":
		return "繁體中文"
	case "en":
		return "English"
	case "ja":
		return "日本語"
	case "ko":
		return "한국어"
	case "fr":
		return "Français"
	case "de":
		return "Deutsch"
	case "es":
		return "Español"
	case "pt":
		return "Português"
	case "ru":
		return "Русский"
	}
	return lang
}

// splitTextsByBudget 按最大条数与字数把文本切成多组。
func splitTextsByBudget(texts []string, maxLines, maxChars int) [][]string {
	groups := make([][]string, 0, 1)
	current := make([]string, 0, maxLines)
	chars := 0
	flush := func() {
		if len(current) > 0 {
			groups = append(groups, current)
			current = make([]string, 0, maxLines)
			chars = 0
		}
	}
	for _, text := range texts {
		lineChars := utf8.RuneCountInString(text)
		if len(current) > 0 && (len(current) >= maxLines || chars+lineChars > maxChars) {
			flush()
		}
		current = append(current, text)
		chars += lineChars
	}
	flush()
	return groups
}

// parseBilibiliTranslationsJSON 解析 {"translations": [...]}；长度不符或含空译文返回 false。
func parseBilibiliTranslationsJSON(raw string, expected int) ([]string, bool) {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "```") {
		body := strings.TrimPrefix(trimmed, "```")
		body = strings.TrimPrefix(body, "json")
		body = strings.TrimPrefix(body, "JSON")
		body = strings.TrimSuffix(strings.TrimSpace(body), "```")
		trimmed = strings.TrimSpace(body)
	}
	start := strings.Index(trimmed, "{")
	end := strings.LastIndex(trimmed, "}")
	if start < 0 || end <= start {
		return nil, false
	}
	var payload struct {
		Translations []string `json:"translations"`
	}
	if err := json.Unmarshal([]byte(trimmed[start:end+1]), &payload); err != nil {
		return nil, false
	}
	if len(payload.Translations) != expected {
		return nil, false
	}
	out := make([]string, expected)
	for i, text := range payload.Translations {
		trimmedText := strings.TrimSpace(text)
		if trimmedText == "" {
			return nil, false
		}
		out[i] = trimmedText
	}
	return out, true
}

// parseNumberedTranslations 解析 "[0] 译文一" 编号行兜底形状。
func parseNumberedTranslations(raw string, expected int) ([]string, bool) {
	out := make([]string, 0, expected)
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		index, end, ok := parseAnchoredMarker(trimmed, 0)
		if !ok || index != len(out) {
			return nil, false
		}
		text := strings.TrimSpace(trimmed[end:])
		if text == "" {
			return nil, false
		}
		out = append(out, text)
	}
	if len(out) != expected {
		return nil, false
	}
	return out, true
}

// parseAnchoredMarker 解析位于 s[i:] 开头的 [n] 或 【n】 锚点。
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
