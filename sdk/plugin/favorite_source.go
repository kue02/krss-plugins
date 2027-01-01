package plugin

import (
	"context"
	"errors"
	"strings"
)

// 收藏来源扩展点契约（favorites.sync / favorites.write）。
//
// 插件实现 FavoriteSourceProvider 可选接口即可登记收藏来源；外部插件进程经既有能力派发
// （/capabilities/favorites.sync|favorites.write）由宿主桥接，两侧同形
// （见 registry 枚举方法与宿主 plugin_favorite_source.go）。SDK 的 NewCapabilityHost 会为
// FavoriteSourceProvider 自动注册两个能力 handler，插件作者无需手写 CapabilityProvider。
//
// 授权：
//   - 拉取 / 列出收藏、范围分页、正文解析、公开账号刷新与拉取：PermissionFavoritesSync；
//   - 取消收藏、公开账号解析：PermissionFavoritesWrite；
//   - 停用 / 卸载插件 ⇒ 其来源与收藏条目一并从收藏页消失（注册表不保留残留）。

// FavoriteSourceDescriptor 一个插件提供的收藏来源描述。
type FavoriteSourceDescriptor struct {
	// ID 插件内来源标识；与插件 id 组合后在宿主内全局唯一（宿主注入插件前缀，不允许覆盖内置 id）。
	ID string `json:"id"`
	// Label 来源展示名（如「B 站收藏」）。
	Label string `json:"label"`
	// Description 可选补充说明。
	Description string `json:"description,omitempty"`
	// IconURL 可选图标地址（插件自带静态资源，与其它来源图标同口径）。
	IconURL string `json:"iconUrl,omitempty"`
	// Order 排序权重（数值小的靠前；缺省按 id 稳定排序）。
	Order int `json:"order,omitempty"`
	// CredentialSite 非空：宿主用站点凭证库的账号列表做来源账号、来源卡片 Cookie/扫码登录入口、
	// 同步时逐账号调用插件并在 Pull 请求里带 AccountID；插件用 Host.CredentialsForAccount 取该账号字段。
	CredentialSite string `json:"credentialSite,omitempty"`
	// LoginSite 与插件登录动作 loginSite 同口径（前端按它找扫码登录 action）。
	LoginSite string `json:"loginSite,omitempty"`
	// SupportsPublicAccounts = 插件实现 FavoritePublicAccountProvider。
	SupportsPublicAccounts bool `json:"supportsPublicAccounts,omitempty"`
	// SupportsScopes = 插件实现 FavoriteScopeProvider（收藏夹/列表维度分页）。
	SupportsScopes bool `json:"supportsScopes,omitempty"`
	// CookieHint 可选提示（无凭证时显示；通用文案，插件自行填写，不再限定 Cookie）。
	CookieHint string `json:"cookieHint,omitempty"`
	// CredentialInputs 凭证输入声明（通用：Cookie / Token / API Key 等均可）。
	// 未声明（空）时宿主按兼容旧行为渲染 Cookie 多行输入并保存到 cookie 字段；
	// 声明后宿主按声明逐项渲染输入框，保存时按字段表写入凭证库该站点的对应字段。
	CredentialInputs []FavoriteCredentialInput `json:"credentialInputs,omitempty"`
}

// FavoriteCredentialInput 收藏来源声明的一项凭证输入（通用，不限于 Cookie）。
// 宿主据此渲染来源卡片里的输入框，并把保存的值写入凭证库该站点的 Field 字段；
// 插件在 Pull / CredentialsForAccount 时按 Field 读取（如 token）。
type FavoriteCredentialInput struct {
	// Field 凭证库字段名（cookie / token / apiKey …）；保存到站点凭证库的该字段。
	Field string `json:"field"`
	// Label 输入框标签（插件下发的界面文案，宿主不硬编码站点文案）。
	Label string `json:"label"`
	// Placeholder 可选输入占位提示。
	Placeholder string `json:"placeholder,omitempty"`
	// Help 可选说明文字（展示在输入框下方）。
	Help string `json:"help,omitempty"`
	// Secret 是否按密码输入（掩码显示）。
	Secret bool `json:"secret,omitempty"`
	// Multiline 是否多行输入（Cookie 等长串用 true）。
	Multiline bool `json:"multiline,omitempty"`
	// Required 保存时是否必填。
	Required bool `json:"required,omitempty"`
}

