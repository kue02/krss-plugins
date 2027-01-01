package plugin

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"sort"
	"strings"
)

// 统一形状的界面贡献（K0 · F1 第 1–4 条）。
//
// 「宿主渲染，天然 1:1」：插件只声明「在哪个 area、叫什么、点了做什么」，画法、动效、三态、
// 滚动锁、移动端贴底全部由宿主负责 —— 插件不需要、也不允许带自己的界面代码。
//
// 与旧轨（Contribution / Surface）并存：旧挂点继续走 surfaces 列表，行为零变化；
// 统一形状的贡献走 areas 列表，由宿主的新插槽渲染。两份列表互不转换。
//
// F4 留位（不实现）：条目级 / 订阅级插件 KV 的形状在契约里占位为
// `entry.<id>.plugin.<pid>.<key>` 与 `feed.<id>.plugin.<pid>.<key>` 的字符串值，
// 宿主尚未提供读写；插件现在不要依赖它。

// Area 宿主定义的「贡献位置」目录。名单由宿主单方面决定，插件只能从这里选。
type Area string

const (
	AreaSettingsAppearance Area = "settings.appearance"
	AreaSettingsAI         Area = "settings.ai"
	AreaSettingsGeneral    Area = "settings.general"
	AreaEntryContextMenu   Area = "entry.contextmenu"
	AreaEntryDetailFooter  Area = "entry.detail.footer"
	AreaEntryListActions   Area = "entry.list.actions"
	AreaSidebar            Area = "sidebar"
	AreaViews              Area = "views"
	AreaSettingsSection    Area = "settings.section"
	// AreaFeedEdit 订阅编辑弹窗（三期）内的统一形状贡献位置：插件在编辑某个订阅的弹窗里
	// 挂入口（动作 / 模态框 / 数据源），与旧轨富面板（Contribution.Page）并存互不转换。
	AreaFeedEdit Area = "feed.edit"
)

// Areas 全部 area（目录）。
var Areas = []Area{
	AreaSettingsAppearance,
	AreaSettingsAI,
	AreaSettingsGeneral,
	AreaEntryContextMenu,
	AreaEntryDetailFooter,
	AreaEntryListActions,
	AreaSidebar,
	AreaViews,
	AreaSettingsSection,
	AreaFeedEdit,
}

// IsSupportedArea 该位置在不在目录里。
func IsSupportedArea(area Area) bool {
	for _, item := range Areas {
		if item == area {
			return true
		}
	}
	return false
}

// unifiedAreas K0 实际用统一形状渲染的 area。
//
// views / settings.section 这两个位置已有旧轨（ViewProvider.Views() / settings.schema + sections）
// 在渲染；K0 不把旧轨迁到统一形状（避免同一位置双轨重复渲染），声明在这两个 area 上的
// 统一形状贡献会被丢弃并留一条 warn —— 宁可不渲染，也不要「声明了却看不见」。
var unifiedAreas = map[Area]bool{
	AreaSettingsAppearance: true,
	AreaSettingsAI:         true,
	AreaSettingsGeneral:    true,
	AreaEntryContextMenu:   true,
	AreaEntryDetailFooter:  true,
	AreaEntryListActions:   true,
	AreaSidebar:            true,
	AreaFeedEdit:           true,
}

// IsUnifiedArea 该 area 是否由统一形状的插槽渲染。
func IsUnifiedArea(area Area) bool { return unifiedAreas[area] }

// Text 一段可翻译文案：要么是字面量字符串，要么是 {"$t":"key"}（引用插件自带的字典）。
//
// 宿主下发时保持原形，由前端按当前语言查插件字典；查不到就回落成 key 本身。
type Text struct {
	Literal string
	Key     string
}

// Plain 字面量文案。
func Plain(literal string) Text { return Text{Literal: literal} }

// T 引用插件字典里的一个键。
func T(key string) Text { return Text{Key: key} }

// IsZero 既没有字面量也没有键。
func (t Text) IsZero() bool { return t.Literal == "" && t.Key == "" }

