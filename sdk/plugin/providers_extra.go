package plugin

import (
	"encoding/json"

	"github.com/kue02/krss/sdk/model"
)

// 扩展 Provider 类别契约（summary / quality / classify / asr / theme / notify）。
//
// 与 translate.text 同一套模型：插件在 ProviderProvider.Providers() 里声明 kind 对应的
// ProviderDescriptor，宿主在业务点选中一个生效的 Provider，经通用能力派发入口
// （/capabilities/<权限词>）把结构化请求交给插件，拿回结构化响应；插件失败 / 超时 / 未选中
// 时宿主回落内置逻辑，零回归。
//
// 请求 / 响应都走 CapabilityRequest.Payload（JSON），权限词与能力 key 同名（见 permissions.go
// 与 capability.go 的 capabilityWords）。

// ProviderKindSummary 条目摘要 / 一句话摘要生成通道。
const ProviderKindSummary = "summary"

// ProviderKindQuality 质量打分 / judge 通道。
const ProviderKindQuality = "quality"

// ProviderKindClassify 条目分类 / 打标通道。
const ProviderKindClassify = "classify"

// ProviderKindASR 音频 / 播客转写通道。
const ProviderKindASR = "asr"

// ProviderKindTheme 主题应用通道（复用既有 theme.write 能力，不再新增权限词）。
const ProviderKindTheme = "theme"

// ProviderKindNotify 通知 / 推送发送通道。
const ProviderKindNotify = "notify"

// ProviderKindEmbedding 文本向量化（embedding）通道。宿主把待向量化文本交给插件，
// 取回同长度的向量数组；宿主在「AI 设置 → 语义检索 · 向量化」没有单独指定模型时，
// 回退使用当前选中的 embedding Provider（契约见下方 EmbeddingRequest / EmbeddingResponse）。
const ProviderKindEmbedding = "embedding"

// ---- 权限词（与 capabilityWords / permissionTable 同源；加词两处都要登记）----

// PermissionSummaryGenerate 「作为摘要生成通道」：宿主把标题 / 正文交给插件，取回一段摘要。
const PermissionSummaryGenerate = "summary.generate"

// PermissionQualityJudge 「作为质量打分通道」：宿主把标题 / 正文交给插件，取回分值与判定。
const PermissionQualityJudge = "quality.judge"

// PermissionClassifyTag 「作为条目分类通道」：宿主把条目交给插件，取回标签 / 分类。
const PermissionClassifyTag = "classify.tag"

// PermissionASRTranscribe 「作为音频转写通道」：宿主把音频地址交给插件，取回转写文本。
const PermissionASRTranscribe = "asr.transcribe"

// PermissionNotifySend 「作为通知推送通道」：宿主把通知内容交给插件发出。
const PermissionNotifySend = "notify.send"

// PermissionEmbeddingGenerate 「作为文本向量化通道」：宿主把待向量化文本交给插件，取回向量数组。
const PermissionEmbeddingGenerate = "embedding.generate"

// AllProviderKinds 全部已知 Provider 类别（宿主列表 / 契约测试枚举用）。
var AllProviderKinds = []string{
	ProviderKindSummary,
	ProviderKindQuality,
	ProviderKindClassify,
	ProviderKindASR,
	ProviderKindTheme,
	ProviderKindNotify,
	ProviderKindEmbedding,
	ProviderKindMemory,
}

// ValidProviderKind 判断 kind 是否已知。
func ValidProviderKind(kind string) bool {
	for _, k := range AllProviderKinds {
		if k == kind {
			return true
		}
	}
	return false
}

// ---- 摘要 summary.generate ----

// SummaryRequest 一次摘要生成请求。
type SummaryRequest struct {
	// ProviderID 插件内声明的 Provider ID（一个插件提供多个通道时区分）。
	ProviderID string `json:"providerId,omitempty"`
	Title      string `json:"title"`
	Content    string `json:"content"`
	// Language 目标语言（宿主口径，如 zh-CN / en）；空 = 插件自行决定。
	Language string `json:"language,omitempty"`
}

// SummaryResponse 摘要结果。
type SummaryResponse struct {
	// Summary 生成的摘要（纯文本，不含 HTML 标签）。
	Summary string `json:"summary"`
	// Error 可选结构化失败说明（正常通过 error 返回；这里保留给需要结构化信息的插件）。
	Error string `json:"error,omitempty"`
}

// ---- 质量 quality.judge ----

// QualityRequest 一次质量打分请求。
type QualityRequest struct {
	ProviderID string `json:"providerId,omitempty"`
	Title      string `json:"title"`
	Content    string `json:"content"`
}

// QualityResponse 质量打分结果。Score 口径由宿主场景约定（0–1 或 0–100 均可，标签为准）。
type QualityResponse struct {
	Score  float64 `json:"score"`
	Label  string  `json:"label,omitempty"`
	Reason string  `json:"reason,omitempty"`
	Error  string  `json:"error,omitempty"`
}