// FavoriteStats 条目展示元数据（宿主落 favorites.stats_json，前端列表 / 详情属性行展示）。
type FavoriteStats struct {
	// Language 主要语言（如 Go / TypeScript）。
	Language string `json:"language,omitempty"`
	// LanguageColor 语言色 #RRGGBB（可选；插件给，宿主不硬编码语言表）。
	LanguageColor string `json:"languageColor,omitempty"`
	// HasStars 是否带星标数（区分「0 星」与「没有星标字段」）。
	HasStars bool `json:"hasStars,omitempty"`
	// Stars 星标数。
	Stars int `json:"stars,omitempty"`
	// License 协议（SPDX 或通用名，如 MIT / Apache-2.0）。
	License string `json:"license,omitempty"`
	// UpdatedAt 外部内容最近更新时间（RFC3339）。
	UpdatedAt string `json:"updatedAt,omitempty"`
	// LatestRelease 最新版本号 / tag；空 = 没有。
	LatestRelease string `json:"latestRelease,omitempty"`
	// LatestReleaseURL 最新版本页面地址。
	LatestReleaseURL string `json:"latestReleaseUrl,omitempty"`
	// LatestReleaseAt 最新版本发布时间（RFC3339，可选）。
	LatestReleaseAt string `json:"latestReleaseAt,omitempty"`
	// Platforms 支持的平台标识（确定性顺序，如 macos / windows / linux / ios / android / docker / web / cli）。
	Platforms []string `json:"platforms,omitempty"`
}

// FavoriteItem 一条收藏在宿主侧的投影（字段对齐宿主收藏模型，不含站点私有登录态）。
type FavoriteItem struct {
	// ID 插件内条目标识；与来源组合后宿主据此去重 / 定位。
	ID string `json:"id"`
	// Title 条目标题（纯文本）。
	Title string `json:"title"`
	// URL 条目原文链接。
	URL string `json:"url"`
	// Author 可选作者 / UP 主。
	Author string `json:"author,omitempty"`
	// AuthorURL 可选作者主页链接。
	AuthorURL string `json:"authorUrl,omitempty"`
	// FeedTitle 可选所属订阅 / 合集名。
	FeedTitle string `json:"feedTitle,omitempty"`
	// PublishedAt RFC3339 时间（可选；空 = 未知）。
	PublishedAt string `json:"publishedAt,omitempty"`
	// SavedAt 收藏到该来源的时间（RFC3339，可选；空 = 插件未提供，宿主按 sync 时间递减兜底并保留已有值）。
	SavedAt string `json:"savedAt,omitempty"`
	// Kind 可选内容形态：video / article / picture / podcast / notification / social / other
	// （空或 auto = 宿主按来源与链接自动分类；非法值忽略并回退自动分类）。
	// 插件声明后宿主优先采用，但用户手动标注（kind_source=manual）仍优先且不被同步覆盖。
	Kind string `json:"kind,omitempty"`
	// Summary 可选摘要（纯文本）。
	Summary string `json:"summary,omitempty"`
	// ImageURL 可选封面 / 配图地址。
	ImageURL string `json:"imageUrl,omitempty"`
	// Content 条目自带正文 HTML（可选）。
	Content string `json:"content,omitempty"`
	// Meta 插件不透明扩展（落 favorites.source_meta，用于取消 / 定位）。
	Meta string `json:"meta,omitempty"`
	// Stats 条目展示元数据（可选）。
	Stats *FavoriteStats `json:"stats,omitempty"`
}

// FavoriteList 一次分页拉取结果。
type FavoriteList struct {
	// Items 本页收藏；空切片 = 本页无更多。
	Items []FavoriteItem `json:"items"`
	// NextCursor 下一页游标；空 + Done=true 表示已到末尾。
	NextCursor string `json:"nextCursor,omitempty"`
	// Done 是否已全部拉完（true 时不再翻页）。
	Done bool `json:"done"`
	// Truncated 本轮被截断（宿主保留未返回的旧条目，下次续拉）。
	Truncated bool `json:"truncated,omitempty"`
	// Warnings 非致命告警（宿主记日志 / 展示，不算失败）。
	Warnings []string `json:"warnings,omitempty"`
}

// FavoriteRef 取消收藏的定位引用。
type FavoriteRef struct {
	// SourceID 来源标识（与描述符 ID 一致）。
	SourceID string `json:"sourceId"`
	// ItemID 插件内条目标识。
	ItemID string `json:"itemId"`
	// URL 可选原文链接（插件侧兜底定位用）。
	URL string `json:"url,omitempty"`
	// AccountID 可选账号标识（多账号来源取对应凭证）。
	AccountID string `json:"accountId,omitempty"`
	// Meta 入库时插件给的 source_meta（取消时原样带回）。
	Meta string `json:"meta,omitempty"`
}