func (t Text) MarshalJSON() ([]byte, error) {
	if t.Key != "" {
		return json.Marshal(map[string]string{"$t": t.Key})
	}
	return json.Marshal(t.Literal)
}

// UnmarshalJSON 接受 "文案" 或 {"$t":"key"} 两种形态；其它形态（数字 / 数组 / null）当空文案。
func (t *Text) UnmarshalJSON(data []byte) error {
	raw := bytes.TrimSpace(data)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		*t = Text{}
		return nil
	}
	if raw[0] == '"' {
		var literal string
		if err := json.Unmarshal(raw, &literal); err != nil {
			return err
		}
		*t = Text{Literal: literal}
		return nil
	}
	if raw[0] == '{' {
		var ref struct {
			T string `json:"$t"`
		}
		if err := json.Unmarshal(raw, &ref); err != nil {
			return err
		}
		*t = Text{Key: ref.T}
		return nil
	}
	*t = Text{}
	return nil
}

// AreaContribution 统一形状的界面贡献。
//
// 入口（必须有且只有一个）：Action（点了调动作）/ Modal（点了开宿主模态框）/
// Query（点了开模态框，模态框里是宿主驱动的异步数据源）。
//
// Modal 可以与 Query 同时出现：此时 Modal 只当 Query 模态框的**外壳**
// （标题 / 描述 / 图标 / 尺寸 / 容器），Body 可以为空；Modal 单独出现时 Body 必须非空。
type AreaContribution struct {
	// Plugin / Source / Permissions 由宿主注入，插件声明时不用（也不该）填。
	Plugin string `json:"plugin,omitempty"`
	// ID 插件写的本地 id；宿主归一时改写成 "<pluginID>:<localId>"。
	ID   string `json:"id"`
	Area Area   `json:"area"`
	// Title / Description 可以是字面量，也可以是 {"$t":"key"}。
	Title       Text   `json:"title"`
	Description Text   `json:"description,omitempty"`
	Icon        string `json:"icon,omitempty"`
	// Variant 入口的画法（宿主定义的变体名；空 = 宿主默认画法）。目前只有 "entry"
	// （设置页里的整行入口）。未知取值被清空，不丢贡献。
	Variant string `json:"variant,omitempty"`
	// Order 同 area 内的排序权重（小的在前，缺省 0）；相等时按 id 排，保证输出稳定。
	Order int `json:"order,omitempty"`
	// Visible 缺省 true。false = 宿主不下发（贡献仍在册，但不渲染）。
	Visible *bool `json:"visible,omitempty"`
	// Source 固定 "plugin:<pluginID>"，前端据此分组。
	Source string `json:"source,omitempty"`

	Action string      `json:"action,omitempty"`
	Modal  *ModalSpec  `json:"modal,omitempty"`
	Query  *DataSource `json:"query,omitempty"`

	Fields             []Field  `json:"fields,omitempty"`
	Confirm            Text     `json:"confirm,omitempty"`
	Selection          string   `json:"selection,omitempty"`
	Refresh            []string `json:"refresh,omitempty"`
	RequirePermissions []string `json:"requirePermissions,omitempty"`
	Permissions        []string `json:"permissions,omitempty"`
}

// AreaContributionsProvider 可选接口：内置插件声明统一形状的界面贡献。
// 外部插件写在 manifest 的 `areas` 段里，由宿主读盘时归一。
type AreaContributionsProvider interface {
	AreaContributions() []AreaContribution
}

// ModalSpec 插件可贡献的模态框（K0 · F1 第 4 条）。
//
// 容器由宿主提供：滚动锁、移动端贴底、禁止点外面关闭、触屏不自动聚焦 —— 插件只给内容。
type ModalSpec struct {
	Title       Text   `json:"title"`
	Description Text   `json:"description,omitempty"`
	Icon        string `json:"icon,omitempty"`
	// Size sm | md | lg，缺省 md。
	Size string `json:"size,omitempty"`
	// Container 模态框容器：heroui（缺省，K0 现有行为）| radix。未知取值被清空。
	Container string          `json:"container,omitempty"`
	Body      []ComponentNode `json:"body"`
	Footer    []ComponentNode `json:"footer,omitempty"`
}

