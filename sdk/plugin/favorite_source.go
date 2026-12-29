package plugin

import "context"

// 收藏来源扩展点契约（favorites.sync / favorites.write）。
//
// 内置收藏来源（bilibili / zhihu / x）在宿主里硬编码；本契约让插件也能登记自己的
// 收藏来源，与内置来源合并出现在宿主收藏页。插件实现 FavoriteSourceProvider 可选
// 接口；外部插件进程经既有能力派发（/capabilities/favorites.sync）由宿主桥接，
// 两侧同形（见 registry 枚举方法与宿主 plugin_favorite_source.go）。
//
// 授权：
//   - 拉取 / 列出收藏：PermissionFavoritesSync（favorites.sync）；
//   - 取消收藏：PermissionFavoritesWrite（favorites.write）；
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
	// FeedTitle 可选所属订阅 / 合集名。
	FeedTitle string `json:"feedTitle,omitempty"`
	// PublishedAt RFC3339 时间（可选；空 = 未知）。
	PublishedAt string `json:"publishedAt,omitempty"`
	// Summary 可选摘要（纯文本）。
	Summary string `json:"summary,omitempty"`
	// ImageURL 可选封面 / 配图地址。
	ImageURL string `json:"imageUrl,omitempty"`
}

// FavoriteList 一次分页拉取结果。
type FavoriteList struct {
	// Items 本页收藏；空切片 = 本页无更多。
	Items []FavoriteItem `json:"items"`
	// NextCursor 下一页游标；空 + Done=true 表示已到末尾。
	NextCursor string `json:"nextCursor,omitempty"`
	// Done 是否已全部拉完（true 时不再翻页）。
	Done bool `json:"done"`
}

// FavoriteRef 取消收藏的定位引用。
type FavoriteRef struct {
	// SourceID 来源标识（与描述符 ID 一致）。
	SourceID string `json:"sourceId"`
	// ItemID 插件内条目标识。
	ItemID string `json:"itemId"`
	// URL 可选原文链接（插件侧兜底定位用）。
	URL string `json:"url,omitempty"`
}

// FavoriteSourceProvider 收藏来源可选扩展点。内置轨直接实现；外部轨由宿主经能力派发桥接。
type FavoriteSourceProvider interface {
	// FavoriteSources 本插件声明的收藏来源（可多个）。
	FavoriteSources() []FavoriteSourceDescriptor
	// PullFavorites 分页拉取某来源的收藏；cursor 为空 = 第一页。
	PullFavorites(ctx context.Context, sourceID, cursor string) (FavoriteList, error)
	// RemoveFavorite 取消某来源下一条收藏；成功后宿主删除本地对应记录。
	RemoveFavorite(ctx context.Context, sourceID string, ref FavoriteRef) error
}

// FavoriteSourceEntry 一个已登记的收藏来源（带归属插件）。
type FavoriteSourceEntry struct {
	PluginID string
	Desc     FavoriteSourceDescriptor
}
