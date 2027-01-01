package model

import "time"

type Entry struct {
	ID              int64
	FeedID          int64
	Hash            string
	Title           *string
	URL             *string
	Content         *string
	ReadableContent *string
	ThumbnailURL    *string
	Author          *string
	PublishedAt     *time.Time
	Read            bool
	Starred         bool
	// Muted 由过滤规则写入（静音）：列表默认隐藏，但仍可回看、可反悔。
	Muted bool
	// Folded 由过滤规则写入（折叠）：默认列表隐藏，但可在列表底部「查看折叠」展开。
	Folded bool
	// FilterID 最后命中这条条目的规则 ID（用于「为什么看不到这条」与撤销豁免）。
	FilterID *int64
	// AutoTranslate / AutoSummary：规则命中后打的条目级标记 —— 打开这条时自动翻译 / 自动摘要
	// （与订阅级/全局的 auto_translate 三态是「或」的关系，见前端 EntryContent）。
	AutoTranslate bool
	AutoSummary   bool
	// 播客/音频媒体（迁移 49）：RSS <enclosure type="audio/*"> 落库，供播客视图与详情播放器使用。
	// 普通文章条目为 nil，老数据零变化。
	EnclosureURL    *string
	EnclosureType   *string
	DurationSeconds *int
	// TranscriptSources 是单集 RSS <podcast:transcript> 声明的字幕来源（迁移 50）。
	// 只在入库时写入 podcast_transcript_sources 表，不参与列表 SELECT 扫描。
	TranscriptSources []PodcastTranscriptSource
	// HasTranscript 列表查询时由 EXISTS 子查询带出：该集是否自带 feed 字幕来源。
	// 只用于列表上的字幕角标，不落库；详情/刷新路径不填。
	HasTranscript bool
	// 阅读反馈信号（迁移 53，推荐视图 v1）：
	// Interested 用户标「感兴趣」（正信号）；NotInterested 用户标「不感兴趣」（负信号，只从推荐候选剔除）；
	// ReadCompleted 读完信号；OpenedAt 最近一次打开详情时间；OpenCount 累计打开次数。
	Interested    bool
	NotInterested bool
	ReadCompleted bool
	// MoreLike 「更多 → 多看这类」显式正向事件；置真时 read=1、清 not_interested/interested。
	MoreLike bool
	OpenedAt *time.Time
	OpenCount int
	CreatedAt time.Time
	UpdatedAt time.Time
}
