package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/kue02/krss/sdk/model"
)

// Surface 是宿主暴露的「可插入位置」。名单由 krss 单方面决定，插件只能用这些。
type Surface string

const (
	SurfaceEntryContextMenu   Surface = "entry.contextmenu"
	SurfaceEntryListToolbar   Surface = "entry.list.toolbar"
	SurfaceEntryReaderToolbar Surface = "entry.reader.toolbar"
	SurfaceEntryReaderBody    Surface = "entry.reader.body"
	SurfaceFeedContextMenu    Surface = "feed.contextmenu"
	SurfaceFolderContextMenu  Surface = "folder.contextmenu"
	SurfaceFilterContextMenu  Surface = "filter.contextmenu"
	SurfaceFilterEditorFooter Surface = "filter.editor.footer"
	SurfaceSettingsSection    Surface = "settings.section"
	SurfaceAppCommand         Surface = "app.command"
	SurfaceViewToolbar        Surface = "view.toolbar"
	// SurfaceEntryDetailFooter 条目详情页底部的「富面板」挂点（视频评论区从这挂）。
	// 与其它「按钮/菜单项」挂点不同：这里的贡献带 Page，渲染成沙箱 iframe 面板，不带 Action。
	SurfaceEntryDetailFooter Surface = "entry.detail.footer"
	// SurfaceFeedEdit 订阅编辑弹窗（三期）内的「来自插件」挂点：贡献可带 Page（沙箱 iframe
	// 富面板）或 Panel（宿主声明式面板，推荐）；不带 Page/Panel 的普通动作项由宿主丢弃并留 warn。
	SurfaceFeedEdit Surface = "feed.edit"
	// SurfaceFolderEdit 文件夹编辑弹窗内的「来自插件」挂点：只接受 Panel 声明式面板贡献
	// （宿主原生渲染，与订阅编辑弹窗同口径），不带 Page 富页面。
	SurfaceFolderEdit Surface = "folder.edit"
	// SurfaceAddFeedSource 添加订阅源页面的插件来源入口：动作类贡献渲染为按钮（点调插件动作，
	// 可按既有结果链返回声明式 Modal / 页面模态）；带 Page 的贡献渲染成沙箱面板。
	SurfaceAddFeedSource Surface = "add-feed.source"
	// SurfaceReaderSidebar 文章阅读器正文栏侧边区块：沙箱面板 / 动作入口都挂这里，
	// 与阅读器正文、目录互不挤占；无贡献时宿主不占位。
	SurfaceReaderSidebar Surface = "reader.sidebar"
	// SurfaceEntryDetailSidebar 条目详情页侧边区块，与 entry.detail.footer 并存：
	// 沙箱面板 / 动作入口挂在侧边，footer 的评论类插件不受影响。
	SurfaceEntryDetailSidebar Surface = "entry.detail.sidebar"
)

var Surfaces = []Surface{
	SurfaceEntryContextMenu,
	SurfaceEntryListToolbar,
	SurfaceEntryReaderToolbar,
	SurfaceEntryReaderBody,
	SurfaceFeedContextMenu,
	SurfaceFolderContextMenu,
	SurfaceFilterContextMenu,
	SurfaceFilterEditorFooter,
	SurfaceSettingsSection,
	SurfaceAppCommand,
	SurfaceViewToolbar,
	SurfaceEntryDetailFooter,
	SurfaceFeedEdit,
	SurfaceFolderEdit,
	SurfaceAddFeedSource,
	SurfaceReaderSidebar,
	SurfaceEntryDetailSidebar,
}

func IsSupportedSurface(s Surface) bool {
	for _, item := range Surfaces {
		if item == s {
			return true
		}
	}
	return false
}

const (
	SelectionNone   = "none"
	SelectionSingle = "single"
	SelectionMulti  = "multi"
)

type TextRange struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Text  string `json:"text"`
}

