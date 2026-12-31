package plugin

// 文本翻译通道契约（translate.text）。
//
// 插件通过 ProviderProvider 声明 kind="translate" 的 Provider，并注册 translate.text 能力；
// 宿主在「AI 设置 → 翻译通道」里以 plugin:<pluginId>.<providerId> 的形式列出来，
// 按用户配置的顺序轮询。
//
// 请求 / 响应都是 JSON（经 CapabilityRequest.Payload 传递）：
//   TranslateRequest{providerId, texts, targetLang, sourceLang?, entryId?, feedId?}
//   TranslateResponse{texts}
//
// 强约束：
//   - 返回的 texts 长度必须与入参 texts 完全一致、顺序一一对应；
//   - 空字符串可以原样返回空字符串；失败时返回 error（宿主会继续尝试下一个通道 / 回退模型）。

// ProviderKindTranslate Provider 注册表里的「翻译通道」类别。
const ProviderKindTranslate = "translate"

// TranslateRequest 一次文本翻译请求。宿主在条目翻译场景下会把条目 ID / 所属订阅 ID
// 一并带上，供插件做条目级上下文（缓存、术语表等）；纯文本翻译场景这两个字段为 0。
type TranslateRequest struct {
	// ProviderID 插件内声明的翻译 Provider ID（如 "deepl"），供一个插件提供多个通道时区分。
	ProviderID string `json:"providerId"`
	// Texts 待翻译文本（纯文本，不含 HTML 标签）；按顺序翻译、逐项对应。
	Texts []string `json:"texts"`
	// TargetLang 目标语言（宿主口径，如 zh-CN / zh-TW / en）。
	TargetLang string `json:"targetLang"`
	// SourceLang 源语言（可选；空 = 由翻译服务自动识别）。
	SourceLang string `json:"sourceLang,omitempty"`
	// EntryID 发起翻译的条目 ID；纯文本翻译场景为 0。
	EntryID int64 `json:"entryId,omitempty"`
	// FeedID 条目所属订阅 ID；宿主解析不到时为 0。
	FeedID int64 `json:"feedId,omitempty"`
}

// TranslateResponse 文本翻译结果。
type TranslateResponse struct {
	// Texts 与 TranslateRequest.Texts 同长度、同顺序的译文。
	Texts []string `json:"texts"`
	// Error 可选错误说明（正常通过 error 返回；这里保留给需要结构化失败信息的插件）。
	Error string `json:"error,omitempty"`
}