// ---- 分类 classify.tag ----

// ClassifyRequest 一次条目分类请求。
type ClassifyRequest struct {
	ProviderID string      `json:"providerId,omitempty"`
	Feed       model.Feed  `json:"feed"`
	Entry      model.Entry `json:"entry"`
}

// ClassifyResponse 分类结果。Tags 为自由标签；Keep 非 nil 时表达保留 / 丢弃建议。
type ClassifyResponse struct {
	Tags  []string `json:"tags,omitempty"`
	Keep  *bool    `json:"keep,omitempty"`
	Error string   `json:"error,omitempty"`
}

// ---- 转写 asr.transcribe ----

// ASRRequest 一次音频转写请求。
type ASRRequest struct {
	ProviderID string `json:"providerId,omitempty"`
	// AudioURL 音频地址（宿主代抓 / 插件自取由插件网络策略决定）。
	AudioURL string `json:"audioUrl"`
	// Language 提示语言（可选；空 = 自动识别）。
	Language string `json:"language,omitempty"`
}

// ASRResponse 转写结果。
type ASRResponse struct {
	Transcript string `json:"transcript"`
	Language   string `json:"language,omitempty"`
	Error      string `json:"error,omitempty"`
}

// ---- 通知 notify.send ----

// NotifyRequest 一次通知发送请求。
type NotifyRequest struct {
	ProviderID string `json:"providerId,omitempty"`
	Title      string `json:"title"`
	Body       string `json:"body"`
	// EntryID 关联条目（可选；0 = 无关联条目）。
	EntryID int64 `json:"entryId,omitempty"`
}

// NotifyResponse 通知发送结果。
type NotifyResponse struct {
	Delivered bool   `json:"delivered"`
	Error     string `json:"error,omitempty"`
}

// ---- 主题 theme.write ----

// ThemeRequest 一次主题供给 / 应用请求。
//
// 既有 theme.write 走插件动作返回 hostEffects、由前端宿主效果执行器落库；本契约是
// Provider 通道形态：宿主把要应用的主题描述交给选中的主题 Provider，由其返回可用主题。
type ThemeRequest struct {
	ProviderID string `json:"providerId,omitempty"`
	// ExtensionID 主题所属扩展 / 来源标识（可选）。
	ExtensionID string `json:"extensionId,omitempty"`
	// Name 主题名称（可选）。
	Name string `json:"name,omitempty"`
	// Mode 明暗模式（light / dark；可选）。
	Mode string `json:"mode,omitempty"`
	// Colors 配色原文（VS Code 主题 JSON 字符串；可选，由 Provider 自行解释）。
	Colors string `json:"colors,omitempty"`
}

// ThemeResponse 主题供给结果。
type ThemeResponse struct {
	// ThemeID 宿主主题库内的主题 id（Provider 生成或沿用）。
	ThemeID string `json:"themeId,omitempty"`
	// Applied 是否成功供给 / 应用。
	Applied bool `json:"applied"`
	// Error 可选结构化失败说明（正常通过 error 返回）。
	Error string          `json:"error,omitempty"`
	Theme json.RawMessage `json:"theme,omitempty"`
}

// ---- 向量化 embedding.generate ----

// EmbeddingPurpose 向量用途：文档入库（document）与检索查询（query）可能要加不同的模型前缀 / 指令，
// 由插件按自己接的模型决定；宿主只负责如实告知。
type EmbeddingPurpose string

const (
	EmbeddingPurposeDocument EmbeddingPurpose = "document"
	EmbeddingPurposeQuery    EmbeddingPurpose = "query"
)

// EmbeddingRequest 一次文本向量化请求。
type EmbeddingRequest struct {
	ProviderID string           `json:"providerId,omitempty"`
	Inputs     []string         `json:"inputs"`
	Purpose    EmbeddingPurpose `json:"purpose,omitempty"`
	// Model 宿主期望的模型（可选；空 = 插件用自己配置的默认模型，响应里必须回报实际模型名）。
	Model string `json:"model,omitempty"`
}

// EmbeddingResponse 向量化结果。Vectors 必须与 Inputs 等长且每条维度一致。
//
// 维度提示：bge-m3 / qwen3-embedding:0.6b / text-embedding-v4 常见 1024 维，
// text-embedding-3-small 1536 维。宿主首次成功调用后把维度记入 ai.embedding_dim，
// 模型或维度变化触发「重建索引」。
type EmbeddingResponse struct {
	Vectors [][]float32 `json:"vectors"`
	// Model 实际使用的模型名（宿主用它判断模型是否变化、是否需要重建索引）。
	Model string `json:"model,omitempty"`
	Error string `json:"error,omitempty"`
}