// FavoritePullRequest 分页拉取某来源的请求。
type FavoritePullRequest struct {
	// SourceID 来源标识（与描述符 ID 一致）。
	SourceID string `json:"sourceId"`
	// AccountID 账号标识（凭证库账号 ID；空 = 当前选中 / 默认账号）。
	AccountID string `json:"accountId,omitempty"`
	// Cursor 下一页游标；空 = 第一页。
	Cursor string `json:"cursor,omitempty"`
}

// FavoriteError 结构化收藏错误（宿主映射冷却 / 登录提示，不把原始错误直接泼到界面）。
type FavoriteError struct {
	// Code login_required | risk_control | rate_limited | not_found | other。
	Code string `json:"code"`
	// Message 可读说明。
	Message string `json:"message"`
	// RetryAfterSeconds 建议重试等待秒数（risk_control / rate_limited 时可带；0 = 未给出）。
	RetryAfterSeconds int `json:"retryAfterSeconds,omitempty"`
}

// Error 实现 error。
func (e *FavoriteError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return e.Code
}

// 收藏错误 code 常量。
const (
	FavoriteErrorLoginRequired = "login_required"
	FavoriteErrorRiskControl   = "risk_control"
	FavoriteErrorRateLimited   = "rate_limited"
	FavoriteErrorNotFound      = "not_found"
	FavoriteErrorOther         = "other"
)

// FavoriteErrorCodes 全部已知的收藏错误码（排序）。
var FavoriteErrorCodes = []string{
	FavoriteErrorLoginRequired,
	FavoriteErrorNotFound,
	FavoriteErrorOther,
	FavoriteErrorRateLimited,
	FavoriteErrorRiskControl,
}

// ValidFavoriteErrorCode 判断 code 是不是已知的收藏错误码（空串不算合法码）。
// 外部轨 / 宿主边界在把第三方回传的 code 落到 FavoriteError.Code 前应先用它校验，
// 未知码归一为 FavoriteErrorOther，不冒充合法码。
func ValidFavoriteErrorCode(code string) bool {
	for _, item := range FavoriteErrorCodes {
		if item == code {
			return true
		}
	}
	return false
}

// NewFavoriteError 构造一个结构化收藏错误。
// code 会先去除首尾空白并按收藏五码白名单校验，空码或未知码统一归一为 FavoriteErrorOther，
// 不把任意字符串当作宿主认识的合法引导码。
func NewFavoriteError(code, message string, retryAfterSeconds int) *FavoriteError {
	code = strings.TrimSpace(code)
	if !ValidFavoriteErrorCode(code) {
		code = FavoriteErrorOther
	}
	return &FavoriteError{Code: code, Message: message, RetryAfterSeconds: retryAfterSeconds}
}

// AsFavoriteError 把任意 error 归一成 *FavoriteError：已是 FavoriteError 原样返回；
// 其它错误归为 code=other。
func AsFavoriteError(err error) *FavoriteError {
	if err == nil {
		return nil
	}
	var fe *FavoriteError
	if errors.As(err, &fe) && fe != nil {
		return fe
	}
	return &FavoriteError{Code: FavoriteErrorOther, Message: err.Error()}
}

// FavoriteSourceProvider 收藏来源可选扩展点。内置轨直接实现；外部轨由宿主经能力派发桥接。
type FavoriteSourceProvider interface {
	// FavoriteSources 本插件声明的收藏来源（可多个）。
	FavoriteSources() []FavoriteSourceDescriptor
	// PullFavorites 分页拉取某来源的收藏；Cursor 为空 = 第一页。
	PullFavorites(ctx context.Context, req FavoritePullRequest) (FavoriteList, error)
	// RemoveFavorite 取消某来源下一条收藏；成功后宿主删除本地对应记录。
	RemoveFavorite(ctx context.Context, sourceID string, ref FavoriteRef) error
}

// FavoriteSourceEntry 一个已登记的收藏来源（带归属插件）。
type FavoriteSourceEntry struct {
	PluginID string
	Desc     FavoriteSourceDescriptor
}

// ---------------------------------------------------------------------------
// 可选：收藏夹 / 列表范围分页（FavoriteScopeProvider）
// ---------------------------------------------------------------------------

// FavoriteScopeRequest 列某来源范围（收藏夹 / 列表）的请求。
type FavoriteScopeRequest struct {
	SourceID  string `json:"sourceId"`
	AccountID string `json:"accountId,omitempty"`
}

