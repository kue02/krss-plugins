package plugin

// 同步源契约（sync.source，SDK 0.1.4；0.1.6 新增轻量订阅元数据同步 op=feeds）。
//
// 一句话：插件通过 CapabilityProvider 注册能力 key `sync.source`（与权限词同名），
// 宿主按周期调用它拉取（op=pull）订阅与条目，并把用户在 Krss 里的显式状态变更
// 通过 op=push 回写给插件。载荷是 JSON（SyncRequest / SyncResponse），对象不直传。
//
// 语义约定（宿主侧实现见 backend/internal/service/plugin_sync_source_service.go）：
//   - pull：宿主带 Cursor 调用，插件按页返回 SyncPullResult；宿主只在 Done=true 时
//     持久化 NextCursor。ReplaceFeeds=true 表示本轮携带完整订阅清单（全量对账），
//     Feeds 为空即「远端没有订阅」。NextCursor 与上次相同且 Done=false 视为契约违规。
//   - push：宿主把用户显式操作（已读/未读、星标/取消星标）打包成 Changes 发送；
//     插件按 Accepted / Failed 回报，Failed.Retryable 仅提示宿主是否值得马上重试，
//     无论可重试与否宿主都会保留该变更等待下一轮重试。
//   - 单次 RPC 最长 5 分钟（宿主能力派发对 sync.source 走长预算），宿主单次调用
//     ctx 超时 4 分钟；插件应保证单次调用只发有限次上游请求（建议 1 页 = 1 次请求）。

const (
	// CapabilityKeySyncSource 同步源能力 key：与权限词同名（conformance 规则：
	// 能力 key 必须是合法权限词，且 manifest permissions 必须声明它）。
	CapabilityKeySyncSource = PermissionSyncSource

	// SyncOp pull / push：SyncRequest.Op 的两个取值。
	SyncOpPull = "pull"
	SyncOpPush = "push"
	// SyncOpFeeds 轻量订阅元数据快照：只返回完整订阅清单（SyncFeedsResult.Feeds），
	// 不返回条目、不消费/推进游标、不触发条目映射与 outbox。插件需在 manifest sync.metadataSync=true 声明支持。
	SyncOpFeeds = "feeds"

	// 回写动作（SyncChange.Action 的取值）。
	SyncActionRead   = "read"
	SyncActionUnread = "unread"
	SyncActionStar   = "star"
	SyncActionUnstar = "unstar"
)

// SyncRequest 一次同步源能力调用的入参。
type SyncRequest struct {
	Op      string       `json:"op"`
	Cursor  string       `json:"cursor,omitempty"`
	Changes []SyncChange `json:"changes,omitempty"`
	// IconHashes 宿主侧已经落盘的订阅图标指纹（key = SyncFeed.Key，value = 图标内容 hash）。
	// 插件据此判断哪些远端图标宿主已有，避免每轮重复拉取图标数据并放大同步载荷。
	// 宿主没有/已清掉该订阅的远端图标时 key 缺省或 value 为空，插件应重新携带 IconData。
	IconHashes map[string]string `json:"iconHashes,omitempty"`
	// FeedCreate / FeedUpdate / FeedDelete 对应 op=feed.create/update/delete 的载荷。
	FeedCreate *SyncFeedCreateRequest `json:"feedCreate,omitempty"`
	FeedUpdate *SyncFeedUpdateRequest `json:"feedUpdate,omitempty"`
	FeedDelete *SyncFeedDeleteRequest `json:"feedDelete,omitempty"`
}

// SyncResponse 一次同步源能力调用的出参。
type SyncResponse struct {
	Op   string          `json:"op"`
	Pull *SyncPullResult `json:"pull,omitempty"`
	Push *SyncPushResult `json:"push,omitempty"`
	// Feeds 对应 op=feeds 的轻量订阅元数据结果（完整清单）。
	Feeds *SyncFeedsResult `json:"feeds,omitempty"`
	// FeedCreate / FeedUpdate / FeedDelete 对应订阅变更结果；Error 是通用结构化失败。
	FeedCreate *SyncFeedCreateResult `json:"feedCreate,omitempty"`
	FeedUpdate *SyncFeedUpdateResult `json:"feedUpdate,omitempty"`
	FeedDelete *SyncFeedDeleteResult `json:"feedDelete,omitempty"`
	Error      *SyncError            `json:"error,omitempty"`
}

