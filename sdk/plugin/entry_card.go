package plugin

// 条目卡片视觉装饰能力（entry.card.decorate）。
//
// 插件通过 CapabilityProvider 注册 key = PermissionEntryCardDecorate；宿主按批把列表里
// 即将展示的条目交给插件，插件返回需要装饰的条目（如 kind="blur" 整卡模糊）。
// 宿主不解释「为什么」要装饰——判定与标记全归插件；宿主只负责把 blur 渲染出来。
const (
	// PermissionEntryCardDecorate 给条目卡片加视觉装饰的能力词 / 能力 key（同名）。
	PermissionEntryCardDecorate = "entry.card.decorate"

	// EntryCardDecorationBlur 整卡模糊：宿主把整张卡片（含标题、来源、缩略图）作为
	// 一个整体模糊，并覆盖与设置页卡片同风格的发丝线磨砂表面。
	EntryCardDecorationBlur = "blur"
)

// EntryCardTarget 宿主询问装饰的一条目（只给判定所需的最小字段）。
type EntryCardTarget struct {
	ID     int64  `json:"id"`
	FeedID int64  `json:"feedId"`
	Type   string `json:"type,omitempty"`
}

// EntryCardDecorateRequest 批量询问请求：一次列表请求内所有待展示的条目。
type EntryCardDecorateRequest struct {
	Entries []EntryCardTarget `json:"entries"`
}

// EntryCardDecoration 一条条目的装饰决定；Kind 目前只支持 blur（未知 kind 宿主忽略）。
type EntryCardDecoration struct {
	Kind string `json:"kind"`
}

// EntryCardDecorateResponse 批量应答：键是条目 id 的十进制字符串；没列出的条目 = 不装饰。
type EntryCardDecorateResponse struct {
	Decorations map[string]EntryCardDecoration `json:"decorations,omitempty"`
}
