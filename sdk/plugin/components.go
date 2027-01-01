package plugin

import (
	"fmt"
	"log/slog"
	"regexp"
	"strings"
)

// 组件库（K0 · F1 第 5 条）：宿主导出、插件按名选用，界面全部宿主渲染。
//
// 边界（§8.6 第 5 条）：**只导出主树真正用到的组件**，不搞第二套 UI 框架。
// 首批清单 = 现有 12 类字段（包成 `field` 节点，props.type 选类型）
// + search / list / list-item / image / skeleton / empty / alert / spinner / chip。
//
// 两条硬规矩：
//   - **不传 HTML**：组件树里任何字符串都当纯文本渲染；出现 HTML 形态 / innerHTML 类属性
//     一律在归一时判违规（ValidateComponentTree），不靠前端自觉。
//   - **图片不许直连外网**：`image.src` 只接受宿主相对路径（/api/plugins/…）或 data:image base64，
//     否则插件就能借浏览器发请求绕过宿主代抓的域名白名单。
//
// 每个组件的 props（宿主渲染，插件只给数据；文案属性都接受纯字符串或 {"$t":"key"}）：
//
//	field      {type, key, label, value?, placeholder?, help?, required?, options?, action?}   type ∈ FieldTypes
//	search     {key, placeholder?}
//	list       （无 props）children 只能是 list-item
//	list-item  {title, subtitle?, avatar?, badge?, badgeTone?}   avatar 同 image.src 的规矩；badgeTone ∈ neutral/info/success/warning/danger
//	image      {src, alt?}
//	skeleton   {rows?}        1–10，缺省 3
//	empty      {icon?, title?, description?}
//	alert      {tone?, title?, description?}   tone ∈ info/success/warning/danger
//	spinner    {label?}
//	chip       {text?, tone?}                  tone ∈ neutral/info/success/warning/danger

// 组件名。
const (
	ComponentField    = "field"     // 12 类字段（props.type）
	ComponentSearch   = "search"    // 搜索输入框（值收进 config[key]）
	ComponentList     = "list"      // 静态列表（children 必须是 list-item）
	ComponentListItem = "list-item" // 头像 + 标题 + 副标题 + 徽标（行内按钮由 query.actions 渲染，不在 props 里）
	ComponentImage    = "image"     // 图片
	ComponentSkeleton = "skeleton"  // 加载占位（rows 行）
	ComponentEmpty    = "empty"     // 空态（图标 + 标题 + 说明）
	ComponentAlert    = "alert"     // 提示条（info/success/warning/danger）
	ComponentSpinner  = "spinner"   // 转圈
	ComponentChip     = "chip"      // 徽标
)

// ComponentNames 全部组件名（排序；契约测试据此枚举）。
var ComponentNames = []string{
	ComponentAlert, ComponentChip, ComponentEmpty, ComponentField, ComponentImage,
	ComponentList, ComponentListItem, ComponentSearch, ComponentSkeleton, ComponentSpinner,
}

// IsComponent 该名字在不在组件库里。
func IsComponent(name string) bool {
	for _, item := range ComponentNames {
		if item == name {
			return true
		}
	}
	return false
}

// FieldTypes 现有 12 类字段（settings.schema 的 type 枚举）。`field` 节点的 props.type 必须在这里。
var FieldTypes = []string{
	"action", "credential", "divider", "label", "number", "password",
	"radio", "select", "switch", "text", "textarea", "url",
}

// IsFieldType 该类型是不是 12 类字段之一。
func IsFieldType(kind string) bool {
	for _, item := range FieldTypes {
		if item == kind {
			return true
		}
	}
	return false
}

// 组件树规模上限：模态框正文不是递归渲染引擎。
const (
	maxComponentDepth = 8
	maxComponentNodes = 200
)

// MaxComponentDepth / MaxComponentNodes 对外暴露的组件树上限（测试与文档引用；运行时清洗 / 严格校验共用同一组值）。
const (
	MaxComponentDepth = maxComponentDepth
	MaxComponentNodes = maxComponentNodes
)

// ComponentNode 声明式组件树的一个节点。
//
// Props 的语义由宿主定义（见各组件注释）；文案类值可以是字符串，也可以是 {"$t":"key"}。
type ComponentNode struct {
	Type     string          `json:"type"`
	Props    map[string]any  `json:"props,omitempty"`
	Children []ComponentNode `json:"children,omitempty"`
}

// 组件 props 里一律拒收的键：它们的存在就说明有人在传 HTML。
var forbiddenPropKeys = map[string]bool{
	"html": true, "innerhtml": true, "dangerouslysetinnerhtml": true,
	"__html": true, "srcdoc": true, "outerhtml": true,
}

