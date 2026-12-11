package plugin

import "encoding/json"

// 56-27 视图注册。
//
// 一个「视图」= 视图切换器里的一格。插件可以注册两类：
//   - declarative：只声明「看哪些条目」（ViewQuery + Layout），怎么取、怎么画全由宿主负责。
//     这是默认形态 —— 插件不碰 DOM、不出网，宿主照着现有条目列表渲染，风险最低。
//   - custom：插件自带界面（Entry 指向 /api/plugins/:id/ui/ 下的 HTML），宿主用沙箱 iframe 装进去。
//     因为它要一个能在用户浏览器里跑脚本的入口，所以必须声明 PermissionUICustom（见 ui.go），
//     否则注册表直接丢弃 —— 不靠前端「记得别渲染」来兜底。
//
// 注册表负责三件宿主的事：只取已启用插件、按 plugin id 排序、注入 Plugin 字段（插件自己填不了别人的）。

// ViewQuery 声明式视图的取数条件（宿主翻成现有的条目列表查询）。
// 指针字段 = 「没提这件事」，与 false 区分开：Unread=nil 是「已读未读都要」，Unread=&false 是「只看已读」。
type ViewQuery struct {
	FeedIDs []int64  `json:"feedIds,omitempty"`
	Types   []string `json:"types,omitempty"`
	Hosts   []string `json:"hosts,omitempty"` // v2 §5.1 视图级主机后缀匹配（如 bilibili.com），空=不限制
	Unread  *bool    `json:"unread,omitempty"`
	Starred *bool    `json:"starred,omitempty"`
	Search  string   `json:"search,omitempty"`
	Sort    string   `json:"sort,omitempty"`
}

// View 插件注册的一个视图（出现在视图切换器里）。
type View struct {
	Plugin string     `json:"plugin,omitempty"` // 宿主注入
	ID     string     `json:"id"`
	Label  string     `json:"label"`
	Icon   string     `json:"icon,omitempty"`
	Kind   string     `json:"kind"` // "declarative" | "custom"
	Query  *ViewQuery `json:"query,omitempty"`
	Layout string     `json:"layout,omitempty"` // list|grid|timeline
	Entry  string     `json:"entry,omitempty"`  // custom 用：iframe 入口
	Open   string     `json:"open,omitempty"`   // ""|reader|external
	// v2 §5.1 占位（P0 冻结、P3 渲染消费）。旧视图不填 = 空，行为不变：
	Chrome string      `json:"chrome,omitempty"` // badge|none
	Render *ViewRender `json:"render,omitempty"` // preferred/fallback（declarative|sandboxed）
	Area   string      `json:"area,omitempty"`   // split|pane
	// v2 §5.1 列表/详情声明（P3 渲染消费）。旧视图不填 = nil，行为不变：
	List   *ListSpec   `json:"list,omitempty"`
	Detail *DetailSpec `json:"detail,omitempty"`
	// Permissions 宿主注入：该插件声明的权限。沙箱 bridge 靠它决定给不给 data / entries:read。
	// 插件不用自己填（填了也会被覆盖成它 Meta 里那份）。
	Permissions []string `json:"permissions,omitempty"`
}

// ViewRender v2 §5.1 视图渲染优先级：优先用 preferred，宿主不认识时回退 fallback，
// 再不行一律 sandboxed（最保守，绝不把未知声明当声明式直出）。
type ViewRender struct {
	Preferred string `json:"preferred,omitempty"`
	Fallback  string `json:"fallback,omitempty"`
}

// ListSpec 契约 v2 §5.2 声明式列表的渲染规格。
// 未知取值不在后端拒绝：原样透传，由宿主渲染时按 §5.5 回退（不白屏）。
type ListSpec struct {
	Layout  string      `json:"layout,omitempty"`  // list|grid|timeline
	Card    *ListCard   `json:"card,omitempty"`    // 卡片规格
	GroupBy string      `json:"groupBy,omitempty"` // date|feed|none
	Sort    *ListSort   `json:"sort,omitempty"`
	Filter  *ListFilter `json:"filter,omitempty"`
	Actions []string    `json:"actions,omitempty"`
	Density string      `json:"density,omitempty"` // comfortable|compact
	Toolbar []string    `json:"toolbar,omitempty"`
}

// ListCard 契约 v2 §5.2 列表卡片：kind=video-grid 时复用宿主 VideoCard。
type ListCard struct {
	Kind       string     `json:"kind,omitempty"` // entry|video
	Rows       []string   `json:"rows,omitempty"`
	Media      *CardMedia `json:"media,omitempty"`
	TitleLines int        `json:"titleLines,omitempty"`
	Density    string     `json:"density,omitempty"`
}

// CardMedia 卡片媒体位置与比例。
type CardMedia struct {
	Position string `json:"position,omitempty"` // top|left
	Aspect   string `json:"aspect,omitempty"`   // 16:9|1:1|4:3
}

// ListSort 列表排序（字段 + 方向）。
type ListSort struct {
	Field string `json:"field,omitempty"`
	Dir   string `json:"dir,omitempty"` // asc|desc
}

// ListFilter 列表前端筛选。
type ListFilter struct {
	Types   []string `json:"types,omitempty"`
	FeedIDs []int64  `json:"feedIds,omitempty"`
	Keyword string   `json:"keyword,omitempty"`
}

// DetailSpec 契约 v2 §5.3 详情页渲染规格。
// P3 不渲染 panels（P4 做），但保留 RawMessage 原样透传，避免往返丢字段。
type DetailSpec struct {
	Header  string          `json:"header,omitempty"` // title-meta|hero|minimal
	Media   *DetailMedia    `json:"media,omitempty"`
	Actions []string        `json:"actions,omitempty"`
	Mode    string          `json:"mode,omitempty"`   // host|plugin
	Panels  json.RawMessage `json:"panels,omitempty"` // P4：原样透传
}

// DetailMedia 详情媒体区（audio/gallery 暂不暴露，未知值宿主回退 none）。
type DetailMedia struct {
	Type     string `json:"type,omitempty"` // video|image|none
	Position string `json:"position,omitempty"`
	Aspect   string `json:"aspect,omitempty"`
}

// 视图形态取值（View.Kind）。
const (
	ViewKindDeclarative = "declarative"
	ViewKindCustom      = "custom"
)

// ViewProvider 可选接口：插件注册视图。
type ViewProvider interface {
	Views() []View
}