// SyncFeed 远端的一条订阅（拉取结果里 ReplaceFeeds=true 时随 Feeds 返回）。
// Key 是远端稳定 id（宿主用它做映射主键，不靠 URL 认订阅）。
type SyncFeed struct {
	Key         string `json:"key"`
	URL         string `json:"url"`
	SiteURL     string `json:"siteUrl,omitempty"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Type        string `json:"type,omitempty"`
	Folder      string `json:"folder,omitempty"`
	IconURL     string `json:"iconUrl,omitempty"`
	// IconHash 是远端图标的内容指纹（宿主按它生成确定性文件名并写 feeds.icon_path）。
	// 空 = 远端当前没有图标（宿主应清理此前同步的远端图标并回落 favicon 兜底）。
	// 非空但 IconData 为空 = 宿主已通过 SyncRequest.IconHashes 声明持有同一指纹，插件无需重复携带。
	IconHash     string `json:"iconHash,omitempty"`
	IconMimeType string `json:"iconMimeType,omitempty"`
	// IconData 是图标原始字节的标准 base64（不含 data: 前缀）。仅当宿主未持有 IconHash 时携带。
	IconData string `json:"iconData,omitempty"`
	// Fields 插件声明的额外订阅字段（SyncCapabilities.FeedFields）在远端的当前值：字段 id → 原始文本。
	// 宿主不解析内容，只原样存储并在编辑弹层回显、在 feed.update 时回传。
	Fields map[string]string `json:"fields,omitempty"`
}

// SyncEntry 远端的一条条目。Key / FeedKey 是远端稳定 id（映射主键）。
type SyncEntry struct {
	Key           string `json:"key"`
	FeedKey       string `json:"feedKey"`
	URL           string `json:"url"`
	Title         string `json:"title,omitempty"`
	Author        string `json:"author,omitempty"`
	Content       string `json:"content,omitempty"`
	PublishedAt   string `json:"publishedAt,omitempty"` // RFC3339
	ThumbnailURL  string `json:"thumbnailUrl,omitempty"`
	EnclosureURL  string `json:"enclosureUrl,omitempty"`
	EnclosureType string `json:"enclosureType,omitempty"`
	Read          bool   `json:"read"`
	Starred       bool   `json:"starred"`
}

// SyncPullResult 一次 pull 调用的结果（一页）。
type SyncPullResult struct {
	NextCursor   string      `json:"nextCursor"`
	Done         bool        `json:"done"`
	ReplaceFeeds bool        `json:"replaceFeeds,omitempty"`
	Feeds        []SyncFeed  `json:"feeds,omitempty"`
	Entries      []SyncEntry `json:"entries,omitempty"`
}

// SyncFeedsResult 一次 op=feeds 轻量调用的结果：完整订阅清单快照。
// Feeds 必须是显式数组（远端没有订阅时返回 []，不能缺省或 null）；宿主只在收到非 nil 数组时
// 才按完整清单对账，缺字段/null 视为异常响应并跳过，不删除本地任何订阅。
type SyncFeedsResult struct {
	Feeds []SyncFeed `json:"feeds"`
}

// SyncChange 一条状态回写：entryKey + action（read/unread/star/unstar）。
type SyncChange struct {
	EntryKey string `json:"entryKey"`
	Action   string `json:"action"`
}

// SyncPushRequest 一次 push 调用的 Changes 载荷（SyncRequest.Changes 的文档化形状）。
type SyncPushRequest struct {
	Changes []SyncChange `json:"changes"`
}

// SyncPushFailure 一条回写失败。Retryable 仅表示是否值得马上重试，宿主都会保留待重试。
// Code 可选：与 SyncError.Code 使用同一套通用取值；not_found 表示远端条目已不存在，
// 宿主据此清理该远端 key 的映射并继续处理同一本地条目的其它别名，不把缺口拖成重试风暴。
type SyncPushFailure struct {
	EntryKey  string `json:"entryKey"`
	Action    string `json:"action"`
	Error     string `json:"error"`
	Retryable bool   `json:"retryable"`
	Code      string `json:"code,omitempty"`
}

// SyncPushResult 一次 push 调用的结果：逐条回报接受与失败，不得把失败吞成成功。
type SyncPushResult struct {
	Accepted []SyncChange      `json:"accepted,omitempty"`
	Failed   []SyncPushFailure `json:"failed,omitempty"`
}

// ---- 订阅变更能力（sync.source 通用扩展，SDK 0.1.4 向后兼容新增）----
//
// sync.source 能力除 pull/push 外，还支持通用订阅写操作：
//   - op=feed.create：在远端创建订阅（POST），返回 SyncFeedCreateResult.Feed；
//   - op=feed.update：按远端 feedKey 更新订阅（PUT），返回 SyncFeedUpdateResult.Feed；
//   - op=feed.delete：按远端 feedKey 删除订阅（DELETE；404 视为远端已不存在，AlreadyGone=true）。
//
// 语义约定：
//   - 所有载荷/结果都放在 SyncRequest / SyncResponse 的对应字段里；错误不通过 RPC 传输错误丢，
//     而是放在 SyncResponse.Error（SyncError），宿主据此把 Code/Message 原样映射给前端。
//   - SyncFeed.Fields 是插件声明的额外订阅字段（见 Manifest.Sync.FeedFields）在远端的当前值：
//     key = 字段 id，value = 当前文本值。插件负责解释字段含义并在 create/update 时映射到自家 API；
//     宿主不解析、不校验、不执行这些字段。
//   - SyncCapabilities 由插件 manifest 的 "sync" 段声明（宿主信任边界），用于告诉宿主：
//     支持哪些订阅写操作、编辑弹层展示哪些额外字段、是否允许嵌套文件夹、新增订阅是否交给本插件。
const (
	// SyncOpFeedCreate / SyncOpFeedUpdate / SyncOpFeedDelete：SyncRequest.Op 的订阅变更取值。
	SyncOpFeedCreate = "feed.create"
	SyncOpFeedUpdate = "feed.update"
	SyncOpFeedDelete = "feed.delete"

	// SyncFeedFieldContextEdit / Create：额外字段出现的位置（默认只 edit）。
	SyncFeedFieldContextEdit   = "edit"
	SyncFeedFieldContextCreate = "create"

	// SyncFeedOperationCreate / Update / Delete：SyncCapabilities.FeedOperations 取值。
	SyncFeedOperationCreate = "create"
	SyncFeedOperationUpdate = "update"
	SyncFeedOperationDelete = "delete"

	// SyncErrorCode*：SyncError.Code 的通用取值（宿主映射 HTTP 状态；插件可只选这些）。
	SyncErrorCodeInvalid       = "invalid"        // 参数/规则校验失败（上游 400/422）→ 400
	SyncErrorCodeConflict      = "conflict"       // 冲突/重复（上游 409 或重复 URL）→ 409
	SyncErrorCodeNotFound      = "not_found"      // 远端对象不存在（上游 404）→ 404
	SyncErrorCodeUnauthorized  = "unauthorized"   // 未认证/无权限（上游 401/403）→ 409
	SyncErrorCodeNotConfigured = "not_configured" // 插件未配置（如缺服务器地址/Token）→ 400
	SyncErrorCodeDisabled      = "disabled"       // 插件/能力不可用 → 409
	SyncErrorCodeUnsupported   = "unsupported"    // 插件不支持该操作/字段 → 400
	SyncErrorCodeUpstream      = "upstream"       // 上游 5xx / 网络错误 → 502
)

// SyncCapabilities 插件 manifest 的 "sync" 段：通用同步源订阅能力声明。
// 宿主只按声明做路由、渲染与约束（不写死任何具体同步源的字段名/语义）。
type SyncCapabilities struct {
	// FeedOperations 支持的订阅变更操作：create / update / delete。
	// 缺省 = 不支持任何写操作（旧插件只读行为不变）。
	FeedOperations []string `json:"feedOperations,omitempty"`
	// FeedFields 插件额外订阅字段声明：宿主在订阅编辑弹层通用渲染，保存时原样回传插件。
	FeedFields []SyncFeedField `json:"feedFields,omitempty"`
	// AllowNestedFolders 是否允许把托管订阅放进嵌套文件夹（有父级的文件夹）。
	// nil / true = 允许（旧行为）；false = 拒绝并提示，新增订阅也受此约束。
	AllowNestedFolders *bool `json:"allowNestedFolders,omitempty"`
	// NewFeed 新增订阅路由声明：开启后宿主把新增订阅先交给本插件创建（作为 plugin 托管订阅）。
	NewFeed *SyncNewFeedPolicy `json:"newFeed,omitempty"`
	// MetadataSync 是否支持轻量订阅元数据同步（op=feeds）：只返回完整订阅清单（含 Fields），
	// 不返回条目、不推进游标。缺省 false：旧插件不做轻量轮询/按需元数据刷新，自动回退跳过、不报错。
	MetadataSync bool `json:"metadataSync,omitempty"`
}

// SyncFeedField 插件声明的一个额外订阅字段（通用表单字段描述）。
// 宿主只负责渲染与回传原始文本；字段语义、校验、发送给上游全部由插件负责。
type SyncFeedField struct {
	ID          string   `json:"id"`
	Label       string   `json:"label"`
	Type        string   `json:"type"` // text | textarea | select | password
	Placeholder string   `json:"placeholder,omitempty"`
	Help        string   `json:"help,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Options     []Option `json:"options,omitempty"` // type=select 时的候选值
	Default     string   `json:"default,omitempty"`
	// Contexts 字段出现的位置：edit / create；缺省 = ["edit"]。
	Contexts []string `json:"contexts,omitempty"`
}