type Selection struct {
	EntryIDs  []int64    `json:"entryIds,omitempty"`
	FeedIDs   []int64    `json:"feedIds,omitempty"`
	FilterID  *int64     `json:"filterId,omitempty"`
	FolderID  *int64     `json:"folderId,omitempty"`
	ViewID    *int64     `json:"viewId,omitempty"`
	TextRange *TextRange `json:"textRange,omitempty"`
}

func (s Selection) IsEmpty() bool {
	return len(s.EntryIDs) == 0 && len(s.FeedIDs) == 0 && s.FilterID == nil && s.FolderID == nil && s.ViewID == nil && s.TextRange == nil
}

// Contribution 是插件声明的一条界面贡献。
type Contribution struct {
	// Plugin 由宿主在聚合时注入（插件自己声明时不用填）：前端靠它知道该调哪个插件。
	Plugin    string   `json:"plugin,omitempty"`
	ID        string   `json:"id"`
	Surface   Surface  `json:"surface"`
	Op        string   `json:"op,omitempty"`
	Target    string   `json:"target,omitempty"`
	Action    string   `json:"action"`
	Label     string   `json:"label"`
	Icon      string   `json:"icon,omitempty"`
	Group     string   `json:"group,omitempty"`
	Confirm   string   `json:"confirm,omitempty"`
	Fields    []Field  `json:"fields,omitempty"`
	Selection string   `json:"selection"`
	Refresh   []string `json:"refresh,omitempty"`

	// Page 富面板挂点（entry.detail.footer）的 HTML 入口，相对 `/api/plugins/:id/ui/`。
	// 声明了 Page 的贡献必须是富面板 surface（见 registry.sanitizeContributions），
	// 否则丢弃 —— 防止把 iframe 面板塞进按钮 / 右键菜单。
	Page string `json:"page,omitempty"`
	// Match 主机后缀匹配（如 bilibili.com / youtube.com）：前端按当前条目 URL 的 host 过滤，
	// 空 = 不限制。只对带 Page 的富面板有意义。
	//
	// 兼容：插件 Go 代码里大量是 `Match: "bilibili.com"` 字符串字面量，类型保持不变；
	// 需要 types/feedIds/hosts 对象谓词时写 MatchSpec（或让 JSON 的 `match` 是对象，
	// UnmarshalJSON 会自动解析进 MatchSpec，见下）。
	Match string `json:"match,omitempty"`
	// MatchSpec 富面板挂点的对象匹配谓词（契约 v2 §5.4）：types/feedIds/hosts 三者同时满足才命中，
	// 空/缺省表示该维度不限。旧字符串 match 仍走 Match（前端归一为 {hosts:[…]}）。
	MatchSpec *MatchSpec `json:"matchSpec,omitempty"`
	// Order 同挂点内的排序权重（小的在前，缺省 0）。前端按它稳定升序排列面板。
	Order int `json:"order,omitempty"`
	// Height 沙箱富页面（settings.section page）的建议高度（px；0 = 宿主默认 420）。
	// 只对带 Page 的富面板生效，宿主会收敛到安全区间。
	Height int `json:"height,omitempty"`
	// Panel 宿主渲染声明式面板：该贡献不带 Page，宿主在挂点里调用 Action，按返回的
	// ResultKindPanel（PanelSpec）用原生组件渲染并负责刷新。支持 settings.section（设置卡片内嵌）、
	// feed.edit / folder.edit（订阅/文件夹编辑弹窗的「来自插件」内嵌）。与 Page 互斥；不需要 ui:custom 权限。
	Panel bool `json:"panel,omitempty"`
	// Permissions 由宿主在聚合时注入该插件声明的 Meta.Permissions（与 View.Permissions 同口径），
	// 前端据此建沙箱 bridge（缺了 network / data 之类会 permission denied）。
	Permissions []string `json:"permissions,omitempty"`
	// RequirePermissions 是动作级权限要求（v2 §3.4）：由 SchemaActionsToContributions 从
	// settings.schema.groups[].actions[].permissions 归一写入，与插件级 Permissions 区分；
	// invoke 时按命中该贡献的 RequirePermissions 施加动作级门（feeds:write 允许 hostOps 写 feed 等）。
	RequirePermissions []string `json:"requirePermissions,omitempty"`
}

