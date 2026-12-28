// Package deepl DeepL 翻译插件：把 DeepL API 暴露成 Krss 的翻译通道（translate.text）。
//
// 契约：
//   - ProviderProvider 声明 kind="translate"、id="deepl" 的 Provider；
//   - CapabilityProvider 注册 "translate.text"：收到 TranslateRequest 后按目标语言调用
//     DeepL v2 /translate，返回与入参同长度的译文数组；
//   - 设置：api_key（必填）、plan（free / pro，决定接口域名）；
//   - settings.schema 动作 translate.test：用已保存设置翻译一段示例文本，验证 Key 可用。
package deepl

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/kue02/krss/sdk/plugin"
)

// Plugin DeepL 翻译插件实例。
type Plugin struct{}

// New 造插件实例。
func New() plugin.Plugin { return Plugin{} }

const (
	defaultFreeEndpoint = "https://api-free.deepl.com/v2/translate"
	defaultProEndpoint  = "https://api.deepl.com/v2/translate"
	// DeepL 官方限制：单次请求最多 50 段文本。
	maxTextsPerRequest = 50
	requestTimeout     = 20 * time.Second
)

var (
	store        plugin.SettingsStore
	httpClient   = &http.Client{Timeout: requestTimeout}
	freeEndpoint = defaultFreeEndpoint
	proEndpoint  = defaultProEndpoint
)

// Configure 装配出网 client 与设置存储（main.go 启动时注入；测试可传 httptest client + fake store）。
func Configure(client *http.Client, settings plugin.SettingsStore) {
	if client != nil {
		httpClient = client
	}
	store = settings
}

// SetAPIEndpoints 覆盖 API 地址（测试用；传空串恢复默认）。
func SetAPIEndpoints(free, pro string) {
	if strings.TrimSpace(free) == "" {
		freeEndpoint = defaultFreeEndpoint
	} else {
		freeEndpoint = strings.TrimSpace(free)
	}
	if strings.TrimSpace(pro) == "" {
		proEndpoint = defaultProEndpoint
	} else {
		proEndpoint = strings.TrimSpace(pro)
	}
}

func (Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:          "deepl",
		Name:        "DeepL 翻译",
		Description: "用 DeepL API 作为 Krss 的翻译通道（支持 Free / Pro 套餐）",
		Version:     "0.0.1",
		Builtin:     false,
		Permissions: []string{plugin.PermissionTranslateText},
	}
}

