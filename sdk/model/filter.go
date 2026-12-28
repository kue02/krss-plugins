package model

import "time"

// 规则作用范围：全部 / 分类（文件夹）/ 订阅 / 内容类型视图。
// FilterScopeView：ScopeView 指向一个内容类型视图（article/picture/...，或可映射到内容类型的插件声明式视图
// `plugin:<plugin>:<id>`），语义 = 条目所属订阅的内容类型属于所选视图类型（不是保存的筛选视图/智能文件夹）。
const (
	FilterScopeAll    = "all"
	FilterScopeFolder = "folder"
	FilterScopeFeed   = "feed"
	FilterScopeView   = "view"
)

// 规则种类：
//   - rule：命中后执行动作（静音 / 已读 / 星标 / 自动翻译 / webhook…）—— 默认
//   - view：只筛条目、不写任何数据的「保存筛选视图」（侧栏快捷入口），引擎不会执行它
const (
	FilterKindRule = "rule"
	FilterKindView = "view"
)

// 条件可用字段（Handler 校验、前端下拉、引擎求值共用同一份白名单）
const (
	FilterFieldTitle        = "title"
	FilterFieldContent      = "content"
	FilterFieldAuthor       = "author"
	FilterFieldURL          = "url"
	FilterFieldPublishedAt  = "published_at"
	FilterFieldFeedTitle    = "feed_title"
	FilterFieldFeedURL      = "feed_url"
	FilterFieldFeedType     = "feed_type"
	FilterFieldFolder       = "folder"
	FilterFieldHasThumbnail = "has_thumbnail"
	FilterFieldIsRead       = "is_read"
	FilterFieldIsStarred    = "is_starred"
	// FilterFieldAIRelevance（P3）：把「这条与我给的主题相关吗」交给已配置的 AI provider 判断。
	// 条件里的 value 就是那句主题描述；判定结果按 (条目, 主题) 永久缓存，重复不会重复花钱。
	FilterFieldAIRelevance = "ai_relevance"
	// FilterFieldIntent = "intent"：把「这篇内容是否符合这段意图描述（含排除边界）」交给 AI 判定。
	// value = 意图句（≤200 字），只能配 matches；缓存键与 ai_relevance 分开，不串。
	FilterFieldIntent = "intent"
	// 以下四个是 issue #12 阶段二的 AI 质量打分类字段，从 entry_ai_quality 读取。
	// 未打分（没有质量记录）的条目一律视为「不匹配」—— 打分是入库后异步产生的，
	// 因此在打分完成前这些字段不会命中。
	FilterFieldAIQualityScore = "ai_quality_score"
	FilterFieldAICategory     = "ai_category"
	FilterFieldAIIsAd         = "ai_is_ad"
	FilterFieldAIIsClickbait  = "ai_is_clickbait"
)

// 条件可用操作符
const (
	FilterOpContains   = "contains"
	FilterOpExact      = "exact"
	FilterOpRegex      = "regex"
	FilterOpBefore     = "before"
	FilterOpAfter      = "after"
	FilterOpOlderThan  = "older_than"
	FilterOpIsFuture   = "is_future"
	FilterOpIsEmpty    = "is_empty"
	FilterOpIsNotEmpty = "is_not_empty"
	// FilterOpIsRelevant 只配 ai_relevance 使用（value = 主题描述）；要「不相关」用条件的取反。
	FilterOpIsRelevant = "is_relevant"
	// FilterOpMatches 只配 intent 使用（value = 意图句描述）。
	FilterOpMatches = "matches"
	// 以下数值比较操作符只配 ai_quality_score 使用（value 为整数）。
	FilterOpGreaterThan        = "gt"
	FilterOpGreaterThanOrEqual = "gte"
	FilterOpLessThan           = "lt"
	FilterOpLessThanOrEqual    = "lte"
	FilterOpEqual              = "eq"
)

// FilterConditionFields 与 FilterConditionOperators 是合法取值白名单。
var FilterConditionFields = []string{
	FilterFieldTitle,
	FilterFieldContent,
	FilterFieldAuthor,
	FilterFieldURL,
	FilterFieldPublishedAt,
	FilterFieldFeedTitle,
	FilterFieldFeedURL,
	FilterFieldFeedType,
	FilterFieldFolder,
	FilterFieldHasThumbnail,
	FilterFieldIsRead,
	FilterFieldIsStarred,
	FilterFieldAIRelevance,
	FilterFieldIntent,
	FilterFieldAIQualityScore,
	FilterFieldAICategory,
	FilterFieldAIIsAd,
	FilterFieldAIIsClickbait,
}

var FilterConditionOperators = []string{
	FilterOpContains,
	FilterOpExact,
	FilterOpRegex,
	FilterOpBefore,
	FilterOpAfter,
	FilterOpOlderThan,
	FilterOpIsFuture,
	FilterOpIsEmpty,
	FilterOpIsNotEmpty,
	FilterOpIsRelevant,
	FilterOpMatches,
	FilterOpGreaterThan,
	FilterOpGreaterThanOrEqual,
	FilterOpLessThan,
	FilterOpLessThanOrEqual,
	FilterOpEqual,
}