// PanelMatch 富面板挂点的匹配谓词对象形式（契约 v2 §5.4）：types/feedIds/hosts 三者
// 同时满足才命中；空/缺省表示该维度不限。前端对应 PluginPanelMatch。
type PanelMatch struct {
	// Types 内容类型白名单（article/picture/notification/social/video）；空 = 不限。
	Types []string `json:"types,omitempty"`
	// FeedIDs 订阅源白名单；空 = 不限。
	FeedIDs []int64 `json:"feedIds,omitempty"`
	// Hosts 主机后缀白名单（如 bilibili.com）；空 = 不限。
	Hosts []string `json:"hosts,omitempty"`
}

// MatchSpec 是 Contribution.MatchSpec 的类型（与 PanelMatch 同形）。
// `match` 写成对象时由 Contribution.UnmarshalJSON 解析到这里，再原样下发前端。
type MatchSpec = PanelMatch

// UnmarshalJSON 让 `match` 同时接受旧的字符串与新的对象谓词（契约 v2 §5.4 / §5.5）：
//   - `"match": "bilibili.com"` → Match（字符串，旧行为不变）；
//   - `"match": {"types":…,"feedIds":…,"hosts":…}` → MatchSpec（对象谓词）；
//   - `"match": null` / 缺省 → 两者都不动（安全空值）；
//   - 其它标量（数字/布尔等未知形态）→ 安全忽略，不报错、不影响其它字段。
//
// 自定义 Unmarshal 用 alias 承载其余字段，绝不丢 label/icon/page/action 等（用测试兜底）。
// 显式写 `"matchSpec": {...}` 的外来 JSON 也会被 alias 正常解析（此处的 Match 只接管 `match` 键，
// 层级更浅，优先于 alias 内的同名字段）。
func (c *Contribution) UnmarshalJSON(data []byte) error {
	type plain Contribution
	aux := struct {
		*plain
		Match json.RawMessage `json:"match"`
	}{plain: (*plain)(c)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	raw := bytes.TrimSpace(aux.Match)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	switch raw[0] {
	case '"':
		var host string
		if err := json.Unmarshal(raw, &host); err != nil {
			return err
		}
		c.Match = host
	case '{':
		var spec MatchSpec
		if err := json.Unmarshal(raw, &spec); err != nil {
			return err
		}
		c.MatchSpec = &spec
	default:
		// 未知标量形态（数字 / 布尔 / 数组）：安全忽略，保持 Match/MatchSpec 不变。
	}
	return nil
}

type ContributionsProvider interface {
	Contributions() []Contribution
}

type Invoker interface {
	Invoke(ctx context.Context, req InvokeRequest) (InvokeResult, error)
}

type InvokeRequest struct {
	Plugin    string    `json:"-"`
	Action    string    `json:"-"`
	Surface   Surface   `json:"surface"`
	Selection Selection `json:"selection"`
	// Config 凭证上下文（旧动作沿用）；Params 动作参数（settings.schema 动作 fields[] 的当前值，v2 §4.1 新增）。
	Config  map[string]string `json:"config,omitempty"`
	Params  map[string]any    `json:"params,omitempty"`
	Entries []model.Entry     `json:"entries,omitempty"`
	Feeds   []model.Feed      `json:"feeds,omitempty"`
	Filter  *model.Filter     `json:"filter,omitempty"`
	// Query 数据源查询的输入框内容（K0 · F1）。普通动作留空。
	Query string `json:"query,omitempty"`
	// Payload 动作自带的载荷（K0 · F1 第 7 条）：数据源的行内动作会收到被点那一行的
	// {key, props}；宿主把结果里的 data payload 回填到同一贡献的数据里。普通动作留空。
	Payload json.RawMessage `json:"payload,omitempty"`
	// Lang 当前界面语言（K0 · F1 插件 i18n）：宿主把 zh / en 带给插件，
	// 插件用它给动态文案选字典（静态文案走 {"$t":"key"} 由宿主解析）。空 = 插件自己回落。
	Lang string `json:"lang,omitempty"`
	// BaseURL 当前对外访问的站点 origin（宿主按请求 Host / 代理头注入，尾不带 /），
	// 供插件拼完整公开链接；不是用户输入，仅宿主填写。
	BaseURL string `json:"baseUrl,omitempty"`
	// FeedStats 订阅统计（键 = feed id 字符串）：settings.section 动作声明 feeds:read 时宿主按注入的
	// 全量 feeds 逐条填条目数 / 星标数，供 RSSHub review detail 展示「源/目标各几条」（与主树合并弹框同口径）。
	FeedStats map[string]FeedStat `json:"feedStats,omitempty"`
}

// FeedStat 一个订阅的条目数与星标数（合并 review 展示用）。
type FeedStat struct {
	Entries int `json:"entries"`
	Starred int `json:"starred"`
}

// NavigateTarget 声明式动作回执里请求宿主跳转的目标（与沙箱 bridge `plugin:navigate`
// 同一套形状与语义）。只允许三类：切插件自己的视图 / 打开条目 / 打开宿主设置弹窗的插件标签页；
// 插件不能揣任意 URL 进宿主路由，其余键宿主一律丢弃。
//
// 三类目标由宿主按既有优先级分流（前端共享 navigate 工厂）；`Settings` 为 true 时打开
// 设置弹窗插件标签页。空目标（三个都没给）视同没带导航。
type NavigateTarget struct {
	// ViewID 插件自己注册的视图 id（宿主补 owner 前缀；不是本插件声明的视图会被丢弃）。
	ViewID string `json:"viewId,omitempty"`
	// EntryID 要打开的条目 id（字符串形态，与 bridge navigate 一致）。
	EntryID string `json:"entryId,omitempty"`
	// Settings 为 true 时打开宿主设置弹窗的插件标签页。
	Settings bool `json:"settings,omitempty"`
}

// Navigate 字段长度上限（字节）：视图 id / 条目 id 只是定位键，超长截断后仍按未知目标处理。
const navigateTargetMaxLen = 200

// truncateRunes 按字节上限安全截断：逐码点累加，下一个码点会超上限就停下，
// 绝不从中间切开一个多字节 UTF-8 字符（不会留下非法 UTF-8 尾字节）。
func truncateRunes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	var b []byte
	for _, r := range s {
		rb := string(r)
		if len(b)+len(rb) > maxBytes {
			break
		}
		b = append(b, rb...)
	}
	return string(b)
}

