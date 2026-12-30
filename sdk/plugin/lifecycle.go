package plugin

import "context"

// 插件生命周期钩子（宿主 → 插件）。
//
// 模型与事件 / 流水线同一套纪律：
//   - 插件实现可选接口 LifecycleHandler 即生效，不实现则宿主视为 no-op（无需改代码兼容）；
//   - 宿主在 install / upgrade / enable / disable / uninstall 时投递一次，带超时与错误隔离；
//   - 钩子出错只记日志，不阻断启停 / 卸载（宿主状态优先保持一致）。
//
// 触发时机（宿主口径）：
//   - install  首次启用（Krss 不会在用户启用并授权之前运行插件代码，所以「首次启用」= 安装后的首次运行）
//   - upgrade  版本变化后启用，或更新后仍保持启用（FromVersion 为上次记录的版本，ToVersion 为当前版本）
//   - enable   同版本再次启用
//   - disable  停用前（仅派发瞬间处于启用态时）
//   - uninstall 卸载前（仅插件进程在跑时；停用态卸载不拉起来跑钩子）

// 生命周期事件名。
const (
	LifecycleEventInstall   = "install"
	LifecycleEventUpgrade   = "upgrade"
	LifecycleEventEnable    = "enable"
	LifecycleEventDisable   = "disable"
	LifecycleEventUninstall = "uninstall"
)

// AllLifecycleEvents 全部生命周期事件（契约测试 / 文档枚举用）。
var AllLifecycleEvents = []string{
	LifecycleEventInstall,
	LifecycleEventUpgrade,
	LifecycleEventEnable,
	LifecycleEventDisable,
	LifecycleEventUninstall,
}

// LifecycleEvent 一次生命周期投递。
type LifecycleEvent struct {
	// Event 事件名（LifecycleEventInstall / Upgrade / Enable / Disable / Uninstall）。
	Event string `json:"event"`
	// PluginID 目标插件（宿主注入；插件自己填不了别人的 id）。
	PluginID string `json:"pluginId,omitempty"`
	// FromVersion 升级前版本（仅 upgrade 带，其余为空）。
	FromVersion string `json:"fromVersion,omitempty"`
	// ToVersion 当前版本（upgrade / install / enable 带；disable / uninstall 也带当前版本便于清理判断）。
	ToVersion string `json:"toVersion,omitempty"`
}

// LifecycleHandler 可选接口：插件实现后，宿主在生命周期节点通知。
//
// 纪律：尊重 ctx.Done()（宿主对单个钩子有 5–10s 超时）；返回 error 时宿主记 warning 并继续，
// 不影响启停结果；不要在这里做不可中断的长任务（长任务请交给 TaskProvider）。
type LifecycleHandler interface {
	HandleLifecycle(ctx context.Context, ev LifecycleEvent) error
}
