package plugin

import (
	"context"

	"github.com/kue02/krss/sdk/model"
)

// FeedIconProvider 是可选扩展点：插件可为一个订阅源提供它应使用的图标 URL。
//
// 它不是 Plugin 接口的一部分——插件按需实现它，宿主通过 *Registry.FeedIconProviders()
// 收集所有「已启用且实现了该接口」的插件。图标 URL 由宿主统一下载落盘，插件只负责给出地址。
type FeedIconProvider interface {
	ID() string
	// FeedIcon 返回这条订阅应使用的图标 http(s) URL；空串 = 不认这条订阅。
	FeedIcon(ctx context.Context, feed model.Feed) (string, error)
}

// NamedFeedIconProvider 把扩展点与所属插件 id 绑在一起，便于宿主记录日志/排障。
type NamedFeedIconProvider struct {
	PluginID string
	Provider FeedIconProvider
}

// FeedIconResult 订阅图标的完整结果：Icon 是主图标 URL，BadgeIcon 是可选的右下角小徽标 URL。
// BadgeIcon 省略 / 空串表示没有小徽标；为向后兼容旧宿主，JSON 字段与旧版 {"icon"} 响应兼容。
type FeedIconResult struct {
	Icon      string `json:"icon,omitempty"`
	BadgeIcon string `json:"badgeIcon,omitempty"`
}

// FeedIconWithBadgeProvider 是 FeedIconProvider 的可选增强扩展点：除主图标外再给出一个小徽标
// （例如 GitHub 头像插件：主图标是所选「项目头像 / 作者头像」，另一个缩小叠在订阅图标右下角）。
// 实现方仍需实现 FeedIconProvider（FeedIcon 返回主图标）；宿主优先走 FeedIconWithBadge。
type FeedIconWithBadgeProvider interface {
	FeedIconProvider
	// FeedIconWithBadge 返回主图标和可选小徽标 URL；空串表示不认这条订阅 / 没有小徽标。
	FeedIconWithBadge(ctx context.Context, feed model.Feed) (FeedIconResult, error)
}
