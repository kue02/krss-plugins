package model

import "time"

// 收藏视图的数据来源（内核自带三个：B站收藏夹 / 知乎收藏夹 / X 书签）。
const (
	FavoriteSourceBilibili = "bilibili"
	FavoriteSourceZhihu    = "zhihu"
	FavoriteSourceX        = "x"
)

// 收藏条目的内容形态：自动判断 + 允许手动标注，取值对齐订阅视图的现有内容形态
// （视频 / 文章 / 图片 / 播客 / 通知 / 社交媒体）；判断不出来时落 other 兜底。
// 这里只负责决定「这条收藏长什么样、能用哪些插件」，不参与订阅/未读体系。
const (
	FavoriteKindVideo        = "video"
	FavoriteKindArticle      = "article"
	FavoriteKindPicture      = "picture"
	FavoriteKindPodcast      = "podcast"
	FavoriteKindNotification = "notification"
	FavoriteKindSocial       = "social"
	FavoriteKindOther        = "other"
)

// 类型来源：auto = 内核按链接/来源自动判断；manual = 用户手动标注（同步时不覆盖）。
const (
	FavoriteKindSourceAuto   = "auto"
	FavoriteKindSourceManual = "manual"
)

// Favorite 外部平台上的「我的收藏」条目。
//
// 与 Entry 的本质区别：Entry 是订阅源抓来的别人的内容，有已读/星标；
// Favorite 是自己在各平台收藏的内容，没有已读状态，只有「还收不收藏」。
// Source + SourceItemID 唯一：不同平台的同一条内容互不冲突，B站/知乎
// 同一内容落在不同收藏夹时各算一条（取消只能从对应收藏夹里摘掉）。
type Favorite struct {
	ID           int64
	Source       string
	SourceItemID string
	Title        string
	URL          string
	Author       string
	AuthorURL    string
	CoverURL     string
	Summary      string
	// Content 平台收藏接口随条目返回的正文 HTML（如知乎）；没有时详情按需抓取。
	// 订阅条目里已有同链接全文时，详情解析也会复用它，避免再打一次源站。
	Content string
	Folder  string
	// ScopeKey 指这条收藏是从哪个分页抓取范围（收藏夹 / 赞同 / 划线 / 公开来源）拉到的，
	// 供渐进式同步清理已删除收藏夹时按范围精确删除；旧版同步的条目为空。
	ScopeKey string
	// Kind 内容形态（video / article / picture / podcast / notification / social / other）；KindSource 记录是自动识别还是手动标注。
	Kind        string
	KindSource  string
	PublishedAt *time.Time
	SavedAt     time.Time
	// SourceMeta 适配器自己留的 JSON（如 B站收藏夹 id/aid、知乎收藏夹 id、X tweet id），
	// 取消收藏时按它回原平台操作。
	SourceMeta string
	// Stats 是来源插件随条目返回的结构化计数（点赞/收藏/转发/评论等），JSON 原文落库；
	// 空串表示无统计数据。条目同步时插件未返回则保留本地旧值。
	Stats      string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}
