package plugin

// 声明式宿主 UI（K0 · F1 扩展）：插件只交纯 JSON 数据/声明，宿主用原生组件渲染。
//
// 三类能力：
//   - ResultKindFormModal：动作返回动态表单模态框（字段由宿主 HeroUI 控件画，提交后再调插件动作）；
//   - ResultKindLinkResult：动作返回链接结果模态框（label + 只读 URL + 复制/打开，宿主统一校验 URL）；
//   - ResultKindPanel：settings.section 的宿主内嵌面板（表单 + 列表 + 行内动作，宿主负责滚动/样式/骨架/错误态）。
//
// 三条硬边界：
//   - 不传 HTML / JS：所有文案 Text 按纯文本渲染（字面量或 {"$t":"key"}）；
//   - 链接 URL 只能是 http(s) 或宿主相对路径且不含控制字符（由宿主校验，非法整份拒绝）；
//   - 面板/表单/列表都有数量与深度上限，宿主超限按非法处理，不替插件猜。

// FormFieldTypes 声明式表单支持的字段类型（排序）。
var FormFieldTypes = []string{
	"multiSelect", "number", "select", "switch", "text", "textarea", "url",
}

// IsFormFieldType 该类型是否属于声明式表单字段。
func IsFormFieldType(kind string) bool {
	for _, item := range FormFieldTypes {
		if item == kind {
			return true
		}
	}
	return false
}

