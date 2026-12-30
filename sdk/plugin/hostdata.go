package plugin

// 宿主只读数据 API（通用能力）：插件进程凭自身 token 访问
// GET /api/plugins/:id/host/{feeds,folders,filters,entries}。
// 每个端点都校验插件已启用且对应权限已授予；返回的 ID 一律用字符串，避免大整数在 JSON 中丢精度。
// 这里只定义稳定的公共数据结构，宿主后端与 SDK 客户端共用同一份形状。

type HostFeed struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	URL           string `json:"url,omitempty"`
	SiteURL       string `json:"siteUrl,omitempty"`
	FolderID      string `json:"folderId,omitempty"`
	Type          string `json:"type,omitempty"`
	SourceType    string `json:"sourceType,omitempty"`
	IconPath      string `json:"iconPath,omitempty"`
	LastFetchedAt string `json:"lastFetchedAt,omitempty"`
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
	// Read / Starred 条目状态；CreatedAt / UpdatedAt 为 RFC3339 时间。
	Read          bool   `json:"read"`
	Starred       bool   `json:"starred"`
	CreatedAt     string `json:"createdAt,omitempty"`
	UpdatedAt     string `json:"updatedAt,omitempty"`
	ThumbnailURL  string `json:"thumbnailUrl,omitempty"`
	EnclosureURL  string `json:"enclosureUrl,omitempty"`
	EnclosureType string `json:"enclosureType,omitempty"`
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
	// All 取全部订阅（与 View/FolderID/FilterID/FeedIDs/EntryIDs 互斥）。
	All bool `json:"all,omitempty"`
	// EntryIDs 按条目 ID 精确取（1..100 个，保持请求顺序）；
	// 不能与 Keyword/UnreadOnly/StarredOnly/Before/After/BeforeID/AfterID/Sort 组合。
	EntryIDs []string `json:"entryIds,omitempty"`
	// BeforeID / AfterID 按条目自增 ID 范围过滤（十进制正整数字符串）。
	BeforeID string `json:"beforeId,omitempty"`
	AfterID  string `json:"afterId,omitempty"`
	// Sort 排序："" 默认（published_at DESC, id DESC）/ "id_asc" / "id_desc"。
	Sort string `json:"sort,omitempty"`
	// FullContent 需要 entries:full，走全文不截断。
	FullContent bool `json:"fullContent,omitempty"`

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
	Total   int         `json:"total"`
}

// HostStats 宿主未读 / 星标统计（entries:read）。
type HostStats struct {
	TotalUnread  int            `json:"totalUnread"`
	FeedUnread   map[string]int `json:"feedUnread"`   // feedID -> count
	FolderUnread map[string]int `json:"folderUnread"` // folderID -> 子孙文件夹递归合计
	Starred      int            `json:"starred"`      // 全部内容类型星标数
}

// HostEntryIDsQuery 按状态取条目 ID 列表的查询参数。
type HostEntryIDsQuery struct {
	// UnreadOnly 为 nil = 不限已读状态；true = 仅未读；false = 仅已读。
	UnreadOnly *bool `json:"unreadOnly,omitempty"`
	// StarredOnly 仅取已星标条目。
	StarredOnly bool `json:"starredOnly,omitempty"`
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