// FavoriteScopeDesc 一个范围（收藏夹 / 列表）描述。
type FavoriteScopeDesc struct {
	ScopeKey   string `json:"scopeKey"`
	Kind       string `json:"kind,omitempty"`
	Folder     string `json:"folder,omitempty"`
	Title      string `json:"title,omitempty"`
	Total      int    `json:"total,omitempty"`
	HasMore    bool   `json:"hasMore,omitempty"`
	NextCursor string `json:"nextCursor,omitempty"`
	Meta       string `json:"meta,omitempty"`
}

// FavoriteScopeList 一次范围列表结果。
type FavoriteScopeList struct {
	Scopes   []FavoriteScopeDesc `json:"scopes"`
	Complete bool                `json:"complete"`
	Warnings []string            `json:"warnings,omitempty"`
}

// FavoriteScopePullRequest 拉某范围某一页的请求。
type FavoriteScopePullRequest struct {
	SourceID  string `json:"sourceId"`
	AccountID string `json:"accountId,omitempty"`
	ScopeKey  string `json:"scopeKey"`
	Cursor    string `json:"cursor,omitempty"`
	Meta      string `json:"meta,omitempty"`
}

// FavoriteScopePage 某范围的一页结果。
type FavoriteScopePage struct {
	Items      []FavoriteItem `json:"items"`
	NextCursor string         `json:"nextCursor,omitempty"`
	HasMore    bool           `json:"hasMore,omitempty"`
	Total      int            `json:"total,omitempty"`
	Folder     string         `json:"folder,omitempty"`
	Title      string         `json:"title,omitempty"`
	Meta       string         `json:"meta,omitempty"`
	Warnings   []string       `json:"warnings,omitempty"`
}

// FavoriteScopeProvider 可选：收藏夹 / 列表范围分页。不实现 = 单范围平铺分页。
type FavoriteScopeProvider interface {
	FavoriteScopes(ctx context.Context, req FavoriteScopeRequest) (FavoriteScopeList, error)
	PullFavoriteScope(ctx context.Context, req FavoriteScopePullRequest) (FavoriteScopePage, error)
}

// ---------------------------------------------------------------------------
// 可选：详情正文 / 音频解析（FavoriteContentProvider）
// ---------------------------------------------------------------------------

// FavoriteContentRequest 解析条目详情正文的请求。
type FavoriteContentRequest struct {
	SourceID  string `json:"sourceId"`
	AccountID string `json:"accountId,omitempty"`
	ItemID    string `json:"itemId"`
	URL       string `json:"url,omitempty"`
}

// FavoriteContent 解析结果（正文 HTML / 音频地址）。
type FavoriteContent struct {
	Content         string  `json:"content,omitempty"`
	AudioURL        string  `json:"audioUrl,omitempty"`
	DurationSeconds float64 `json:"durationSeconds,omitempty"`
	AudioReferer    string  `json:"audioReferer,omitempty"`
}

// FavoriteContentProvider 可选：详情正文 / 音频解析。
type FavoriteContentProvider interface {
	ResolveFavoriteContent(ctx context.Context, req FavoriteContentRequest) (FavoriteContent, error)
}

// ---------------------------------------------------------------------------
// 公开主页账号（FavoritePublicAccountProvider）
// ---------------------------------------------------------------------------

// FavoritePublicAccountSpec 公开主页账号。宿主统一把账号持久化在 favorites.public_accounts
// （settings 键），插件只负责解析输入、刷新资料与拉取条目。
type FavoritePublicAccountSpec struct {
	ID     string   `json:"id,omitempty"`
	Source string   `json:"source,omitempty"`
	Input  string   `json:"input,omitempty"`
	Label  string   `json:"label,omitempty"`
	Name   string   `json:"name,omitempty"`
	Avatar string   `json:"avatar,omitempty"`
	UID    string   `json:"uid,omitempty"`
	Routes []string `json:"routes,omitempty"`
}

// FavoritePublicAccountProvider 可选：公开主页账号解析 / 刷新 / 拉取（Descriptor.SupportsPublicAccounts=true 时宿主调用）。
type FavoritePublicAccountProvider interface {
	// ParseFavoritePublicAccount 解析用户输入的主页链接 / ID，返回完整账号规格（含 ID / Routes）。
	ParseFavoritePublicAccount(ctx context.Context, sourceID, input, label string) (FavoritePublicAccountSpec, error)
	// RefreshFavoritePublicAccount 刷新账号展示资料（昵称 / 头像等）。
	RefreshFavoritePublicAccount(ctx context.Context, sourceID string, account FavoritePublicAccountSpec) (FavoritePublicAccountSpec, error)
	// FetchFavoritePublicAccount 拉取该公开账号的条目。
	FetchFavoritePublicAccount(ctx context.Context, sourceID string, account FavoritePublicAccountSpec) (FavoriteList, error)
}
