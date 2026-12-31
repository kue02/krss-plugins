package plugin

// 外部记忆（memory）Provider 契约：宿主把当前工作上下文交给选中的记忆 Provider，
// 取回只读的记忆条目供推荐排序做小幅情境加分。宿主侧只读、临时、不写回画像 / 偏好 / 约束。
//
// 与 summary / quality 等扩展 Provider 同一套模型：插件在 ProviderProvider.Providers()
// 里声明 kind=memory 的 ProviderDescriptor，宿主经通用能力派发入口（/capabilities/<权限词>）
// 把 MemoryRequest 交给插件，拿回 MemoryResponse；未选中 / 失败 / 超时 / 响应 Error 非空时
// 宿主静默回落，零回归。

// ProviderKindMemory 外部记忆通道类别。
const ProviderKindMemory = "memory"

// PermissionMemoryContext 「作为外部记忆通道」：按当前工作上下文返回只读记忆条目，
// 宿主不把候选条目全文 / 大量用户数据外发，也不把记忆内容写回长期画像。
const PermissionMemoryContext = "memory.context"

// MemoryRequest 一次外部记忆召回请求。
type MemoryRequest struct {
	// ProviderID 插件内声明的 Provider ID（一个插件提供多个记忆通道时区分）。
	ProviderID string            `json:"providerId,omitempty"`
	Limit      int               `json:"limit,omitempty"`
	Cursor     string            `json:"cursor,omitempty"`
	Query      string            `json:"query,omitempty"`
	// UserID 宿主当前用户 id（可得时带上；空 = 单用户本地实例）。
	UserID  string            `json:"userId,omitempty"`
	Context map[string]string `json:"context,omitempty"`
}

// MemoryItem 一条只读记忆条目。
type MemoryItem struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Summary    string   `json:"summary,omitempty"`
	Text       string   `json:"text,omitempty"`
	Keywords   []string `json:"keywords,omitempty"`
	URL        string   `json:"url,omitempty"`
	Source     string   `json:"source,omitempty"`
	Confidence float64  `json:"confidence,omitempty"`
	UpdatedAt  string   `json:"updatedAt,omitempty"`
}

// MemoryResponse 记忆召回结果。Items 为空表示当前无可用记忆；Error 非空时宿主按失败静默降级。
type MemoryResponse struct {
	Items           []MemoryItem `json:"items"`
	CacheTTLSeconds int          `json:"cacheTtlSeconds,omitempty"`
	Error           string       `json:"error,omitempty"`
}
