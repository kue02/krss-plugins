package model

import "time"

type Feed struct {
	ID                    int64
	FolderID              *int64
	Title                 string
	SortOrder             int // 侧栏拖动排序（迁移 39）：同一文件夹下 0..n，越小越靠前；列表按 sort_order, title 排
	URL                   string
	SiteURL               *string
	Description           *string
	SummaryPromptReminder *string
	// 订阅级覆盖：nil = 跟随全局设置
	AutoTranslate *bool
	AutoSummary   *bool
	// QualityAutoScore 订阅级自动质量打分三态覆盖（issue #12 阶段三）：nil = 跟随全局内容类型范围；true = 强制开；false = 强制关。
	QualityAutoScore *bool
	// ArticleMode：订阅级正文打开方式（迁移 88）。nil = 跟随全局设置；
	// "reader" = 阅读模式（抓取提取全文）；"rss" = 显示原文（RSS 原始内容，默认）；
	// "site" = 原文网站（内嵌加载原站）。
	ArticleMode *string
	// ReaderMode：旧字段，保留给旧客户端/旧备份兼容；由 ArticleMode 同步推导：
	// reader => true，rss/site => false，跟随全局 => nil。
	ReaderMode *bool
	// 代理覆盖（迁移 26）：nil = 跟随文件夹链 → 全局；ProxyConfig 空 = 用全局那套代理。
	ProxyMode   *ProxyMode
	ProxyConfig *ProxyOverrideConfig
	IconPath    *string
	// IconBadgePath 订阅图标右下角小徽标的文件名（由 FeedIconWithBadgeProvider 插件提供，迁移 89）。
	IconBadgePath *string
	// IconBadgeOverrides 订阅级「订阅图标角标」覆盖（迁移 91）：nil = 全部跟随全局设置。
	IconBadgeOverrides *FeedIconBadgeOverrides
	// PluginBadges 由通用插件徽标能力（FeedBadgeProvider + manifest.badges）挂到这条订阅上的徽标键
	// （"<pluginId>:<badgeId>"，迁移 91）；宿主只存键，标签和图标从插件清单解析。
	PluginBadges []string
	// BadgeStates 每枚动态徽标的宿主侧状态（迁移 92）：键同徽标键（"<pluginId>:<badgeId>" / "sync:<pluginId>"），
	// 存插件返回的动态标题 / 解释 / 内容版本 / 最近一次变化时间（UTC RFC3339Nano）。
	BadgeStates map[string]FeedBadgeState
	Type        string // article, picture, video, notification, social
	// IsR18 R18 内容标记（迁移 43）：true = 该订阅为 R18 内容，默认 false。
	IsR18 bool
	// SourceType：这条订阅「怎么取数」——rss（默认）/ mcp（16 批：MCP 取到的内容当 Feed 处理）。
	// 老数据是列默认值 'rss' ⇒ 行为零变化。
	SourceType string
	// MCPConfig：仅 SourceType = 'mcp' 时有值，存 mcp_config JSON（连接 id + 工具/资源 + 参数 + 字段映射）。
	MCPConfig *string
	// SyncFields：仅同步源插件托管订阅（SourceType = 'plugin'）使用；插件声明的额外字段 id → 原始文本值。
	// 宿主不解析内容，只原样存储、编辑回显并在回写时透传。
	SyncFields   map[string]string
	ETag         *string
	LastModified *string
	ErrorMessage *string
	// 刷新失败退避（22-4）：连续失败次数（成功一次清零）与最近一次失败时间。
	// 定时刷新用它们算「下次允许抓取」的时间点，连续失败的源自动降频。
	RefreshFailCount  int
	RefreshLastFailAt *time.Time
	// 抓取节流（迁移 41）：最近一次真正发起抓取的时间（UTC），nil = 从未抓过（立即视为到期）；
	// NoChangeStreak = RSS 源连续「抓到但内容无变化」的轮数，用于指数级降频。
	LastFetchedAt  *time.Time
	NoChangeStreak int
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// FeedBadgeContext 传给 FeedBadgeProvider 的精简订阅上下文。
// 只包含判定徽标所需的非敏感字段；ProxyConfig / MCPConfig / SyncFields / Description 等
// 可能携带凭据或内部配置的数据不得进入插件 RPC。
type FeedBadgeContext struct {
	ID         int64   `json:"id"`
	Title      string  `json:"title"`
	URL        string  `json:"url"`
	SiteURL    *string `json:"siteUrl,omitempty"`
	Type       string  `json:"type,omitempty"`
	SourceType string  `json:"sourceType,omitempty"`
}

// BadgeContext 从完整订阅投影出精简上下文（见 FeedBadgeContext）。
func (f Feed) BadgeContext() FeedBadgeContext {
	return FeedBadgeContext{
		ID:         f.ID,
		Title:      f.Title,
		URL:        f.URL,
		SiteURL:    f.SiteURL,
		Type:       f.Type,
		SourceType: f.SourceType,
	}
}

// FeedBadgeState 一枚动态徽标的宿主侧状态（feeds.badge_states，迁移 92）。
// Label / Description 非空时覆盖插件清单里的静态文案（显示内容由插件控制）；
// Revision 是插件给的内容版本（省略时宿主按文案变化 / 新出现判定）；
// ChangedAt 是宿主观测到「最近一次变化」的时间（UTC RFC3339Nano），前端按它排最前并判断一次性徽标是否已被消费。
type FeedBadgeState struct {
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
	Revision    string `json:"revision,omitempty"`
	ChangedAt   string `json:"changedAt,omitempty"`
}

// FeedIconBadgeOverrides 订阅级「订阅图标角标」覆盖（feeds.icon_badge_overrides，迁移 91）。
// 所有字段缺省 / nil = 跟随全局；visibility 的键是徽标键（view / icon / sync:<pluginId> /
// <pluginId>:<badgeId>），值为 "show" 或 "hide"。
type FeedIconBadgeOverrides struct {
	Enabled    *bool             `json:"enabled,omitempty"`
	Scope      *string           `json:"scope,omitempty"`
	Visibility map[string]string `json:"visibility,omitempty"`
}

// 角标显示范围（全局 UI 设置与订阅覆盖共用）。
const (
	FeedBadgeScopeSidebar = "sidebar"
	FeedBadgeScopeEntries = "entries"
	FeedBadgeScopeBoth    = "both"
)

// IsValidFeedBadgeScope 判断角标显示范围取值是否合法。
func IsValidFeedBadgeScope(scope string) bool {
	switch scope {
	case FeedBadgeScopeSidebar, FeedBadgeScopeEntries, FeedBadgeScopeBoth:
		return true
	default:
		return false
	}
}

// 订阅级逐徽标可见性覆盖取值。
const (
	FeedBadgeVisibilityShow = "show"
	FeedBadgeVisibilityHide = "hide"
)

// Normalize 合并空覆盖并校验取值；空对象返回 nil（等价于跟随全局）。
// 非法 scope 会被丢弃（跟随全局），visibility 只保留合法取值。
func (o *FeedIconBadgeOverrides) Normalize() *FeedIconBadgeOverrides {
	if o == nil {
		return nil
	}
	out := &FeedIconBadgeOverrides{}
	if o.Enabled != nil {
		v := *o.Enabled
		out.Enabled = &v
	}
	if o.Scope != nil && IsValidFeedBadgeScope(*o.Scope) {
		v := *o.Scope
		out.Scope = &v
	}
	if len(o.Visibility) > 0 {
		clean := make(map[string]string, len(o.Visibility))
		for key, value := range o.Visibility {
			if key == "" {
				continue
			}
			if value != FeedBadgeVisibilityShow && value != FeedBadgeVisibilityHide {
				continue
			}
			clean[key] = value
		}
		if len(clean) > 0 {
			out.Visibility = clean
		}
	}
	if out.Enabled == nil && out.Scope == nil && len(out.Visibility) == 0 {
		return nil
	}
	return out
}

// 正文打开方式（feeds.article_mode，迁移 88）。
const (
	ArticleModeReader = "reader"
	ArticleModeRSS    = "rss"
	ArticleModeSite   = "site"
)

// IsValidArticleMode 判断 ArticleMode 是否为支持的取值。
func IsValidArticleMode(mode string) bool {
	switch mode {
	case ArticleModeReader, ArticleModeRSS, ArticleModeSite:
		return true
	default:
		return false
	}
}

// 订阅的取数来源（feeds.source_type）。
const (
	FeedSourceRSS = "rss"
	FeedSourceMCP = "mcp"
	// FeedSourcePlugin 由同步源插件（sync.source）托管：订阅读写以远端为准，
	// 本地仅做展示设置；刷新不走 RSS 抓取，由 SyncSourceService 统一拉取。
	FeedSourcePlugin = "plugin"
)

// IsMCP 这条订阅是否走 MCP 取数（抓取分叉判据）。
func (f Feed) IsMCP() bool {
	return f.SourceType == FeedSourceMCP
}

// IsPluginSource 这条订阅是否由同步源插件托管（只读保护 / 刷新分叉判据）。
func (f Feed) IsPluginSource() bool {
	return f.SourceType == FeedSourcePlugin
}