var (
	// htmlLike 形如 <tag …> 的片段（纯文本里写 "a < b" 不会命中：< 后面必须紧跟字母或 /）。
	htmlLike = regexp.MustCompile(`(?i)<\s*/?\s*[a-z][^<>]*>`)
	// scriptScheme 任何形态的脚本协议。
	scriptScheme = regexp.MustCompile(`(?i)(javascript|vbscript)\s*:`)
	// dataHTML data: 文本类载荷（data:image/… 走 image 节点的专用规则）。
	dataHTML = regexp.MustCompile(`(?i)data\s*:\s*text/`)
	// imageDataURL image.src 允许的 data:image（不含 svg —— svg 当文档能跑脚本）。
	imageDataURL = regexp.MustCompile(`^data:image/(png|jpeg|jpg|gif|webp);base64,[A-Za-z0-9+/=\s]+$`)
)

// LooksLikeHTML 判断一段字符串是不是 HTML / 脚本形态（契约测试与归一都用它）。
func LooksLikeHTML(value string) bool {
	return htmlLike.MatchString(value) || scriptScheme.MatchString(value) || dataHTML.MatchString(value)
}

// ValidateComponentTree 校验一棵组件树：组件名在库里、字段类型在 12 类里、
// 子节点只出现在该出现的地方、不传 HTML、图片不直连外网、规模不超上限。
//
// 严格口径：契约测试（conformance）用它报错，让插件作者在开发期发现问题；
// 运行时归一化路径用 CleanComponentTree 清洗降级，两者不混用。
func ValidateComponentTree(nodes []ComponentNode) error {
	count := 0
	return validateNodes("body", nodes, 1, &count)
}

// CleanComponentTree 清洗降级版组件树：未知组件节点跳过、非法 props 节点丢弃、
// 超深度 / 超节点数截断，其余宿主可渲染的合法节点保留。不会因为组件树问题把整条
// area 贡献 / 整个 modal 丢弃；被丢掉的分支留一条 warn 日志便于排障。
func CleanComponentTree(nodes []ComponentNode) []ComponentNode {
	count := 0
	return cleanNodes("body", nodes, 1, &count)
}

func cleanNodes(path string, nodes []ComponentNode, depth int, count *int) []ComponentNode {
	if depth > maxComponentDepth {
		slog.Warn("plugin component tree truncated: depth exceeded",
			"module", "plugin", "resource", "component-tree", "maxDepth", maxComponentDepth)
		return nil
	}
	out := make([]ComponentNode, 0, len(nodes))
	for i, node := range nodes {
		if *count >= maxComponentNodes {
			slog.Warn("plugin component tree truncated: node limit exceeded",
				"module", "plugin", "resource", "component-tree", "maxNodes", maxComponentNodes)
			break
		}
		nodePath := fmt.Sprintf("%s[%d](%s)", path, i, node.Type)
		if !IsComponent(node.Type) {
			slog.Warn("plugin component node dropped: unknown component",
				"module", "plugin", "resource", "component-tree", "type", node.Type)
			continue
		}
		if err := validateNode(nodePath, node); err != nil {
			slog.Warn("plugin component node dropped: invalid props",
				"module", "plugin", "resource", "component-tree", "type", node.Type, "error", err)
			continue
		}
		*count++
		cleaned := node
		if len(node.Children) > 0 {
			if node.Type != ComponentList {
				slog.Warn("plugin component children dropped: only list can have children",
					"module", "plugin", "resource", "component-tree", "type", node.Type)
				cleaned.Children = nil
			} else {
				children := cleanNodes(nodePath, node.Children, depth+1, count)
				kept := make([]ComponentNode, 0, len(children))
				for _, child := range children {
					if child.Type != ComponentListItem {
						slog.Warn("plugin list child dropped: only list-item allowed",
							"module", "plugin", "resource", "component-tree", "type", child.Type)
						continue
					}
					kept = append(kept, child)
				}
				cleaned.Children = kept
			}
		}
		out = append(out, cleaned)
	}
	return out
}

