package plugin

import (
	"context"

	"github.com/kue02/krss/sdk/model"
)

// 订阅徽标的生命周期（manifest badges[].lifecycle）。
const (
	// FeedBadgeLifecyclePersistent 持续性动态（默认）：一直保持生效；有新变化时按时间排到最前。
	FeedBadgeLifecyclePersistent = "persistent"
	// FeedBadgeLifecycleOneshot 一次性动态：解释被用户看过（消费）后沉到队尾，有新 revision / 内容变化再回到最前。
	FeedBadgeLifecycleOneshot = "oneshot"
)

// FeedBadgeSpec 插件在 manifest 的 "badges" 段声明的一枚订阅图标角标。
// id 在同一个插件内唯一（[A-Za-z0-9][A-Za-z0-9._-]*）；宿主对外用 "<pluginId>:<badgeId>" 作为全局徽标键。
// Label 是短标题，Description 是悬浮在该角标上时显示的解释文字，两者都必填（宿主校验缺一拒绝）。
// Icon 是插件包内相对图标文件路径；省略时回落到插件自己的图标。
// Lifecycle 由插件决定该徽标是一次性（oneshot）还是持续（persistent），省略等价 persistent。
type FeedBadgeSpec struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Icon        string `json:"icon,omitempty"`
	Lifecycle   string `json:"lifecycle,omitempty"`
}

// FeedBadgeHit 是 FeedBadgeProvider 对一条订阅返回的一枚生效徽标。
// ID 必须已在 manifest.badges 声明；Label / Description 可选，非空时覆盖 manifest 静态文案（显示内容由插件控制）；
// Revision 可选，插件在「有新动态」时改变它（如条目更新时间 / 最新内容指纹），宿主据此把徽标重新置顶并重置一次性徽标的消费状态。
// 即使不传 Revision，宿主也会在 Label / Description 发生变化或徽标从无到有时记录一次新变化。
type FeedBadgeHit struct {
	ID          string `json:"id"`
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
	Revision    string `json:"revision,omitempty"`
}

// IsFeedBadgeID 判断徽标 id 是否符合契约（非空、首字符字母数字、其余允许 . _ -）。
func IsFeedBadgeID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for i, r := range id {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if i > 0 {
			ok = ok || r == '.' || r == '_' || r == '-'
		}
		if !ok {
			return false
		}
	}
	return true
}

// FeedBadgeProvider 通用「订阅图标角标」插件扩展点：插件按订阅决定哪些自己在 manifest.badges
// 里声明过的徽标生效，并返回每枚徽标的动态文案与版本。宿主把返回的 id 规范成 "<pluginId>:<badgeId>" 并缓存到订阅上；
// 静态标签 / 描述 / 图标由插件清单提供，动态内容与「什么时候算有新变化」由插件返回值控制。
type FeedBadgeProvider interface {
	ID() string
	// FeedBadges 接收宿主的精简订阅上下文（不含代理 / MCP / 同步字段等敏感数据），
	// 返回这条订阅应挂载的徽标（id 必须已在 manifest.badges 中声明）；空 = 不挂。
	FeedBadges(ctx context.Context, feed model.FeedBadgeContext) ([]FeedBadgeHit, error)
}

// NamedFeedBadgeProvider 把扩展点与所属插件 id 绑在一起（与 NamedFeedIconProvider 同构）。
type NamedFeedBadgeProvider struct {
	PluginID string
	Provider FeedBadgeProvider
}
