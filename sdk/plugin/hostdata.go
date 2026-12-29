package plugin

// 宿主只读数据 API（通用能力）：插件进程凭自身 token 访问
// GET /api/plugins/:id/host/{feeds,folders,filters,entries}。
// 每个端点都校验插件已启用且对应权限已授予；返回的 ID 一律用字符串，避免大整数在 JSON 中丢精度。
// 这里只定义稳定的公共数据结构，宿主后端与 SDK 客户端共用同一份形状。

type HostFeed struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	URL        string `json:"url,omitempty"`
	SiteURL    string `json:"siteUrl,omitempty"`
	FolderID   string `json:"folderId,omitempty"`
	Type       string `json:"type,omitempty"`
	SourceType string `json:"sourceType,omitempty"`
}

type HostFolder struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ParentID string `json:"parentId,omitempty"`
}

type HostFilter struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Enabled bool   `json:"enabled"`
}

// HostEntry 条目公开字段：Summary 是纯文本摘要（始终存在）；Content 仅在插件已获 entries:full 时下发。
type HostEntry struct {
	ID          string `json:"id"`
	FeedID      string `json:"feedId"`
	FeedTitle   string `json:"feedTitle,omitempty"`
	Title       string `json:"title"`
	URL         string `json:"url,omitempty"`
	Author      string `json:"author,omitempty"`
	PublishedAt string `json:"publishedAt,omitempty"`
	Summary     string `json:"summary,omitempty"`
	Content     string `json:"content,omitempty"`
}

// HostEntriesQuery 宿主条目查询参数。
//
// 目标四选一（保持既有兼容）：View / FolderID / FilterID / FeedIDs；其余维度为可叠加的组合筛选，
// 缺省 = 不限。语义与宿主内容视图列表同口径（文件夹整棵子树、规则仅认 view 智能文件夹等）。
type HostEntriesQuery struct {
	View     string
	FolderID string
	FilterID string
	FeedIDs  []string

	// UnreadOnly 为 nil = 不限已读状态；true = 仅未读；false = 仅已读。
	UnreadOnly *bool
	// StarredOnly 仅取已星标条目。
	StarredOnly bool
	// Keyword 关键词检索（标题 / 正文 / 作者 / 链接）；仅在视图 / 订阅范围内组合时生效。
	Keyword string
	// Before 只取发布时间早于该 RFC3339 时刻的条目（缺省 = 不限）。
	Before string
	// After 只取发布时间晚于该 RFC3339 时刻的条目（与 Before 组成区间，缺省 = 不限）。
	After string
	// Offset 分页偏移（缺省 0）。
	Offset int
	Limit  int
}

type HostFeedsResponse struct {
	Feeds []HostFeed `json:"feeds"`
}

type HostFoldersResponse struct {
	Folders []HostFolder `json:"folders"`
}

type HostFiltersResponse struct {
	Filters []HostFilter `json:"filters"`
}

type HostEntriesResponse struct {
	Entries []HostEntry `json:"entries"`
}

// HostViewKeyNames 宿主内置内容视图 key → 中文展示名（与产品界面口径一致）。
// 插件（如只读分享）需要列视图目标时直接用这份白名单；是否显示某种语言由插件决定。
var HostViewKeyNames = map[string]string{
	"article":      "文章",
	"picture":      "图片",
	"notification": "通知",
	"social":       "社交",
	"video":        "视频",
	"podcast":      "播客",
	"recommended":  "推荐",
}

// HostViewKeys 固定顺序的内置内容视图 key（用于下拉与测试稳定顺序）。
var HostViewKeys = []string{"article", "picture", "notification", "social", "video", "podcast", "recommended"}

// IsHostViewKey 判断是否是合法内置内容视图 key。
func IsHostViewKey(key string) bool {
	_, ok := HostViewKeyNames[key]
	return ok
}
