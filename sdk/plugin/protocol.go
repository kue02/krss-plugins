package plugin

// ProtocolVersion 宿主 ↔ 外部插件进程之间的通信协议版本（Unix socket + JSON）。
//
// 插件通过 /meta 的 apiVersion 字段自报它编译时用的协议版本；宿主在注册时校验两者相等，
// 不相等（含旧 SDK 缺省 0）就拒绝加载并给出明确错误，避免「版本对不上却勉强跑」导致的
// 诡异故障。**只有破坏性改动才 +1**（新增可选字段不算）。
const ProtocolVersion = 1

// 路由表（K0 · F5「SDK 同源」）：插件进程侧（sdk/serve.go 注册路由）与宿主侧适配器
// （remote.go 发请求）共用这一份常量与路径构造函数 —— 两边不再各写一遍字符串，
// 改路由时只改这里一处，服务端与客户端不可能走偏。
const (
	RouteReady            = "/ready"
	RouteMeta             = "/meta"
	RouteSettings         = "/settings"
	RouteActions          = "/actions/"
	RouteEntryProcessors  = "/entry-processors/"
	RouteFetchClassifiers = "/fetch-classifiers/"
	RouteDecorate         = "/decorate"
	RouteFeedIcon         = "/feed-icon"
	// RouteFeedBadges 通用插件徽标：查询某条订阅命中的 manifest.badges 徽标 id 列表（SDK 0.1.9）。
	RouteFeedBadges         = "/feed-badges"
	RouteReadabilityMatch   = "/readability/match"
	RouteReadabilityExtract = "/readability/extract"
	RouteOriginalSiteMatch  = "/original-site/match"
	RouteOriginalSiteRender = "/original-site/render"
	RouteUI                 = "/ui/"
	// RouteCapabilities 能力注册表的通用派发入口（K0 · F3）：POST /capabilities/<key>。
	// 插件主动注册的能力（CapabilityProvider）都从这里走，宿主不认具体 key、只按 key 派发。
	RouteCapabilities = "/capabilities/"
	// RouteTasks 异步任务处理器入口（P4-3）：POST /tasks/<handler>，宿主 worker 后台调用。
	RouteTasks = "/tasks/"
	// RouteRemoteAccess 远程访问状态快照（remote.access）：GET /remote-access，插件返回 RemoteAccessStatus。
	RouteRemoteAccess = "/remote-access"
	// RoutePublic 匿名公开只读请求入口：POST /public（PublicHTTPRequest → PublicHTTPResponse）。
	RoutePublic = "/public"
	// RouteAPI 需鉴权的对外 API 请求入口：POST /api（APIHTTPRequest → APIHTTPResponse）。
	RouteAPI = "/api"
	// RouteEvents 宿主事件投递入口：POST /events，宿主把已订阅的事件推给插件进程。
	RouteEvents = "/events"
	// RouteLifecycle 生命周期钩子入口：POST /lifecycle，宿主在 install/upgrade/enable/disable/uninstall 时投递。
	RouteLifecycle = "/lifecycle"
)

// 动作路由的第三段（/actions/<actionId>/<mode>）。
const (
	ActionModeExecute = "execute"
	ActionModeTest    = "test"
	ActionModeInvoke  = "invoke"
)

// ActionPath 动作路由的具体路径（服务端 s.action 与客户端 executeAction/TestAction/invokeAction 共用）。
func ActionPath(actionID, mode string) string { return RouteActions + actionID + "/" + mode }

// EntryProcessorPath 阅读期处理器路由的具体路径。
func EntryProcessorPath(id string) string { return RouteEntryProcessors + id }

// FetchClassifierPath 失败归类器路由的具体路径。
func FetchClassifierPath(id string) string { return RouteFetchClassifiers + id }

// CapabilityPath 能力派发路由的具体路径。
func CapabilityPath(key string) string { return RouteCapabilities + key }

// TaskPath 异步任务处理器路由的具体路径。
func TaskPath(handlerID string) string { return RouteTasks + handlerID }

// UIAssetPath 插件界面资源路由的具体路径。
func UIAssetPath(subpath string) string { return RouteUI + subpath }

// ProtocolRoutes 服务端注册的路由模式（逐条对应 sdk/serve.go 的 routes()）。
// 契约测试用它核对「服务端注册的每条路由，宿主侧适配器都有对应的路径构造函数」。
var ProtocolRoutes = []string{
	RouteReady,
	RouteMeta,
	RouteSettings,
	RouteActions,
	RouteEntryProcessors,
	RouteFetchClassifiers,
	RouteDecorate,
	RouteFeedIcon,
	RouteFeedBadges,
	RouteReadabilityMatch,
	RouteReadabilityExtract,
	RouteOriginalSiteMatch,
	RouteOriginalSiteRender,
	RouteUI,
	RouteCapabilities,
	RouteTasks,
	RouteRemoteAccess,
	RoutePublic,
	RouteAPI,
	RouteEvents,
	RouteLifecycle,
}