// DataSource 异步数据源贡献（K0 · F1 第 3 条）。
//
// 宿主负责：输入框 / 筛选 / 排序 → 调插件 action → 渲染 loading（Skeleton）/ empty / error / 结果，
// 以及游标分页（加载更多）。插件只回 `{items:[{key, props}], total, nextCursor?, hasMore?}`
// （DataPayload）—— **不传 HTML**。
type DataSource struct {
	// Action 查询动作 id（插件实现 Invoker）。
	Action string `json:"action"`
	// Params 固定参数，宿主原样带给动作。
	Params map[string]any `json:"params,omitempty"`
	// Auto 打开模态框即查一次（缺省 true）。
	Auto *bool `json:"auto,omitempty"`
	// DebounceMs >0 = 输入即查（防抖）；0 / 缺省 = 回车或点搜索按钮才查。
	DebounceMs int `json:"debounceMs,omitempty"`
	// Placeholder 输入框占位文案。
	Placeholder Text `json:"placeholder,omitempty"`
	// Container query 模态框的容器（与 ModalSpec.Container 同口径；贡献同时给了 modal 时以 modal 为准）。
	Container string `json:"container,omitempty"`
	// Search 搜索框的补充规格（按钮文案 / 回车是否提交）；缺省 = 宿主默认。
	Search *SearchSpec `json:"search,omitempty"`
	// Filters 声明式筛选字段（宿主按 options 画下拉 / 单选）；当前选中值由宿主随动作参数带回。
	Filters []QueryFilter `json:"filters,omitempty"`
	// SortOptions 声明式排序选项；当前选中项由宿主随动作参数带回。
	SortOptions []SortOption `json:"sortOptions,omitempty"`
	// PageSize 每页条数（缺省 0 = 插件自己定页大小，宿主不主动分页）。
	PageSize int `json:"pageSize,omitempty"`
	// Item 结果行的组件与默认 props（每行 props 与它合并，行覆盖默认）。
	Item ItemSpec `json:"item"`
	// Actions 行内动作（宿主把被点的那一行的 {key, props} 作为 payload 带给动作）。
	Actions []RowAction `json:"actions,omitempty"`
	// Detail 行点击查看详情的动作（可选）：不点行不触发，避免列表 N+1；
	// 动作回 `data`（DataPayload）时宿主在详情层渲染。
	Detail *QueryDetail `json:"detail,omitempty"`
	// States 三态文案（缺省用宿主文案）。
	States DataStates `json:"states,omitempty"`
	// Footer 模态框页脚（说明文案 + 关闭按钮文案）；缺省 = 宿主不画页脚。
	Footer *DataFooter `json:"footer,omitempty"`
	// KeepResultsOnError 查询失败时是否保留上一次的结果（缺省 false = 失败即换成错误视图）。
	KeepResultsOnError *bool `json:"keepResultsOnError,omitempty"`
	// RowState 行态推导：宿主拿每行 props[KeyProp] 当作效果 Effect 的入参，问执行器
	// 「这条是不是已经生效」，据此把行内动作切到 done 态。
	RowState *RowState `json:"rowState,omitempty"`
}

// QueryFilter 声明式筛选字段：宿主按 options 画下拉（缺省）或单选组，选中值随动作参数带回。
type QueryFilter struct {
	// Key 筛选键名（动作参数 filters[key] 的键）；同一份贡献内不允许重复。
	Key string `json:"key"`
	// Label 筛选字段名（缺省回落 Key）。
	Label Text `json:"label,omitempty"`
	// Type 控件形态：select（缺省）| radio。未知取值被清空。
	Type string `json:"type,omitempty"`
	// Options 候选值；Value 必填，Label 缺省回落 Value。
	Options []FilterOption `json:"options,omitempty"`
	// Default 缺省选中值；不在 Options 里时宿主回落第一个选项（空 = 不选）。
	Default string `json:"default,omitempty"`
	// Help 字段下的说明文案。
	Help Text `json:"help,omitempty"`
}

// FilterOption 一个筛选候选值。
type FilterOption struct {
	Value string `json:"value"`
	Label Text   `json:"label,omitempty"`
}