// NormalizeNavigateTarget 清洗导航目标：去空白、截长、丢弃空目标；三类都空 ⇒ nil。
// 未知字段本就不进结构体；`settings` 非 true 忽略。视图归属（是不是本插件声明的视图）
// 由宿主 service 再校一遍，这里只做形状与长度边界。
func NormalizeNavigateTarget(t NavigateTarget) *NavigateTarget {
	viewID := truncateRunes(strings.TrimSpace(t.ViewID), navigateTargetMaxLen)
	entryID := truncateRunes(strings.TrimSpace(t.EntryID), navigateTargetMaxLen)
	if viewID == "" && entryID == "" && !t.Settings {
		return nil
	}
	return &NavigateTarget{ViewID: viewID, EntryID: entryID, Settings: t.Settings}
}

// InvokeResult 界面直调的结果。Message/Level 给提示条，Refresh 让前端失效哪几块缓存，
// Files 是「插件产出了一个文件」（导出场景；56-30 的 Obsidian 导出是第一个用户）。
type InvokeResult struct {
	// Kind 结果渲染方式（见 ResultKinds）；空 = 旧动作，按 inline+Message 兜底（v2 §4.1）。
	Kind string `json:"kind,omitempty"`
	// Payload 对应 Kind 的结构化载荷（JSON 原样透传，结构见前端 ActionResponse 各分支）。
	Payload json.RawMessage `json:"payload,omitempty"`
	Message string          `json:"message,omitempty"`
	Level   string          `json:"level,omitempty"`
	Refresh []string        `json:"refresh,omitempty"`
	Files   []ExportFile    `json:"files,omitempty"`
	// ErrorCode 结构化错误码（Sip 风格，旧插件可留空保持原行为）：前端据此挑选恢复引导
	// （去设置 / 去授权 / 稍后重试）；未知 code 被忽略，仍按 Message 展示。
	ErrorCode string `json:"errorCode,omitempty"`
	// Navigate 可选的宿主跳转目标：声明式动作无需沙箱 iframe，凭回执请求宿主跳转；
	// 形状校验在宿主 service，执行在前端共享 navigate 工厂。旧插件不带此字段（零回归）。
	Navigate *NavigateTarget `json:"navigate,omitempty"`
}

