package model

import "time"

// 收藏分页抓取范围（收藏夹 / 合集 / 赞同 / 划线 / 公开来源）。
//
// 每个来源账号下的每个收藏夹/列表是一条 scope：记录平台给出的总数、已加载数量、
// 下一页游标和是否还有更多。同步只刷新每个 scope 的第一页；其余页等用户点开收藏夹
// 或滚到底部时再按游标续拉，避免一次全量翻页触发平台风控。
const (
	FavoriteScopeKindBilibiliFolder  = "bilibili_folder"
	FavoriteScopeKindBilibiliSeason  = "bilibili_season"
	FavoriteScopeKindZhihuCollection = "zhihu_collection"
	FavoriteScopeKindZhihuVoted      = "zhihu_voted"
	FavoriteScopeKindZhihuSegments   = "zhihu_segments"
	FavoriteScopeKindBilibiliPublic  = "bilibili_public_folder"
	FavoriteScopeKindPublicFeed      = "public_feed"
)

type FavoriteScope struct {
	ID          int64
	ScopeKey    string
	Source      string
	AccountKey  string
	Kind        string
	ExternalKey string
	Folder      string
	Title       string
	Total       int
	Loaded      int
	NextCursor  string
	HasMore     bool
	Meta        string
	LastError   string
	SyncedAt    *time.Time
	LoadedAt    *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}