// SortOption 一个排序选项。
type SortOption struct {
	// Key 排序键名（动作参数 sort.key 的键）；同一份贡献内不允许重复。
	Key string `json:"key"`
	// Label 选项名（缺省回落 Key）。
	Label Text `json:"label,omitempty"`
	// Direction 方向：asc（缺省）| desc。未知取值被清空。
	Direction string `json:"direction,omitempty"`
	// Default 是否缺省选中；多个默认只认第一个。
	Default bool `json:"default,omitempty"`
}

// QueryDetail 行点击查看详情的动作声明。
type QueryDetail struct {
	// Action 详情动作 id；宿主把被点行的 {key, props} 作为 payload 带给它。
	Action string `json:"action"`
	// Label 详情入口的可选文案（行的可点提示；缺省用宿主默认）。
	Label Text `json:"label,omitempty"`
}

// 筛选字段控件形态 / 排序方向白名单。
var (
	filterTypes    = []string{"select", "radio"}
	sortDirections = []string{"asc", "desc"}
)

// SearchSpec 搜索框的补充规格。
type SearchSpec struct {
	// Button 搜索按钮文案；空 = 不画按钮。
	Button Text `json:"button,omitempty"`
	// SubmitOnEnter 回车是否提交（缺省 false = 沿用 debounceMs 的口径）。
	SubmitOnEnter *bool `json:"submitOnEnter,omitempty"`
}

// DataFooter 数据源模态框的页脚。
type DataFooter struct {
	Note  Text `json:"note,omitempty"`
	Close Text `json:"close,omitempty"`
}

// RowState 行态推导规格（Effect = 宿主效果词，KeyProp = 行 props 里取入参的键名）。
type RowState struct {
	Effect  string `json:"effect"`
	KeyProp string `json:"keyProp"`
}

// ItemSpec 结果行的渲染规格。Component 必须在组件库里（目前只有 list-item）。
type ItemSpec struct {
	Component string         `json:"component"`
	Props     map[string]any `json:"props,omitempty"`
}

// ItemComponents 可以当数据源结果行的组件。
var ItemComponents = []string{ComponentListItem}

// IsItemComponent 该组件能不能当数据源结果行。
func IsItemComponent(name string) bool {
	for _, item := range ItemComponents {
		if item == name {
			return true
		}
	}
	return false
}

// RowAction 行内动作。ID 是插件动作 id；宿主按它 invoke，并把行 payload 带上。
type RowAction struct {
	ID                 string   `json:"id"`
	Label              Text     `json:"label"`
	Icon               string   `json:"icon,omitempty"`
	Style              string   `json:"style,omitempty"` // default | primary | danger | secondary
	Confirm            Text     `json:"confirm,omitempty"`
	RequirePermissions []string `json:"requirePermissions,omitempty"`
	// States 过渡态（pending = 执行中，done = 已生效）。
	States *RowActionStates `json:"states,omitempty"`
}

// RowActionStates 行内动作的过渡态文案与图标。
type RowActionStates struct {
	Pending *RowActionState `json:"pending,omitempty"`
	Done    *RowActionState `json:"done,omitempty"`
}

// RowActionState 行内动作的一个过渡态。
type RowActionState struct {
	Label    Text   `json:"label,omitempty"`
	Icon     string `json:"icon,omitempty"`
	Disabled *bool  `json:"disabled,omitempty"`
}

// DataStates 三态文案（K0 · F1 第 8 条：语义由贡献带、渲染由宿主做）。
type DataStates struct {
	Idle    *StateSpec `json:"idle,omitempty"` // 还没查过
	Loading *StateSpec `json:"loading,omitempty"`
	Empty   *StateSpec `json:"empty,omitempty"`
	Error   *StateSpec `json:"error,omitempty"`
}