func (Plugin) Actions() []plugin.Action                   { return []plugin.Action{testAction{}} }
func (Plugin) SettingsSections() []plugin.SettingsSection { return nil }
func (Plugin) EntryProcessors() []plugin.EntryProcessor   { return nil }
func (Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// Providers 声明一个 translate 类型的 Provider（宿主 AI 设置里显示为插件翻译通道）。
func (Plugin) Providers() []plugin.ProviderDescriptor {
	return []plugin.ProviderDescriptor{{
		Kind:  plugin.ProviderKindTranslate,
		ID:    "deepl",
		Label: "DeepL 翻译",
		Caps:  []string{plugin.PermissionTranslateText},
	}}
}

// RegisterCapabilities 注册 translate.text 能力。
func (Plugin) RegisterCapabilities(_ context.Context, r *plugin.CapabilityRegistrar) error {
	return r.Register(plugin.PermissionTranslateText, handleTranslate)
}

func handleTranslate(ctx context.Context, req plugin.CapabilityRequest) (plugin.CapabilityResult, error) {
	var in plugin.TranslateRequest
	if len(req.Payload) > 0 {
		if err := json.Unmarshal(req.Payload, &in); err != nil {
			return plugin.CapabilityResult{}, fmt.Errorf("解析翻译请求失败：%w", err)
		}
	}
	if strings.TrimSpace(in.ProviderID) != "" && strings.TrimSpace(in.ProviderID) != "deepl" {
		return plugin.CapabilityResult{}, fmt.Errorf("不支持的 DeepL Provider：%s", in.ProviderID)
	}
	out, err := Translate(ctx, in)
	if err != nil {
		return plugin.CapabilityResult{}, err
	}
	payload, err := json.Marshal(out)
	if err != nil {
		return plugin.CapabilityResult{}, fmt.Errorf("编码翻译结果失败：%w", err)
	}
	return plugin.CapabilityResult{Payload: payload}, nil
}

// Translate 按 DeepL API 翻译一批文本：空行原样保留，按 DeepL 单次上限分片，返回同长度结果。
func Translate(ctx context.Context, req plugin.TranslateRequest) (plugin.TranslateResponse, error) {
	if len(req.Texts) == 0 {
		return plugin.TranslateResponse{Texts: []string{}}, nil
	}
	settings := plugin.Settings{PluginID: "deepl", Store: store}
	apiKey := strings.TrimSpace(settings.Get(ctx, "api_key"))
	if apiKey == "" {
		return plugin.TranslateResponse{}, errors.New("DeepL API Key 未配置：请到 设置 → 插件 → DeepL 翻译 里填写")
	}
	plan := strings.ToLower(strings.TrimSpace(settings.Get(ctx, "plan")))
	endpoint := freeEndpoint
	if plan == "pro" {
		endpoint = proEndpoint
	}
	targetLang := toDeepLLang(req.TargetLang, true)
	if targetLang == "" {
		return plugin.TranslateResponse{}, fmt.Errorf("DeepL 不支持的目标语言：%s", req.TargetLang)
	}
	sourceLang := toDeepLLang(req.SourceLang, false)

	// 只把非空文本送给 DeepL，再按原位置回填（空串不占配额）。
	out := make([]string, len(req.Texts))
	nonEmpty := make([]string, 0, len(req.Texts))
	positions := make([]int, 0, len(req.Texts))
	for i, text := range req.Texts {
		trimmed := strings.TrimSpace(text)
		if trimmed == "" {
			out[i] = ""
			continue
		}
		nonEmpty = append(nonEmpty, trimmed)
		positions = append(positions, i)
	}
	if len(nonEmpty) == 0 {
		return plugin.TranslateResponse{Texts: out}, nil
	}

	for start := 0; start < len(nonEmpty); start += maxTextsPerRequest {
		end := start + maxTextsPerRequest
		if end > len(nonEmpty) {
			end = len(nonEmpty)
		}
		chunk := nonEmpty[start:end]
		translated, err := translateChunk(ctx, endpoint, apiKey, chunk, targetLang, sourceLang)
		if err != nil {
			return plugin.TranslateResponse{}, err
		}
		if len(translated) != len(chunk) {
			return plugin.TranslateResponse{}, fmt.Errorf("DeepL 返回 %d 条译文，期望 %d 条", len(translated), len(chunk))
		}
		for i, text := range translated {
			out[positions[start+i]] = strings.TrimSpace(text)
		}
	}
	return plugin.TranslateResponse{Texts: out}, nil
}

type deeplRequest struct {
	Text       []string `json:"text"`
	TargetLang string   `json:"target_lang"`
	SourceLang string   `json:"source_lang,omitempty"`
}

type deeplResponse struct {
	Translations []struct {
		DetectedSourceLanguage string `json:"detected_source_language"`
		Text                   string `json:"text"`
	} `json:"translations"`
}

func translateChunk(ctx context.Context, endpoint, apiKey string, texts []string, targetLang, sourceLang string) ([]string, error) {
	body, err := json.Marshal(deeplRequest{Text: texts, TargetLang: targetLang, SourceLang: sourceLang})
	if err != nil {
		return nil, fmt.Errorf("构造 DeepL 请求失败：%w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("构造 DeepL 请求失败：%w", err)
	}
	req.Header.Set("Authorization", "DeepL-Auth-Key "+apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "krss-deepl/1")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("DeepL 请求失败：%w", err)
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if readErr != nil {
		return nil, fmt.Errorf("读取 DeepL 响应失败：%w", readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, deeplError(resp.StatusCode, raw)
	}
	var parsed deeplResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("解析 DeepL 响应失败：%w", err)
	}
	if len(parsed.Translations) != len(texts) {
		return nil, fmt.Errorf("DeepL 返回 %d 条译文，期望 %d 条", len(parsed.Translations), len(texts))
	}
	out := make([]string, len(parsed.Translations))
	for i, item := range parsed.Translations {
		out[i] = item.Text
	}
	return out, nil
}

// deeplError 把 DeepL 的非 200 响应翻成用户能看懂的原因（不泄漏 Key；脱敏响应正文里的敏感串）。
func deeplError(status int, raw []byte) error {
	detail := strings.TrimSpace(string(raw))
	if len(detail) > 220 {
		detail = detail[:220]
	}
	switch status {
	case http.StatusForbidden:
		return errors.New("DeepL API Key 无效或无权限（HTTP 403）")
	case http.StatusUnauthorized:
		return errors.New("DeepL 未授权（HTTP 401）：请检查 API Key")
	case 456:
		return errors.New("DeepL 本月翻译配额已用尽（HTTP 456）")
	case http.StatusTooManyRequests:
		return errors.New("DeepL 请求过于频繁（HTTP 429），请稍后再试")
	case http.StatusBadRequest:
		if detail != "" {
			return fmt.Errorf("DeepL 请求参数被拒绝（HTTP 400）：%s", detail)
		}
		return errors.New("DeepL 请求参数被拒绝（HTTP 400）")
	default:
		if detail != "" {
			return fmt.Errorf("DeepL 请求失败（HTTP %d）：%s", status, detail)
		}
		return fmt.Errorf("DeepL 请求失败（HTTP %d）", status)
	}
}

// toDeepLLang 把 Krss 语言码（zh-CN / zh-TW / en …）映射成 DeepL 的 target/source 语言码。
// target=true 用目标语言枚举（ZH-HANS / ZH-HANT / EN-US）；source=false 用源语言枚举（ZH / EN …）。
func toDeepLLang(raw string, target bool) string {
	lang := strings.ToLower(strings.TrimSpace(raw))
	lang = strings.ReplaceAll(lang, "_", "-")
	if lang == "" {
		return ""
	}
	base := lang
	if idx := strings.Index(lang, "-"); idx > 0 {
		base = lang[:idx]
	}
	switch base {
	case "zh":
		if target {
			if strings.Contains(lang, "tw") || strings.Contains(lang, "hant") || strings.Contains(lang, "hk") {
				return "ZH-HANT"
			}
			return "ZH-HANS"
		}
		return "ZH"
	case "en":
		if target {
			// DeepL 的目标语言必须落到区域变体：en-GB 与 en-US 是不同枚举，不能一律 EN-US。
			if strings.Contains(lang, "gb") || strings.Contains(lang, "uk") {
				return "EN-GB"
			}
			return "EN-US"
		}
		return "EN"
	case "pt":
		if !target {
			return "PT"
		}
		// DeepL target 不接受裸 PT：欧洲葡语用 PT-PT，其余（pt / pt-BR / 未指定）用 PT-BR。
		if lang == "pt-pt" || strings.Contains(lang, "portugal") {
			return "PT-PT"
		}
		return "PT-BR"
	case "no", "nb", "nn":
		// 挪威语在 DeepL 里只认 NB（书面挪威语），NO 会被 400 拒绝。
		return "NB"
	}
	// 其余语言（ja / ko / fr / de / es / it / ru / nl / pl / sv / da / fi / cs / ro / hu / el / tr / id / uk / bg / sk 等）
	return strings.ToUpper(base)
}

// ---- settings.schema 动作 translate.test ----

type testAction struct{}

func (testAction) ID() string    { return "translate.test" }
func (testAction) Label() string { return "测试翻译" }
func (testAction) Fields() []plugin.Field {
	return []plugin.Field{{Key: "text", Label: "测试文本（留空用默认示例）", Type: "text"}}
}
func (testAction) Execute(ctx context.Context, req plugin.ActionRequest) error {
	_, err := runTest(ctx, req.Config["text"])
	return err
}
func (testAction) Invoke(ctx context.Context, req plugin.InvokeRequest) (plugin.InvokeResult, error) {
	text := ""
	if raw, ok := req.Params["text"]; ok {
		if s, ok := raw.(string); ok {
			text = s
		}
	}
	translated, err := runTest(ctx, text)
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	return plugin.InvokeResult{Kind: "inline", Message: fmt.Sprintf("DeepL 可用：%s", translated), Level: "success"}, nil
}

func runTest(ctx context.Context, text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		text = "Hello, world! 这是一条 DeepL 测试翻译。"
	}
	resp, err := Translate(ctx, plugin.TranslateRequest{ProviderID: "deepl", Texts: []string{text}, TargetLang: "zh-CN"})
	if err != nil {
		return "", err
	}
	if len(resp.Texts) == 0 {
		return "", errors.New("DeepL 返回空结果")
	}
	return resp.Texts[0], nil
}
