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

// HostSemanticSearchQuery 语义搜索参数（需 entries:read）。
// 宿主优先走向量语义检索；未配置 / 不可用时自动回退关键词并标记 Fallback="keyword"。
type HostSemanticSearchQuery struct {
	Query       string `json:"query"`
	Limit       int    `json:"limit,omitempty"`
	Offset      int    `json:"offset,omitempty"`
	FeedID      string `json:"feedId,omitempty"`
	UnreadOnly  bool   `json:"unreadOnly,omitempty"`
	StarredOnly bool   `json:"starredOnly,omitempty"`
}

// HostSemanticHit 语义命中：条目摘要 + 相似度（1 - cosine 距离，0–1，越大越像；关键词回退时为 0）。
// JSON 字段名为 score（与设计 §3.5 / MCP search_semantic 契约一致）。
type HostSemanticHit struct {
	Entry      HostEntry `json:"entry"`
	Similarity float64   `json:"score,omitempty"`
}

// HostSemanticSearchResponse 语义搜索结果。
type HostSemanticSearchResponse struct {
	Query          string            `json:"query"`
	Mode           string            `json:"mode"`               // semantic | keyword
	Fallback       string            `json:"fallback,omitempty"` // 空=语义正常；"keyword"=已回退关键词
	FallbackReason string            `json:"fallbackReason,omitempty"`
	Total          int               `json:"total"`
	Hits           []HostSemanticHit `json:"hits"`
}

// HostSimilarQuery 找相似参数（需 entries:read；目标条目未嵌入时宿主按需现算）。
type HostSimilarQuery struct {
	EntryID string `json:"entryId"`
	Limit   int    `json:"limit,omitempty"`
}

// HostSimilarResponse 找相似结果；入口条目自身不在 Hits 里。
type HostSimilarResponse struct {
	EntryID string            `json:"entryId"`
	Hits    []HostSemanticHit `json:"hits"`
}

// HostEmbeddingStatus 宿主语义检索索引状态（entries:read；只读，不含重建 / 回填写操作）。
// 插件调用 HostSemanticSearch / HostSimilarEntries 前可先看 Configured / Ready，避免无谓调用；
// 未配置或未就绪时语义搜索会自动回退关键词，找相似会返回「语义检索不可用」。
type HostEmbeddingStatus struct {
	Configured   bool   `json:"configured"`
	Ready        bool   `json:"ready"`
	Source       string `json:"source,omitempty"`       // ai | plugin
	ProviderName string `json:"providerName,omitempty"` // 所选 provider 显示名
	Model        string `json:"model,omitempty"`
	Dim          int    `json:"dim"`
	Embedded     int    `json:"embedded"`
	Failed       int    `json:"failed"`
	Pending      int    `json:"pending"`
	LimitReached bool   `json:"limitReached"`
	NeedsRebuild bool   `json:"needsRebuild"`
	Running      bool   `json:"running"`
	ScopeDays    int    `json:"scopeDays"`
	MaxEntries   int    `json:"maxEntries"`
	Reason       string `json:"reason,omitempty"`  // 不可用原因码：not_configured / invalid_config / stale / empty ...
	Message      string `json:"message,omitempty"` // 人类可读说明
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

// HostTag Jev 受控标签库中的标签（迁移 95）。
type HostTag struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Slug        string   `json:"slug"`
	Type        string   `json:"type"`
	Aliases     []string `json:"aliases"`
	Description string   `json:"description,omitempty"`
	RefCount    int      `json:"refCount"`
	Status      string   `json:"status"`
	MergedInto  string   `json:"mergedInto,omitempty"`
	Preference  string   `json:"preference,omitempty"`
	FirstSeenAt string   `json:"firstSeenAt,omitempty"`
	CreatedAt   string   `json:"createdAt,omitempty"`
	UpdatedAt   string   `json:"updatedAt,omitempty"`
}

// HostEntryTag 条目上的标签关联。
type HostEntryTag struct {
	Tag        HostTag `json:"tag"`
	Source     string  `json:"source"`
	Confidence float64 `json:"confidence"`
}

// HostRecommendPreferences 推荐设置（只读快照；插件可据此展示当前档位）。
type HostRecommendPreferences struct {
	TopicLevels         map[string]string `json:"topicLevels"`
	FeedLevels          map[string]string `json:"feedLevels"`
	DailySourceCap      int               `json:"dailySourceCap"`
	ExplorationEnabled  bool              `json:"explorationEnabled"`
	NewSourceEnabled    bool              `json:"newSourceEnabled"`
	RevisitEnabled      bool              `json:"revisitEnabled"`
	SessionStableMinute int               `json:"sessionStableMinutes"`
}