// SyncNewFeedPolicy 新增订阅路由策略：插件设置里 enabledSettingKey（switch 类型，值 "true"）开启时，
// 宿主把 Krss 的新增订阅先调用本插件的 feed.create，成功后再在本地产成 plugin 托管订阅并建立映射。
// 宿主不解释该设置键的业务含义，只读取插件设置值并路由/回显错误。
type SyncNewFeedPolicy struct {
	EnabledSettingKey string `json:"enabledSettingKey"`
}

// SyncError 订阅变更失败的结构化错误（宿主按 Code 映射 HTTP 状态，Message 原样展示给用户）。
type SyncError struct {
	Code           string `json:"code"`
	Message        string `json:"message"`
	UpstreamStatus int    `json:"upstreamStatus,omitempty"`
	Retryable      bool   `json:"retryable,omitempty"`
}

// SyncFeedCreateRequest op=feed.create 的入参。
type SyncFeedCreateRequest struct {
	URL string `json:"url"`
	// Title 可选：用户填写的标题；空 = 由远端取默认标题。
	Title string `json:"title,omitempty"`
	// Folder 可选：目标顶层文件夹名（对应远端分类）；nil = 交给远端默认分类。
	Folder *string `json:"folder,omitempty"`
	// Fields 插件声明的额外字段 id → 原始文本值（可选）。
	Fields map[string]string `json:"fields,omitempty"`
}

