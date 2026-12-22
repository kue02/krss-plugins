// Package plugin 插件模块：本体（核心 = 阅读体验与管理）与「特化优化」之间的契约层。
//
// 形态（v1，已拍板）：进程内注册表 + 内置插件。每个内置插件在自己的包里 init() 自注册，
// main.go 用一条 blank import 登记；启停是 plugins 表一行。不提供 .so / 子进程运行时加载
// （项目无 CGO，且自用单实例看不到收益）——「怎么加一个插件」见 docs/plugins/README.md。
package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/kue02/krss/sdk/model"
)

// Meta 插件元信息（manifest 的 Go 形态）。
type Meta struct {
	ID          string `json:"id"`          // "bark" —— 全局唯一，规则引用它
	Name        string `json:"name"`        // "Bark 推送"
	Description string `json:"description"` // 一句话说明这个插件干什么
	Version     string `json:"version"`
	Builtin     bool   `json:"builtin"` // true = 随二进制分发（不可卸载，只能停用）
	// Transport 插件形态：builtin（编译进二进制）| http（外部进程，即装即用，55-7b）。
	// 空值在 registry 输出侧兜底成 "builtin"（老内置插件不改自己的 Meta）。
	Transport string `json:"transport,omitempty"`
	// DefaultEnabled 首次安装（表里没记录）时的启用位；nil = 默认启用（55-7a）。
	// 稳定能力（bark/rsshub）留 nil ⇒ 老实例升级后行为零变化；样板/实验插件设 false。
	DefaultEnabled *bool `json:"defaultEnabled,omitempty"`
	// Permissions 是插件向宿主申请的数据能力；只对**外部插件**生效。
	// 合法值：entries:read / entries:full / feeds:read / feeds:write / filters:read / data / export / network / ui:custom。
	Permissions []string `json:"permissions,omitempty"`
	// Network 插件出网策略（manifest 的 network 段）。nil / inherit = 跟随域名规则与全局设置。
	Network *NetworkConfig `json:"network,omitempty"`
	// CredentialSites 该插件使用哪些站点的「按站点共享凭证」（如 ["bilibili"]）。
	// 凭证存在 site.<site>.<field>，同站点跨插件共享；空 = 不读任何站点凭证。
	CredentialSites []string `json:"credentialSites,omitempty"`
	// Settings 插件声明的 settings.schema（v2 §3.2）。nil = 没走 schema，退回 legacy sections。
	// 宿主把这份作者态 schema 原样下发给前端 SettingsSchemaForm 通用渲染。
	Settings *SettingsSchema `json:"settings,omitempty"`
	// I18n 插件自带的多语言字典（K0 · F1）：lang（zh / en）→ key → 文案。
	// 界面贡献里用 {"$t":"key"} 引用；宿主把字典下发给前端，缺失键回落成 key 本身。
	// 中英必须同步（契约测试会查两边的键集合是否一致）。
	I18n map[string]map[string]string `json:"i18n,omitempty"`
	// Title 插件卡片标题的可选文本引用（审查 P2-10）：`{"$t":"key"}` 或普通字符串，
	// 前端按当前语言查 I18n 解析；缺省（nil）⇒ 回落 Name。
	// 与界面贡献一样以磁盘上的 plugin.json 为准，不信插件进程自报的 /meta。
	Title json.RawMessage `json:"title,omitempty"`
}

// NetworkConfig 插件 manifest 的网络策略。插件只能声明「怎么走」（模式），
// 不能指定具体节点 —— 节点仍由宿主设置页管理，避免插件把流量偷偷导去别处。
type NetworkConfig struct {
	// Proxy 取值：inherit（默认）| direct | proxy | smart。
	Proxy string `json:"proxy,omitempty"`
	// Hosts 插件代抓（network 权限）允许访问的主机后缀，如 "bilibili.com"。
	// 匹配规则：host 等于后缀，或以 "."+后缀 结尾（"bilibili.com" 覆盖 "api.bilibili.com"）。
	// 空 = 不允许代抓（请求直接报错），宿主不再按插件 id 内置任何白名单。
	Hosts []string `json:"hosts,omitempty"`
}

// 插件网络策略取值。
const (
	NetworkProxyInherit = "inherit"
	NetworkProxyDirect  = "direct"
	NetworkProxyProxy   = "proxy"
	NetworkProxySmart   = "smart"
)

// 权限词表常量。v2 新增 feeds:write：动作在 settings.schema 里声明 RequirePermissions 后，
// 宿主才允许该 settings 动作执行 feed 写（hostOps：feed.updateUrl / feed.merge）。
// 与 feeds:read 并列，不隐含 reads —— 写动作要显式声明。
const (
	PermissionEntriesRead = "entries:read"
	PermissionEntriesFull = "entries:full"
	PermissionFeedsRead   = "feeds:read"
	PermissionFeedsWrite  = "feeds:write"
	PermissionFiltersRead = "filters:read"
	PermissionExport      = "export"
)