// 动作结果的结构化错误码取值（ErrorCodes 名单；宿主前端按 code 挑选恢复引导文案）。
const (
	// ErrorCodeNotConfigured 插件缺少必要配置（如服务器地址 / Token）→ 引导去插件设置。
	ErrorCodeNotConfigured = "not_configured"
	// ErrorCodeAuthExpired 登录态 / 授权已过期 → 引导重新授权 / 登录。
	ErrorCodeAuthExpired = "auth_expired"
	// ErrorCodeRateLimited 触发上游限流 → 提示稍后重试。
	ErrorCodeRateLimited = "rate_limited"
	// ErrorCodeUpstreamError 上游服务错误 / 网络异常 → 提示可重试。
	ErrorCodeUpstreamError = "upstream_error"
)

// ErrorCodes 全部已知的动作结果错误码（排序）。
var ErrorCodes = []string{
	ErrorCodeAuthExpired,
	ErrorCodeNotConfigured,
	ErrorCodeRateLimited,
	ErrorCodeUpstreamError,
}

// ValidErrorCode 判断 code 是不是已知的错误码（空串不算错误码）。
func ValidErrorCode(code string) bool {
	for _, item := range ErrorCodes {
		if item == code {
			return true
		}
	}
	return false
}

// 结果渲染方式。8 个是既有的，data / modal 是 K0 · F1 新增。
const (
	ResultKindToast   = "toast"
	ResultKindInline  = "inline"
	ResultKindDialog  = "dialog"
	ResultKindQR      = "qr"
	ResultKindPreview = "preview"
	ResultKindReview  = "review"
	ResultKindHostOps = "hostOps"
	ResultKindFiles   = "files"
	// ResultKindData payload 是 DataPayload：宿主把它回填到发起这次调用的贡献数据里
	// （行内动作改了一行 → 列表里那一行就地更新，不必重查）。
	ResultKindData = "data"
	// ResultKindModal payload 是 ModalSpec：宿主打开模态框（容器与三态都由宿主负责）。
	ResultKindModal = "modal"
	// ResultKindPageModal payload 是 PageModalSpec {title,page,size?,context?}：宿主在顶层用插件模态框
	// 加载插件 ui 目录下的相对页面（沙箱 iframe），并把 context 经 host:init 注入页面。
	// 适用于右键菜单等触发器一点就卸载的场景（菜单卸载不影响全局模态框）。
	ResultKindPageModal = "pageModal"
	// ResultKindHostEffects payload 是 HostEffectsPayload：插件只**请求**宿主执行一串宿主效果
	// （如 theme.write），真正写宿主状态的是宿主执行器 —— 插件碰不到宿主的状态。
	ResultKindHostEffects = "hostEffects"
	// ResultKindFormModal payload 是 FormSpec：宿主在顶层模态框用原生控件渲染动态表单，
	// 提交后把字段值合并隐藏 params 再调 Submit.Action；成功结果继续交给宿主展示。
	ResultKindFormModal = "formModal"
	// ResultKindLinkResult payload 是 LinkResultSpec：宿主在顶层模态框渲染多条 label+URL，
	// 内置复制与安全打开（只认 http/https）。
	ResultKindLinkResult = "linkResult"
	// ResultKindPanel payload 是 PanelSpec：宿主在插件设置卡片内嵌渲染表单/列表与行内动作。
	ResultKindPanel = "panel"
)