// StateSpec 一个状态的文案与图标（都可以用 {"$t":"key"}）。
type StateSpec struct {
	Title       Text   `json:"title,omitempty"`
	Description Text   `json:"description,omitempty"`
	Icon        string `json:"icon,omitempty"`
	// Rows loading 态画几行骨架（缺省 3，1–10）。
	Rows int `json:"rows,omitempty"`
	// Shape 骨架形状：row-card（行卡片骨架）；空 = 宿主默认。未知取值被清空。
	Shape string `json:"shape,omitempty"`
	// Variant 状态的画法：dashed（虚线框）/ inline（行内条）；空 = 宿主默认。未知取值被清空。
	Variant string `json:"variant,omitempty"`
}

// 宿主定义的枚举：入口变体 / 模态框容器 / 状态形状与画法 / 结果行变体。
// 未知取值一律清空（丢弃这个取值，不丢贡献）—— 插件写错一个词不该让整条入口消失。
var (
	areaVariants    = []string{"entry"}
	modalContainers = []string{"heroui", "radix"}
	stateShapes     = []string{"row-card"}
	stateVariants   = []string{"dashed", "inline"}
	itemVariants    = []string{"card"}
)

// normalizeEnum 取值在白名单里就原样返回（去掉首尾空白），否则清空。
func normalizeEnum(value string, allowed []string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	for _, item := range allowed {
		if item == value {
			return value
		}
	}
	return ""
}

// DataPayload 插件对一次数据源查询的回答。
//
// 游标分页：NextCursor 是下一页的不透明游标（宿主原样回传给动作）；HasMore 表示是否还有下一页。
// 两者都缺省 = 一次性返回全部，宿主不画「加载更多」。
type DataPayload struct {
	Items []DataItem `json:"items"`
	Total int        `json:"total"`
	// NextCursor 下一页游标；空串 = 没有下一页。
	NextCursor string `json:"nextCursor,omitempty"`
	// HasMore 是否还有下一页；缺省 false。
	HasMore bool `json:"hasMore,omitempty"`
}

// DataItem 一行结果：key 是这一行的稳定标识，props 交给宿主组件渲染。
type DataItem struct {
	Key   string         `json:"key"`
	Props map[string]any `json:"props,omitempty"`
}

// AreaContributionID 宿主归一后的贡献 id。
func AreaContributionID(pluginID, localID string) string { return pluginID + ":" + localID }

