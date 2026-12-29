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
	IconPath      *string
	// IconBadgePath 订阅图标右下角小徽标的文件名（由 FeedIconWithBadgeProvider 插件提供，迁移 89）。
	IconBadgePath *string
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