// FilterCondition 一条条件。Logic 表示与「前一条」的连接词（首个条件忽略），Negate 对该条取反。
type FilterCondition struct {
	Logic    string `json:"logic"`
	Negate   bool   `json:"negate"`
	Field    string `json:"field"`
	Operator string `json:"operator"`
	Value    string `json:"value"`
}

// FilterActions 命中后的动作。正反成对（mute/unmute 等），由 UI 保证互斥。
// muted 语义：入库 + read=1 + muted=1（列表默认隐藏，但可回看、可反悔）。
type FilterActions struct {
	Mute       bool `json:"mute"`
	Unmute     bool `json:"unmute"`
	// Fold：折叠（默认列表隐藏在列表底部「查看折叠」回看）；与 mute/unmute/keepOnly 互斥。
	Fold       bool `json:"fold"`
	MarkRead   bool `json:"markRead"`
	MarkUnread bool `json:"markUnread"`
	Star       bool `json:"star"`
	Unstar     bool `json:"unstar"`
	KeepOnly   bool `json:"keepOnly"`
	// Translate / Summarize：给条目打「打开时自动翻译 / 自动摘要」标记。
	// 刻意不在入库时花 AI token —— 打标记，真正翻译发生在用户把这条打开的时候（复用既有 SSE 翻译通道）。
	Translate bool `json:"translate"`
	Summarize bool `json:"summarize"`
	// Webhook：命中后把这一条 POST 给外部地址（WebhookURL），投递失败会写在规则的 last_error 上。
	Webhook    bool   `json:"webhook"`
	WebhookURL string `json:"webhookUrl,omitempty"`
	// PluginActions 插件贡献的动作（55 批）。第一个真实插件是 bark 的「推送到手机」；
	// 引擎 dispatch 时按 (plugin, action) 找执行器，插件没装 / 已停用会写进 last_error。
	PluginActions []PluginActionRef `json:"pluginActions,omitempty"`
}

// PluginActionRef 规则对插件动作的一次引用（55 批插件模块）。
// Config 是该动作自己的配置（插件在 Fields() 里声明形状），原样存、原样传给执行器。
type PluginActionRef struct {
	Plugin string            `json:"plugin"`
	Action string            `json:"action"`
	Config map[string]string `json:"config,omitempty"`
}

// IsEmpty 表示这条规则没有任何动作（视为无效规则）。
func (a FilterActions) IsEmpty() bool {
	return !a.Mute && !a.Unmute && !a.Fold && !a.MarkRead && !a.MarkUnread && !a.Star && !a.Unstar &&
		!a.KeepOnly && !a.Translate && !a.Summarize && !a.Webhook &&
		len(a.PluginActions) == 0
}

// AffectsMute 表示该动作组合会写入 muted 标记（静音或「只保留匹配」的落空分支）。
func (a FilterActions) AffectsMute() bool {
	return a.Mute || a.KeepOnly
}

// AffectsFold 表示该动作组合会写入 folded 标记（折叠）。
func (a FilterActions) AffectsFold() bool {
	return a.Fold
}

// AffectsEntryAI 表示该动作组合会写入条目级的「打开时自动翻译 / 自动摘要」标记。
func (a FilterActions) AffectsEntryAI() bool {
	return a.Translate || a.Summarize
}

// Filter 一条过滤规则（Kind=view 时是「保存筛选视图」，引擎不执行）。
type Filter struct {
	ID        int64
	Name      string
	Enabled   bool
	Position  int
	Kind      string
	ScopeType string
	ScopeID   *int64
	// ScopeIDs 多选范围时的 id 集合（scope_type='feed' 时为订阅 id、='folder' 时为文件夹 id；空 = 用 ScopeID 的单个）。
	ScopeIDs []int64
	// ScopeView 内容类型视图范围（scope_type='view'）：内置内容类型 key，或 `plugin:<plugin>:<id>` 插件视图。
	ScopeView string
	// ContentTypes 视图只在哪些内容类型下显示（空 = 都显示，老行为）。
	ContentTypes []string
	// Icon 视图的自定义图标：`builtin:<key>` / `emoji:<字符>` / `data:image/...`；空 = 用默认图标。
	Icon          string
	Conditions    []FilterCondition
	Actions       FilterActions
	MatchCount    int64
	LastMatchedAt *time.Time
	// LastError / LastErrorAt 是规则执行失败的可见出口（webhook 投递失败、AI 条件判定失败）。
	// 成功一次就清空 —— 规则表上直接能看到「上次为什么没生效」。
	LastError   *string
	LastErrorAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// FilterMatch 一条命中记录（审计 + 反悔依据）。
// EntryTitle / FeedTitle 是列表查询时带出来的（LEFT JOIN），条目被删就是空串 ——
// 命中日志要给人看，只有 entry_id 串没法读。
type FilterMatch struct {
	ID         int64
	FilterID   int64
	EntryID    int64
	EntryTitle string
	FeedTitle  string
	Actions    FilterActions
	CreatedAt  time.Time
}