// NormalizeAreaContributions 把一个插件声明的统一形状贡献清洗成宿主下发的形状：
//
//   - id 改写成 "<pluginID>:<localId>"；Source = "plugin:<pluginID>"；Plugin / Permissions 由宿主注入；
//   - 同 area 内 id 重复 ⇒ **替换**（保留最后一条），不堆叠；
//   - area 不在目录里 / 目录里但不由统一形状渲染 / 没有入口（action·modal·query 恰好一个）/
//     组件树违规 / 权限词非法 ⇒ 丢弃并留一条 warn（插件作者的错要能在日志里查到）；
//   - 图标不做白名单校验：插件图标由作者提供，宿主认不出的图标渲染时回退默认图标。
//
// 返回值按 area 稳定排序（area 名升序、order 升序、id 升序），前端不会因 map 迭代顺序跳位。
func NormalizeAreaContributions(pluginID string, items []AreaContribution, permissions []string) []AreaContribution {
	if pluginID == "" || len(items) == 0 {
		return nil
	}
	type slot struct {
		area Area
		id   string
	}
	kept := make(map[slot]AreaContribution, len(items))
	order := make([]slot, 0, len(items))
	for _, item := range items {
		localID := strings.TrimSpace(item.ID)
		reason := areaDropReason(item)
		if reason != "" {
			slog.Warn("plugin area contribution dropped",
				"module", "plugin", "action", "sanitize", "resource", "area-contribution", "result", "dropped",
				"pluginId", pluginID, "id", item.ID, "area", string(item.Area), "reason", reason)
			continue
		}
		normalized := item
		normalized.ID = AreaContributionID(pluginID, localID)
		normalized.Plugin = pluginID
		normalized.Source = "plugin:" + pluginID
		// 注入的权限词必须是规范词（裁空白 + 去重 + 丢空串）：前端 bridge 用 new Set(permissions)
		// 精确匹配，带空白的原样词会让沙箱面板静默 permission denied。
		normalized.Permissions = normalizeRequirePermissions(permissions)
		normalized.Title = fallbackText(item.Title, localID)
		normalized.Visible = boolPtr(item.Visible == nil || *item.Visible)
		normalized.Selection = selectionOrNone(item.Selection)
		normalized.Variant = normalizeEnum(item.Variant, areaVariants)
		if item.Variant != "" && normalized.Variant == "" {
			slog.Warn("plugin area contribution variant cleared",
				"module", "plugin", "action", "sanitize", "resource", "area-contribution", "result", "variant-cleared",
				"pluginId", pluginID, "id", item.ID, "variant", item.Variant)
		}
		if normalized.Modal != nil {
			modal := *normalized.Modal
			modal.Container = normalizeEnum(modal.Container, modalContainers)
			// 组件树清洗降级：未知组件 / 非法 props 节点跳过、超限截断，不让整条贡献消失。
			modal.Body = CleanComponentTree(modal.Body)
			modal.Footer = CleanComponentTree(modal.Footer)
			normalized.Modal = &modal
		}
		normalized.Query = normalizeDataSource(item.Query)
		key := slot{area: item.Area, id: normalized.ID}
		if _, dup := kept[key]; !dup {
			order = append(order, key)
		} else {
			slog.Warn("plugin area contribution replaced",
				"module", "plugin", "action", "sanitize", "resource", "area-contribution", "result", "replaced",
				"pluginId", pluginID, "id", normalized.ID, "area", string(item.Area))
		}
		kept[key] = normalized
	}
	out := make([]AreaContribution, 0, len(order))
	for _, key := range order {
		out = append(out, kept[key])
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Area != out[j].Area {
			return out[i].Area < out[j].Area
		}
		if out[i].Order != out[j].Order {
			return out[i].Order < out[j].Order
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// validateAreaContribution 校验一条贡献的内在合法性（空串 = 没问题）。
func validateAreaContribution(item AreaContribution) string {
	hasAction := strings.TrimSpace(item.Action) != ""
	hasModal := item.Modal != nil
	hasQuery := item.Query != nil
	switch {
	case hasAction && (hasModal || hasQuery):
		return "action cannot be combined with modal / query"
	case !hasAction && !hasModal && !hasQuery:
		return "needs one of action / modal / query"
	}
	switch item.Selection {
	case "", SelectionNone, SelectionSingle, SelectionMulti:
	default:
		return "unsupported selection"
	}
	for _, perm := range item.RequirePermissions {
		if !IsValidPermission(strings.TrimSpace(perm)) {
			return "unknown requirePermissions " + perm
		}
	}
	if item.Modal != nil {
		// modal 与 query 同时出现时，modal 只是 query 模态框的外壳，body 可以为空。
		if len(item.Modal.Body) == 0 && !hasQuery {
			return "modal without body"
		}
		// 组件树违规不在丢弃口径内：归一化路径走 CleanComponentTree 清洗降级（见下），
		// 严格校验只在契约测试（conformance）里报错。
	}
	if item.Query != nil {
		query := item.Query
		if strings.TrimSpace(query.Action) == "" {
			return "query without action"
		}
		if !IsItemComponent(query.Item.Component) {
			return "unknown item component " + query.Item.Component
		}
		if err := validatePropValue("query.item.props", map[string]any(query.Item.Props)); err != nil {
			return err.Error()
		}
		if query.DebounceMs < 0 || query.DebounceMs > 5000 {
			return "query.debounceMs out of range (0..5000)"
		}
		if query.PageSize < 0 || query.PageSize > 100 {
			return "query.pageSize out of range (0..100)"
		}
		filterKeys := make(map[string]bool, len(query.Filters))
		for _, filter := range query.Filters {
			key := strings.TrimSpace(filter.Key)
			if key == "" {
				return "query.filter without key"
			}
			if filterKeys[key] {
				return "duplicate query filter " + key
			}
			filterKeys[key] = true
			for _, option := range filter.Options {
				if strings.TrimSpace(option.Value) == "" {
					return "query.filter option without value"
				}
			}
		}
		sortKeys := make(map[string]bool, len(query.SortOptions))
		for _, option := range query.SortOptions {
			key := strings.TrimSpace(option.Key)
			if key == "" {
				return "query sort option without key"
			}
			if sortKeys[key] {
				return "duplicate query sort option " + key
			}
			sortKeys[key] = true
		}
		if query.Detail != nil && strings.TrimSpace(query.Detail.Action) == "" {
			return "query.detail without action"
		}
		seen := make(map[string]bool, len(query.Actions))
		for _, action := range query.Actions {
			id := strings.TrimSpace(action.ID)
			if id == "" {
				return "row action without id"
			}
			if seen[id] {
				return "duplicate row action " + id
			}
			seen[id] = true
			switch action.Style {
			case "", "default", "primary", "danger", "secondary":
			default:
				return "unknown row action style " + action.Style
			}
			for _, perm := range action.RequirePermissions {
				if !IsValidPermission(strings.TrimSpace(perm)) {
					return "unknown row action requirePermissions " + perm
				}
			}
		}
	}
	return ""
}

// areaDropReason 一条贡献为什么会被宿主丢弃（空串 = 没问题）。
// 归一与 AreaContributionProblem 共用这一份，保证「宿主丢它的原因」和「契约测试报的原因」永远一致。
func areaDropReason(item AreaContribution) string {
	switch {
	case !IsSupportedArea(item.Area):
		return "unsupported area " + string(item.Area)
	case !IsUnifiedArea(item.Area):
		return "area " + string(item.Area) + " is rendered by the legacy track (views / settings.section)"
	case strings.TrimSpace(item.ID) == "":
		return "empty id"
	default:
		return validateAreaContribution(item)
	}
}

// AreaContributionProblem 一条贡献为什么会被宿主丢弃（空串 = 没问题）。
// 契约测试拿它给插件作者一句人话；四个分支与 NormalizeAreaContributions 的丢弃条件一一对应。
func AreaContributionProblem(item AreaContribution) string { return areaDropReason(item) }

// normalizeDataSource 补齐数据源的缺省值（auto、loading 行数）。
func normalizeDataSource(query *DataSource) *DataSource {
	if query == nil {
		return nil
	}
	out := *query
	out.Auto = boolPtr(query.Auto == nil || *query.Auto)
	out.Container = normalizeEnum(query.Container, modalContainers)
	out.States.Loading = withStateDefaults(out.States.Loading, 3)
	out.States.Idle = withStateDefaults(out.States.Idle, 0)
	out.States.Empty = withStateDefaults(out.States.Empty, 0)
	out.States.Error = withStateDefaults(out.States.Error, 0)
	out.Item.Props = normalizeItemProps(out.Item.Props)
	out.Actions = normalizeRowActions(query.Actions)
	out.Filters = normalizeQueryFilters(query.Filters)
	out.SortOptions = normalizeSortOptions(query.SortOptions)
	if query.PageSize < 0 {
		out.PageSize = 0
	} else if query.PageSize > 100 {
		out.PageSize = 100
	}
	if query.Detail != nil && strings.TrimSpace(query.Detail.Action) != "" {
		detail := *query.Detail
		out.Detail = &detail
	}
	if query.Search != nil {
		search := *query.Search
		out.Search = &search
	}
	if query.Footer != nil {
		footer := *query.Footer
		out.Footer = &footer
	}
	if query.RowState != nil {
		rowState := *query.RowState
		out.RowState = &rowState
	}
	return &out
}

// normalizeItemProps 结果行默认 props：拷贝一份（不与插件共享 map），并把 K1 新增的
// 枚举 / 布尔 props 里取值不合法的键丢掉（K0 的 props 本来不做白名单，只拒 HTML）。
func normalizeItemProps(props map[string]any) map[string]any {
	if len(props) == 0 {
		return props
	}
	out := make(map[string]any, len(props))
	for key, value := range props {
		out[key] = value
	}
	if variant, ok := out["variant"]; ok {
		text, isText := variant.(string)
		if !isText || normalizeEnum(text, itemVariants) == "" {
			delete(out, "variant")
		}
	}
	if avatarText, ok := out["avatarText"]; ok {
		if _, isBool := avatarText.(bool); !isBool {
			delete(out, "avatarText")
		}
	}
	return out
}

// normalizeRowActionState 拷贝过渡态（图标不再做白名单校验，原样保留给宿主渲染层回落）。
func normalizeRowActions(actions []RowAction) []RowAction {
	if len(actions) == 0 {
		return nil
	}
	out := make([]RowAction, len(actions))
	for i, action := range actions {
		out[i] = action
		if action.States == nil {
			continue
		}
		states := *action.States
		states.Pending = normalizeRowActionState(states.Pending)
		states.Done = normalizeRowActionState(states.Done)
		out[i].States = &states
	}
	return out
}

// normalizeQueryFilters 拷贝并清洗筛选字段：未知类型清空；缺选项的值不在这里丢（宿主回落）。
func normalizeQueryFilters(filters []QueryFilter) []QueryFilter {
	if len(filters) == 0 {
		return nil
	}
	out := make([]QueryFilter, 0, len(filters))
	for _, filter := range filters {
		key := strings.TrimSpace(filter.Key)
		if key == "" {
			continue
		}
		cleaned := filter
		cleaned.Key = key
		cleaned.Type = normalizeEnum(filter.Type, filterTypes)
		if len(filter.Options) > 0 {
			options := make([]FilterOption, 0, len(filter.Options))
			for _, option := range filter.Options {
				value := strings.TrimSpace(option.Value)
				if value == "" {
					continue
				}
				option.Value = value
				options = append(options, option)
			}
			cleaned.Options = options
		}
		out = append(out, cleaned)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// normalizeSortOptions 拷贝并清洗排序选项：未知方向清空；多个默认只认第一个。
func normalizeSortOptions(options []SortOption) []SortOption {
	if len(options) == 0 {
		return nil
	}
	out := make([]SortOption, 0, len(options))
	seenDefault := false
	for _, option := range options {
		key := strings.TrimSpace(option.Key)
		if key == "" {
			continue
		}
		cleaned := option
		cleaned.Key = key
		cleaned.Direction = normalizeEnum(option.Direction, sortDirections)
		if cleaned.Default {
			if seenDefault {
				cleaned.Default = false
			} else {
				seenDefault = true
			}
		}
		out = append(out, cleaned)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func normalizeRowActionState(state *RowActionState) *RowActionState {
	if state == nil {
		return nil
	}
	out := *state
	return &out
}

func withStateDefaults(spec *StateSpec, rows int) *StateSpec {
	out := StateSpec{Rows: rows}
	if spec != nil {
		out = *spec
		if out.Rows <= 0 && rows > 0 {
			out.Rows = rows
		}
	}
	if out.Rows < 0 {
		out.Rows = 0
	}
	if out.Rows > 10 {
		out.Rows = 10
	}
	out.Shape = normalizeEnum(out.Shape, stateShapes)
	out.Variant = normalizeEnum(out.Variant, stateVariants)
	return &out
}

func fallbackText(text Text, fallback string) Text {
	if text.IsZero() {
		return Plain(fallback)
	}
	return text
}

func selectionOrNone(selection string) string {
	if strings.TrimSpace(selection) == "" {
		return SelectionNone
	}
	return selection
}

func boolPtr(value bool) *bool { return &value }

// AreaContributionActions 一条贡献上可被 invoke 的动作 id 及其动作级权限
// （宿主 Invoke 门用它替代「只认 Contribution.Action」的旧匹配：数据源的查询动作、
// 行内动作也在这里）。返回顺序：入口 action → query.action → 行内动作。
func AreaContributionActions(item AreaContribution) []string {
	out := make([]string, 0, 4)
	if id := strings.TrimSpace(item.Action); id != "" {
		out = append(out, id)
	}
	if item.Query != nil {
		if id := strings.TrimSpace(item.Query.Action); id != "" {
			out = append(out, id)
		}
		if item.Query.Detail != nil {
			if id := strings.TrimSpace(item.Query.Detail.Action); id != "" {
				out = append(out, id)
			}
		}
		for _, action := range item.Query.Actions {
			if id := strings.TrimSpace(action.ID); id != "" {
				out = append(out, id)
			}
		}
	}
	return out
}