// DeclarativeOption 一个下拉选项。Value 必填且非空；Label 缺省回落 Value。
type DeclarativeOption struct {
	Value    string `json:"value"`
	Label    Text   `json:"label,omitempty"`
	Hint     Text   `json:"hint,omitempty"`
	Depth    int    `json:"depth,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
}

// DeclarativeOptionGroup 分组选项（例如内置视图 / 智能文件夹 / 订阅文件夹）。
type DeclarativeOptionGroup struct {
	ID      string              `json:"id,omitempty"`
	Label   Text                `json:"label"`
	Options []DeclarativeOption `json:"options"`
}

// FormField 动态表单字段。Default 的形状随类型：switch 用 bool、multiSelect 用 []string，其它用 string。
type FormField struct {
	Key            string                   `json:"key"`
	Type           string                   `json:"type"`
	Label          Text                     `json:"label,omitempty"`
	Help           Text                     `json:"help,omitempty"`
	Placeholder    Text                     `json:"placeholder,omitempty"`
	Required       bool                     `json:"required,omitempty"`
	Default        any                      `json:"default,omitempty"`
	Options        []DeclarativeOption      `json:"options,omitempty"`
	Sections       []DeclarativeOptionGroup `json:"sections,omitempty"`
	Searchable     bool                     `json:"searchable,omitempty"`
	ExclusiveGroup string                   `json:"exclusiveGroup,omitempty"`
	Rows           int                      `json:"rows,omitempty"`
	Copyable       bool                     `json:"copyable,omitempty"`
}

// FormRule 跨字段校验规则：anyOf = keys 至少一项非空；allOf = keys 都必须非空。
type FormRule struct {
	Type    string   `json:"type"`
	Keys    []string `json:"keys"`
	Message Text     `json:"message,omitempty"`
}

// ActionSpec 声明式 UI 里的一次动作调用（表单提交 / 面板刷新 / 行内动作复用）。
type ActionSpec struct {
	ID           string         `json:"id,omitempty"`
	Action       string         `json:"action"`
	Label        Text           `json:"label,omitempty"`
	Icon         string         `json:"icon,omitempty"`
	Style        string         `json:"style,omitempty"`
	Surface      Surface        `json:"surface,omitempty"`
	Params       map[string]any `json:"params,omitempty"`
	Confirm      Text           `json:"confirm,omitempty"`
	ConfirmLabel Text           `json:"confirmLabel,omitempty"`
	CancelLabel  Text           `json:"cancelLabel,omitempty"`
	// Disabled 缺省 false：true = 宿主渲染成不可点（不调插件动作）。
	Disabled bool `json:"disabled,omitempty"`
}

// FormSpec 动态表单规格：字段 + 规则 + 提交动作。
type FormSpec struct {
	Title       Text        `json:"title,omitempty"`
	Description Text        `json:"description,omitempty"`
	Icon        string      `json:"icon,omitempty"`
	Size        string      `json:"size,omitempty"`
	Fields      []FormField `json:"fields"`
	Rules       []FormRule  `json:"rules,omitempty"`
	Submit      ActionSpec  `json:"submit"`
	CancelLabel Text        `json:"cancelLabel,omitempty"`
}

// LinkItemSpec 一条可复制链接（label + URL）。Open 为 true 时宿主在 URL 为 http(s) 时显示打开按钮。
type LinkItemSpec struct {
	Label     Text   `json:"label,omitempty"`
	URL       string `json:"url"`
	Hint      Text   `json:"hint,omitempty"`
	CopyLabel Text   `json:"copyLabel,omitempty"`
	Open      bool   `json:"open,omitempty"`
}

// LinkResultSpec 链接结果模态框规格。
type LinkResultSpec struct {
	Title       Text           `json:"title,omitempty"`
	Description Text           `json:"description,omitempty"`
	Icon        string         `json:"icon,omitempty"`
	Size        string         `json:"size,omitempty"`
	Items       []LinkItemSpec `json:"items"`
	Note        Text           `json:"note,omitempty"`
	DoneLabel   Text           `json:"doneLabel,omitempty"`
}

// PanelBadge 列表行上的徽标（类型 / 状态）。
type PanelBadge struct {
	Label Text   `json:"label"`
	Tone  string `json:"tone,omitempty"`
}

// PanelRow 面板列表的一行：标题 + 徽标 + meta + 链接 + 行内动作。
type PanelRow struct {
	Key     string         `json:"key"`
	Title   Text           `json:"title"`
	Badges  []PanelBadge   `json:"badges,omitempty"`
	Meta    []Text         `json:"meta,omitempty"`
	Links   []LinkItemSpec `json:"links,omitempty"`
	Actions []ActionSpec   `json:"actions,omitempty"`
}

// InfoItemSpec 信息段里的一条 label + 纯文本值，可按需提供复制按钮。
// Value 是纯文本（不解析链接、不接收 HTML）；宿主按文本渲染。
type InfoItemSpec struct {
	Key      string `json:"key,omitempty"`
	Label    Text   `json:"label"`
	Value    string `json:"value"`
	Hint     Text   `json:"hint,omitempty"`
	Mono     bool   `json:"mono,omitempty"`
	Copyable bool   `json:"copyable,omitempty"`
}

// PanelToggleSpec 信息组标题行右侧的开关：Checked 为当前状态，切换时宿主调用 Action，
// 并把 {Key: 新状态} 合并进 Action.Params；Checked=false 时该组内容折叠不渲染。
type PanelToggleSpec struct {
	Key     string     `json:"key"`
	Label   Text       `json:"label,omitempty"`
	Checked bool       `json:"checked"`
	Action  ActionSpec `json:"action"`
}

// InfoGroupSpec 信息段里的一组连接信息/状态（例如一种协议接口）。
// Items 为只读可复制项；Fields + Submit 为组内可编辑字段（例如凭据），随 Toggle 一起折叠。
type InfoGroupSpec struct {
	Key         string           `json:"key,omitempty"`
	Title       Text             `json:"title"`
	Description Text             `json:"description,omitempty"`
	Badges      []PanelBadge     `json:"badges,omitempty"`
	Items       []InfoItemSpec   `json:"items,omitempty"`
	Fields      []FormField      `json:"fields,omitempty"`
	Submit      *ActionSpec      `json:"submit,omitempty"`
	Toggle      *PanelToggleSpec `json:"toggle,omitempty"`
	Actions     []ActionSpec     `json:"actions,omitempty"`
}

// PanelTabSpec 一个标签页：标题 + 自己的若干面板段（不可再嵌套 tabs）。
type PanelTabSpec struct {
	Key      string         `json:"key"`
	Title    Text           `json:"title"`
	Sections []PanelSection `json:"sections"`
}

// PanelSection 面板的一段：
//   - type=form 时用 Fields/Rules/Submit；
//   - type=linkList 时用 Count/Rows/空态文案；
//   - type=info 时用 Groups（label + 可复制纯文本值 + 徽标）与 Actions（段级动作）；
//   - type=tabs 时用 Tabs（每个标签页自带若干非 tabs 子段）。
type PanelSection struct {
	Type             string          `json:"type"`
	Title            Text            `json:"title,omitempty"`
	Description      Text            `json:"description,omitempty"`
	Fields           []FormField     `json:"fields,omitempty"`
	Rules            []FormRule      `json:"rules,omitempty"`
	Submit           *ActionSpec     `json:"submit,omitempty"`
	CancelLabel      Text            `json:"cancelLabel,omitempty"`
	Count            Text            `json:"count,omitempty"`
	Rows             []PanelRow      `json:"rows,omitempty"`
	EmptyTitle       Text            `json:"emptyTitle,omitempty"`
	EmptyDescription Text            `json:"emptyDescription,omitempty"`
	Groups           []InfoGroupSpec `json:"groups,omitempty"`
	Tabs             []PanelTabSpec  `json:"tabs,omitempty"`
	Actions          []ActionSpec    `json:"actions,omitempty"`
}

// PanelSpec 设置卡片内嵌的宿主渲染面板：表单段 + 链接列表段，动作后按 Refresh 动作重新拉取。
type PanelSpec struct {
	Sections []PanelSection `json:"sections"`
	Refresh  *ActionSpec    `json:"refresh,omitempty"`
}