// IsValidPermission 判断一个权限串是否在契约 v2 §3.4 的词表内。
//
// settings.schema 动作声明的 RequirePermissions 必须逐条通过这里（且 ⊆ 插件 Meta.Permissions），
// 否则该动作在归一时被丢弃、在 Invoke 时被拒绝——插件不能自造权限名绕过宿主的能力模型。
// data / network / ui:custom（以及内部的 settings）常量见 ui.go。
// theme.write（K0 · F3 的第一个「按宿主设施命名」的能力词）见 capability.go。
func IsValidPermission(perm string) bool {
	switch perm {
	case PermissionEntriesRead, PermissionEntriesFull,
		PermissionFeedsRead, PermissionFeedsWrite,
		PermissionFiltersRead, PermissionExport,
		PermissionData, PermissionNetwork, PermissionUICustom,
		PermissionThemeWrite:
		return true
	default:
		return false
	}
}

// PermissionWords 权限词表里的全部词（排序）。插件页、契约测试、宿主授权存储都用这一份，
// 词表只有这一个出处 —— 加词只在 IsValidPermission 里加一行。
func PermissionWords() []string {
	return []string{
		PermissionData,
		PermissionEntriesFull,
		PermissionEntriesRead,
		PermissionExport,
		PermissionFeedsRead,
		PermissionFeedsWrite,
		PermissionFiltersRead,
		PermissionNetwork,
		PermissionThemeWrite,
		PermissionUICustom,
	}
}

// NormalizeNetworkConfig 把 manifest 里写的 network 段归一化；未知值按 inherit 处理。
func NormalizeNetworkConfig(c *NetworkConfig) *NetworkConfig {
	if c == nil {
		return nil
	}
	hosts := NormalizeHosts(c.Hosts)
	mode := strings.ToLower(strings.TrimSpace(c.Proxy))
	switch mode {
	case NetworkProxyDirect, NetworkProxyProxy, NetworkProxySmart:
		return &NetworkConfig{Proxy: mode, Hosts: hosts}
	default:
		// Proxy 未声明/未知本身等价于 inherit；但 hosts 是独立声明，不能一起丢掉，
		// 否则插件「只声明可代抓主机」时会被静默当成不能代抓。
		if len(hosts) == 0 {
			return nil
		}
		return &NetworkConfig{Hosts: hosts}
	}
}

// NormalizeHosts 归一化代抓主机后缀：小写、去空格、去前导 "." / "*."，去空去重并保持顺序。
func NormalizeHosts(hosts []string) []string {
	if len(hosts) == 0 {
		return nil
	}
	out := make([]string, 0, len(hosts))
	seen := make(map[string]bool, len(hosts))
	for _, raw := range hosts {
		host := strings.ToLower(strings.TrimSpace(raw))
		host = strings.TrimPrefix(host, "*.")
		host = strings.TrimPrefix(host, ".")
		host = strings.TrimSuffix(host, ".")
		if host == "" || seen[host] {
			continue
		}
		seen[host] = true
		out = append(out, host)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// NetworkProxyMode 读插件声明的出网模式；未声明/未知一律 inherit。
func NetworkProxyMode(c *NetworkConfig) string {
	if c == nil {
		return NetworkProxyInherit
	}
	switch strings.ToLower(strings.TrimSpace(c.Proxy)) {
	case NetworkProxyDirect, NetworkProxyProxy, NetworkProxySmart:
		return strings.ToLower(strings.TrimSpace(c.Proxy))
	default:
		return NetworkProxyInherit
	}
}

// Transport 插件形态取值（Meta.Transport）。
const (
	TransportBuiltin = "builtin" // 编译进 krss 二进制：改代码才需重启
	TransportHTTP    = "http"    // 外部进程 + Unix socket：即装即用（55-7b）
)

// Field 插件声明的一个配置字段（设置段与规则动作共用；前端按 Type 动态渲染）。
type Field struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Type        string   `json:"type"` // "text" | "secret" | "select" | "bool"
	Required    bool     `json:"required"`
	Placeholder string   `json:"placeholder,omitempty"`
	Help        string   `json:"help,omitempty"`
	Options     []Option `json:"options,omitempty"`
}

type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// SettingsSection 插件往设置弹窗贡献的一段（标题 + 字段）。
type SettingsSection struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Description v2 §3.2 group.description 兼容字段；旧结构没有它 = 空串，JSON 省略。
	Description string  `json:"description,omitempty"`
	Fields      []Field `json:"fields"`
}

// Plugin 一个插件。四个扩展点都可以返回空 —— 声明什么能力就拿什么启用理由。
type Plugin interface {
	Meta() Meta
	// Actions 自动化（过滤规则）的动作扩展点；引擎按 (Meta.ID, Action.ID) dispatch。
	Actions() []Action
	// SettingsSections 设置弹窗「插件」页里渲染的段。
	SettingsSections() []SettingsSection
	// EntryProcessors 阅读期处理（对某类订阅源的特别优化；挂在条目详情读取路径）。
	EntryProcessors() []EntryProcessor
	// FetchClassifiers 抓取失败归类（返回空串 = 不认这次失败，交给下一家）。
	FetchClassifiers() []FetchClassifier
}

