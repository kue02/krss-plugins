package plugin

import "context"

// 搜索扩展点契约（search.provider）。
//
// 宿主条目搜索（FTS5）之外，插件可以补充结果 / 建议。宿主在本地搜索结果之后合并插件命中，
// 每条结果标明来源插件；单个插件失败 / 超时只跳过它，不影响本地搜索（降级不报错）。
//
// 授权：PermissionSearchProvider（search.provider）。停用 / 卸载插件 ⇒ 其结果不再出现。

// SearchProviderInfo 一个搜索扩展来源的描述。
type SearchProviderInfo struct {
	// ID 插件内来源标识。
	ID string `json:"id"`
	// Label 来源展示名（前端结果上标注用）。
	Label string `json:"label"`
}

// SearchHit 一条插件搜索命中。
type SearchHit struct {
	// ID 插件内条目标识。
	ID string `json:"id"`
	// Title 结果标题。
	Title string `json:"title"`
	// URL 可选原文链接。
	URL string `json:"url,omitempty"`
	// Summary 可选摘要（纯文本）。
	Summary string `json:"summary,omitempty"`
	// Author 可选作者。
	Author string `json:"author,omitempty"`
	// SourceLabel 可选覆盖展示名；缺省时宿主用 SearchProviderInfo.Label。
	SourceLabel string `json:"sourceLabel,omitempty"`
}

// SearchProvider 搜索扩展可选接口。内置轨直接实现；外部轨由宿主经能力派发桥接。
type SearchProvider interface {
	// SearchProviders 本插件声明的搜索来源（可多个）。
	SearchProviders() []SearchProviderInfo
	// Search 按关键词返回补充结果；query 已做空白裁剪。
	Search(ctx context.Context, query string) ([]SearchHit, error)
}

// SearchProviderEntry 一个已登记的搜索来源（带归属插件）。
type SearchProviderEntry struct {
	PluginID string
	Info     SearchProviderInfo
}