func validateNodes(path string, nodes []ComponentNode, depth int, count *int) error {
	if depth > maxComponentDepth {
		return fmt.Errorf("%s: 组件树嵌套超过 %d 层", path, maxComponentDepth)
	}
	for i, node := range nodes {
		*count++
		if *count > maxComponentNodes {
			return fmt.Errorf("%s: 组件树超过 %d 个节点", path, maxComponentNodes)
		}
		nodePath := fmt.Sprintf("%s[%d](%s)", path, i, node.Type)
		if !IsComponent(node.Type) {
			return fmt.Errorf("%s: 未知组件 %q（组件库：%s）", nodePath, node.Type, strings.Join(ComponentNames, " / "))
		}
		if err := validateNode(nodePath, node); err != nil {
			return err
		}
		if len(node.Children) > 0 {
			if node.Type != ComponentList {
				return fmt.Errorf("%s: 只有 list 能带子节点", nodePath)
			}
			for _, child := range node.Children {
				if child.Type != ComponentListItem {
					return fmt.Errorf("%s: list 的子节点只能是 list-item（收到 %q）", nodePath, child.Type)
				}
			}
			if err := validateNodes(nodePath, node.Children, depth+1, count); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateNode(path string, node ComponentNode) error {
	for key, value := range node.Props {
		if forbiddenPropKeys[strings.ToLower(strings.TrimSpace(key))] {
			return fmt.Errorf("%s: 属性 %q 不允许（组件只渲染纯文本，不接受 HTML）", path, key)
		}
		if err := validatePropValue(path+"."+key, value); err != nil {
			return err
		}
	}
	switch node.Type {
	case ComponentField:
		kind, _ := node.Props["type"].(string)
		if !IsFieldType(kind) {
			return fmt.Errorf("%s: field 的 type 必须是 12 类字段之一（收到 %q）", path, kind)
		}
		if kind == "action" {
			action, _ := node.Props["action"].(string)
			if strings.TrimSpace(action) == "" {
				return fmt.Errorf("%s: action 字段必须带 action（要点哪个插件动作）", path)
			}
		}
		if key, ok := node.Props["key"].(string); !ok || strings.TrimSpace(key) == "" {
			if kind != "label" && kind != "divider" {
				return fmt.Errorf("%s: field 必须带 key", path)
			}
		}
	case ComponentSearch:
		if key, ok := node.Props["key"].(string); !ok || strings.TrimSpace(key) == "" {
			return fmt.Errorf("%s: search 必须带 key（输入值收进 config[key]）", path)
		}
	case ComponentListItem:
		if _, ok := node.Props["title"]; !ok {
			return fmt.Errorf("%s: list-item 必须带 title", path)
		}
		// 头像与 image.src 同一把尺：只接受宿主相对路径或 data:image base64，不许直连外网。
		if avatar, ok := node.Props["avatar"].(string); ok && strings.TrimSpace(avatar) != "" {
			if !strings.HasPrefix(avatar, "/api/plugins/") && !imageDataURL.MatchString(avatar) {
				return fmt.Errorf("%s: list-item.avatar 只接受宿主相对路径（/api/plugins/…）或 data:image base64，收到 %q", path, avatar)
			}
		}
		if tone, ok := node.Props["badgeTone"].(string); ok && !isAlertTone(tone) {
			return fmt.Errorf("%s: list-item.badgeTone 只能是 neutral/info/success/warning/danger（收到 %q）", path, tone)
		}
		if variant, ok := node.Props["variant"]; ok {
			text, isText := variant.(string)
			if !isText || (text != "" && text != "card") {
				return fmt.Errorf("%s: list-item.variant 只能是 card（收到 %v）", path, variant)
			}
		}
		if avatarText, ok := node.Props["avatarText"]; ok {
			if _, isBool := avatarText.(bool); !isBool {
				return fmt.Errorf("%s: list-item.avatarText 只能是布尔值（收到 %v）", path, avatarText)
			}
		}
	case ComponentImage:
		src, _ := node.Props["src"].(string)
		if strings.TrimSpace(src) == "" {
			return fmt.Errorf("%s: image 必须带 src", path)
		}
		if !strings.HasPrefix(src, "/api/plugins/") && !imageDataURL.MatchString(src) {
			return fmt.Errorf("%s: image.src 只接受宿主相对路径（/api/plugins/…）或 data:image base64，收到 %q", path, src)
		}
	case ComponentAlert:
		if tone, ok := node.Props["tone"].(string); ok && !isAlertTone(tone) {
			return fmt.Errorf("%s: alert.tone 只能是 info/success/warning/danger（收到 %q）", path, tone)
		}
	case ComponentChip:
		if tone, ok := node.Props["tone"].(string); ok && !isAlertTone(tone) {
			return fmt.Errorf("%s: chip.tone 只能是 neutral/info/success/warning/danger（收到 %q）", path, tone)
		}
	}
	return nil
}

func isAlertTone(tone string) bool {
	switch tone {
	case "", "neutral", "info", "success", "warning", "danger":
		return true
	default:
		return false
	}
}

// validatePropValue 递归查一个属性值：字符串不许是 HTML 形态；{"$t":"key"} 是合法的文案引用。
func validatePropValue(path string, value any) error {
	switch typed := value.(type) {
	case string:
		if LooksLikeHTML(typed) {
			return fmt.Errorf("%s: 不接受 HTML（组件只渲染纯文本）", path)
		}
	case map[string]any:
		if len(typed) == 1 {
			if key, ok := typed["$t"].(string); ok && strings.TrimSpace(key) != "" {
				return nil
			}
		}
		for key, item := range typed {
			if forbiddenPropKeys[strings.ToLower(strings.TrimSpace(key))] {
				return fmt.Errorf("%s: 属性 %q 不允许（组件只渲染纯文本，不接受 HTML）", path, key)
			}
			if err := validatePropValue(path+"."+key, item); err != nil {
				return err
			}
		}
	case []any:
		for i, item := range typed {
			if err := validatePropValue(fmt.Sprintf("%s[%d]", path, i), item); err != nil {
				return err
			}
		}
	}
	return nil
}