// ActionRequest 一次命中递给动作执行器的上下文（与 webhook 投递同源）。
type ActionRequest struct {
	Filter model.Filter
	Feed   model.Feed
	Entry  model.Entry
	// Config 规则里存的该动作配置（各插件在自己 Fields() 里声明形状）。
	Config map[string]string
}

// Action 自动化规则的动作扩展点（Bark 推送是第一个真实实现）。
type Action interface {
	ID() string
	Label() string
	Fields() []Field
	Execute(ctx context.Context, req ActionRequest) error
}

// 插件调用失败的两类原因（56-34）。区分它们是为了给界面回对的 HTTP 码：
//   - 联系不上插件（进程没起 / socket 连不上 / 超时 / 报文坏了）→ 502，重试或看日志；
//   - 插件回话但报了错（「先选中文字」「地址没填」）→ 4xx，用户改一下就能过。
var (
	// ErrTransport 宿主联系不上插件。
	ErrTransport = errors.New("plugin transport failed")
	// ErrPluginError 插件正常收到了请求、回了错误（不是网关故障）。
	ErrPluginError = errors.New("plugin returned an error")
)

// ActionTester 可选接口：动作能自己发一条测试（Bark 的「发送测试推送」搬过来）。
type ActionTester interface {
	Test(ctx context.Context) error
}

// EntryProcessor 阅读体验扩展点：对某类订阅源的特别优化落在这一层。
// Matches 决定要不要跑；Process 返回处理后的条目。出错由调用方兜底（返回原条目）。
//
// ctx 由宿主按「单个插件」注入超时（读路径不能被一个卡死的插件拖住），插件必须尊重取消：
// 阻塞等待 / 网络请求都要能随 ctx.Done() 返回，否则宿主仍会被同步调用卡住。
type EntryProcessor interface {
	ID() string
	Matches(feed model.Feed, entry model.Entry) bool
	Process(ctx context.Context, entry model.Entry) (model.Entry, error)
}

// FetchClassifier 抓取失败归类扩展点（RSSHub 错误页是第一个真实实现）。
type FetchClassifier interface {
	ID() string
	// Classify 把一次失败归成用户可读的原因；空串 = 不认，调用方按原样透传。
	Classify(ctx context.Context, feed model.Feed, statusCode int, bodyHead []byte, fetchErr error) string
}

// SettingsStore 插件设置存储的最小面（repository.SettingsRepository 天然满足它）。
type SettingsStore interface {
	Get(ctx context.Context, key string) (*model.Setting, error)
	Set(ctx context.Context, key, value string) error
	Delete(ctx context.Context, key string) error
}

// SettingsReceiver 由希望通过 plugin.Settings 读取自身设置的**外部**插件可选实现。
//
// 内置轨插件由宿主在装配期直接注入设置存储（repository.SettingsRepository），无需实现它；
// 外部轨插件进程内没有宿主 DB，实现该接口后 sdk.Serve 会把一个基于插件目录 settings.json
// 的 SettingsStore 注入进来，插件即可继续用 plugin.Settings{PluginID:…, Store:…}.Get(key)。
//
// 键的差异由 SDK 抹平：宿主的 /settings 对外部插件使用**裸键**（base_url），而 plugin.Settings
// 会拼成 plugin.<id>.base_url；SDK 注入的存储会在读/写/删时把 plugin.<id>. 前缀剥掉，
// 让同一段插件代码在内置轨与外部轨读到同一份设置。
type SettingsReceiver interface {
	ConfigureSettings(SettingsStore)
}

// Settings 插件侧设置助手：键统一加 plugin.<插件 id>. 前缀，插件不许碰别人的键。
type Settings struct {
	PluginID string
	Store    SettingsStore
}

func (s Settings) fullKey(key string) string {
	return "plugin." + s.PluginID + "." + key
}

// Get 读一个插件设置；没配过返回空串（不区分「没配」与「配了空」）。
func (s Settings) Get(ctx context.Context, key string) string {
	if s.Store == nil || strings.TrimSpace(key) == "" {
		return ""
	}
	setting, err := s.Store.Get(ctx, s.fullKey(key))
	if err != nil || setting == nil {
		return ""
	}
	return strings.TrimSpace(setting.Value)
}

func (s Settings) Set(ctx context.Context, key, value string) error {
	if s.Store == nil {
		return fmt.Errorf("plugin %s: settings store 未安装", s.PluginID)
	}
	return s.Store.Set(ctx, s.fullKey(key), value)
}

// SecretKeys 返回该插件设置里属凭证的完整键（导出设置时要排除；守门测试用它）。
// 约定：字段 Type=secret 的完整键 = plugin.<id>.<field key>。
func SecretKeys(meta Meta, fields []Field) []string {
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if f.Type == "secret" {
			out = append(out, "plugin."+meta.ID+"."+f.Key)
		}
	}
	return out
}

// Default 包级默认注册表（内置插件 init() 时往里注册；main.go 拿它接线）。
var Default = NewRegistry()

// MustRegister 向 Default 注册，失败即 panic（启动期硬失败）。
func MustRegister(p Plugin) {
	if err := Default.Register(p); err != nil {
		panic(err)
	}
}