// SyncFeedUpdateRequest op=feed.update 的入参。nil 指针表示该维度不改；Fields 允许清空字段（传空串）。
type SyncFeedUpdateRequest struct {
	FeedKey string  `json:"feedKey"`
	Title   *string `json:"title,omitempty"`
	URL     *string `json:"url,omitempty"`
	// Folder 非 nil = 要移动文件夹；指向空串 = 移到根目录（是否支持由插件决定并返回 SyncError）。
	Folder *string `json:"folder,omitempty"`
	// Fields 非 nil = 更新这些额外字段（未出现的字段不改；出现空串 = 清空）。
	Fields map[string]string `json:"fields,omitempty"`
}

// SyncFeedDeleteRequest op=feed.delete 的入参。
type SyncFeedDeleteRequest struct {
	FeedKey string `json:"feedKey"`
}

// SyncFeedCreateResult / SyncFeedUpdateResult：成功时返回远端最新订阅状态（含 Fields）。
type SyncFeedCreateResult struct {
	Feed *SyncFeed `json:"feed,omitempty"`
}

type SyncFeedUpdateResult struct {
	Feed *SyncFeed `json:"feed,omitempty"`
}

// SyncFeedDeleteResult：Deleted=true 表示远端已删除；AlreadyGone=true 表示远端 404（同样可继续清本地）。
type SyncFeedDeleteResult struct {
	Deleted     bool `json:"deleted,omitempty"`
	AlreadyGone bool `json:"alreadyGone,omitempty"`
}