// ResultKinds 宿主认识的结果种类（排序）。
var ResultKinds = []string{
	ResultKindData, ResultKindDialog, ResultKindFiles, ResultKindFormModal, ResultKindHostEffects, ResultKindHostOps,
	ResultKindInline, ResultKindLinkResult, ResultKindModal, ResultKindPageModal, ResultKindPanel, ResultKindPreview,
	ResultKindQR, ResultKindReview, ResultKindToast,
}

// IsResultKind 该 kind 在不在 ResultKinds 名单里。
//
// 目前只有测试在用：宿主运行时**不**按这张名单拒插件的结果（不认识的 kind 由前端当 unknown
// 处理、只给提示），所以它是「名单自洽」检查，不是运行时闸门。要不要接成运行时校验留给后续
// 拍板 —— 那会改变存量插件的行为。
func IsResultKind(kind string) bool {
	for _, item := range ResultKinds {
		if item == kind {
			return true
		}
	}
	return false
}

// HostEffectsPayload 结果 kind hostEffects 的载荷：插件请求宿主执行的一串效果。
//
// 效果词（Effect）与入参（Input）都由宿主定义：宿主不认识的效果词不执行、只提示，
// 插件不能靠这个口子写宿主状态，只能「请求」。
type HostEffectsPayload struct {
	Effects []HostEffect `json:"effects"`
}

// HostEffect 一个请求宿主执行的效果：Effect 是宿主设施词，Input 是该效果的入参（原样透传）。
type HostEffect struct {
	Effect string          `json:"effect"`
	Input  json.RawMessage `json:"input,omitempty"`
}

// ExportFile 插件导出的一份文件。内容由插件生成，宿主只负责命名与落盘/下载；
// Filename 允许带子目录（如 "krss/2026-10-27 一只猫.md"），宿主按目录建。
type ExportFile struct {
	Filename string `json:"filename"`
	Content  string `json:"content"`
	MIME     string `json:"mime,omitempty"`
}

// UnmarshalJSON 让 selection 里的 id 同时接受 JSON 字符串与数字。
// 前端 id 是 int64 的字符串形式（19 位）——走 number 会丢精度
// （实测 2114685590489272320 变成 ...300，插件就会去操作错条目），
// 所以宿主一律发字符串；手写 curl / 第三方插件发数字也认。
func (s *Selection) UnmarshalJSON(data []byte) error {
	var raw struct {
		EntryIDs  []json.RawMessage `json:"entryIds"`
		FeedIDs   []json.RawMessage `json:"feedIds"`
		FilterID  json.RawMessage   `json:"filterId"`
		FolderID  json.RawMessage   `json:"folderId"`
		ViewID    json.RawMessage   `json:"viewId"`
		TextRange *TextRange        `json:"textRange"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	entryIDs, err := parseIDList(raw.EntryIDs)
	if err != nil {
		return err
	}
	feedIDs, err := parseIDList(raw.FeedIDs)
	if err != nil {
		return err
	}
	filterID, err := parseIDPtr(raw.FilterID)
	if err != nil {
		return err
	}
	folderID, err := parseIDPtr(raw.FolderID)
	if err != nil {
		return err
	}
	viewID, err := parseIDPtr(raw.ViewID)
	if err != nil {
		return err
	}
	*s = Selection{
		EntryIDs:  entryIDs,
		FeedIDs:   feedIDs,
		FilterID:  filterID,
		FolderID:  folderID,
		ViewID:    viewID,
		TextRange: raw.TextRange,
	}
	return nil
}

func parseIDList(items []json.RawMessage) ([]int64, error) {
	if len(items) == 0 {
		return nil, nil
	}
	out := make([]int64, 0, len(items))
	for _, item := range items {
		id, err := parseID(item)
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

func parseIDPtr(item json.RawMessage) (*int64, error) {
	text := strings.TrimSpace(string(item))
	if text == "" || text == "null" {
		return nil, nil
	}
	id, err := parseID(item)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

func parseID(item json.RawMessage) (int64, error) {
	text := strings.Trim(strings.TrimSpace(string(item)), `"`)
	if text == "" {
		return 0, nil
	}
	return strconv.ParseInt(text, 10, 64)
}

// SchemaConfirm settings.schema 动作的执行前确认（AlertDialog）。P0 冻结最小组件（v2 §3.2）。
type SchemaConfirm struct {
	Title  string `json:"title,omitempty"`
	Body   string `json:"body,omitempty"`
	Danger bool   `json:"danger,omitempty"`
}

// SchemaAction settings.schema.groups[].actions[] 的作者态声明（v2 §3.1/§3.4）。
//
// P0 只冻结归一所需字段；Fields 复用 legacy Field（Type 是通用字符串，可承载 password / switch /
// credential 等新枚举值），完整渲染属性由 P1 的 SettingsSchemaForm 以 schema 原文消费，不依赖这里。
type SchemaAction struct {
	ID          string         `json:"id"`
	Label       string         `json:"label,omitempty"`
	Icon        string         `json:"icon,omitempty"`
	Style       string         `json:"style,omitempty"`
	Result      string         `json:"result,omitempty"`
	Confirm     *SchemaConfirm `json:"confirm,omitempty"`
	Fields      []Field        `json:"fields,omitempty"`
	Permissions []string       `json:"permissions,omitempty"`
	// PollAction 仅当 Result=="qr" 时使用：扫码动作（如 login.start）返回 qr 后，宿主按它轮询
	// 这个插件动作（如 login.poll）拿登录状态。它会额外编译出一条隐藏的 settings.section 贡献，
	// 只用于 invoke 门——因为 login.poll 通常不写进 groups[].actions[]，否则 plugin_service.Invoke
	// 的 findContribution 命中不到、报 ErrPluginSurfaceUndeclared。前端只遍历 schema.actions，不会渲染它。
	PollAction string `json:"pollAction,omitempty"`
	// LoginSite 标注该扫码动作登录的站点凭证 key（契约 v2 §4.4 登录动作）。
	// 与 Meta.CredentialSites、存储键 `site.<site>.<field>` 同口径；宿主收藏页 / 来源管理
	// 据此把「扫码登录」入口挂到对应站点卡片，宿主不认识具体站点。仅对 Result == ResultKindQR
	// 的动作有意义；留空 = 宿主无法按站点归类，不进登录动作发现清单。
	LoginSite string `json:"loginSite,omitempty"`
	// ClearsCredential 是一个站点名（如 "bilibili"）：该动作执行成功后，宿主清空该站点的凭证——
	// 对本 schema 里 `type:"credential" && site==该值` 的字段写入空串，后端 SiteCredentialService.Set
	// 遇空串会 Delete。用于「清除 Cookie」这类动作，避免只弹个 toast 而凭证还在。
	ClearsCredential string `json:"clearsCredential,omitempty"`
}

// IsLoginAction 判断一个 schema 动作是否为「站点扫码登录动作」。
//
// 口径（契约 v2 §4.4 登录动作）：`result == "qr"` 且声明了 `loginSite`（登录站点凭证 key）。
// 宿主的收藏页 / 来源管理只按这一类动作发现并挂「扫码登录」入口；宿主不认识具体站点，
// 也不替插件猜站点。`loginSite` 与 Meta.CredentialSites、存储键 `site.<site>.<field>` 同口径。
func (a SchemaAction) IsLoginAction() bool {
	return a.Result == ResultKindQR && strings.TrimSpace(a.LoginSite) != ""
}

// SchemaGroup settings.schema.groups[] 的作者态分组（v2 §3.2）。
//
// P1 补全渲染属性：Title / Description / Layout 决定这一组怎么摆放，Fields 是组内设置字段；
// 归一（SchemaActionsToContributions）仍只读 ID + Actions，其余字段纯透传给前端。
type SchemaGroup struct {
	ID          string         `json:"id"`
	Title       string         `json:"title,omitempty"`
	Description string         `json:"description,omitempty"`
	Layout      string         `json:"layout,omitempty"`
	Fields      []SchemaField  `json:"fields,omitempty"`
	Actions     []SchemaAction `json:"actions,omitempty"`
}

// SchemaActionsToContributions 把 settings.schema 的 groups[].actions[] 编译归一成
// settings.section 的 Contribution 集合（v2 §3.4）。这是「作者态声明 → 可 invoke 的挂点」的关键一步：
// schema 动作本身没有 surface，原样下发会找不到 Contribution（plugin_service.Invoke 报
// ErrPluginSurfaceUndeclared），归一后才能被 findContribution 命中并施加 RequirePermissions。
//
// 归一规则：
//   - Surface 固定 settings.section；
//   - Plugin = pluginID；ID = "settings." + group.id + "." + action.id；Action = action.id；
//   - Selection 固定 none（settings 动作没有选中态）；
//   - RequirePermissions = action.permissions（动作级要求，不是插件级 Permissions）；
//   - Label / Icon / Fields / Confirm 透传。
//
// action.id 在插件内必须全局唯一：findContribution 只按 Surface+Action 匹配、不比对 Contribution.ID，
// 同 surface 下同名 action 会错配；因此这里对重复 action.id 只保留第一条，空 id 直接丢弃。
func SchemaActionsToContributions(pluginID string, groups []SchemaGroup) []Contribution {
	out := make([]Contribution, 0)
	seen := make(map[string]bool)
	for _, group := range groups {
		for _, action := range group.Actions {
			if action.ID == "" || seen[action.ID] {
				continue
			}
			seen[action.ID] = true
			contribution := Contribution{
				Plugin:             pluginID,
				ID:                 "settings." + group.ID + "." + action.ID,
				Surface:            SurfaceSettingsSection,
				Action:             action.ID,
				Label:              action.Label,
				Icon:               action.Icon,
				Fields:             action.Fields,
				Selection:          SelectionNone,
				RequirePermissions: normalizeRequirePermissions(action.Permissions),
			}
			if action.Confirm != nil {
				contribution.Confirm = action.Confirm.Title
			}
			out = append(out, contribution)
			// 扫码动作的轮询动作也要一条（隐藏的）settings.section 贡献：login.poll 一般不在
			// groups[].actions[] 里，没有这条贡献 findContribution 就命中不到、Invoke 报
			// ErrPluginSurfaceUndeclared。它只做 invoke 门（Label 空、前端不渲染），权限沿用父
			// qr action 的动作级权限。action id 全局唯一，已出现过就不再重复生成。
			if action.PollAction != "" && !seen[action.PollAction] {
				seen[action.PollAction] = true
				out = append(out, Contribution{
					Plugin:             pluginID,
					ID:                 "settings." + group.ID + "." + action.PollAction,
					Surface:            SurfaceSettingsSection,
					Action:             action.PollAction,
					Selection:          SelectionNone,
					RequirePermissions: normalizeRequirePermissions(action.Permissions),
				})
			}
		}
	}
	return out
}

// normalizeRequirePermissions 去空白、去重并保持声明顺序；空结果返回 nil（不写进 JSON）。
func normalizeRequirePermissions(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		perm := strings.TrimSpace(item)
		if perm == "" || seen[perm] {
			continue
		}
		seen[perm] = true
		out = append(out, perm)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
