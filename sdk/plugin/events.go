package plugin

import (
	"context"
	"encoding/json"
	"time"

	"github.com/kue02/krss/sdk/model"
)

// 宿主事件订阅（entry.created / refresh.done / filter.matched）。
//
// 模型与流水线 / Provider 同一套纪律：
//   - 插件在 manifest（Meta.Events）声明订阅哪些事件；缺省不订阅，向后兼容；
//   - 宿主异步投递，单事件超时、panic 恢复、错误隔离，不阻塞主流程；
//   - 事件载荷只带公开安全字段，不含凭证 / 密钥；
//   - 外部插件经 socket 端点由宿主投递，内置插件直接调接口。

// 宿主事件名。
const (
	// EventEntryCreated 新条目入库（两条入库路径都会触发）。
	EventEntryCreated = "entry.created"
	// EventRefreshDone 一轮刷新结束（带统计摘要；失败也会明确记账）。
	EventRefreshDone = "refresh.done"
	// EventFilterMatched 过滤规则命中一条条目。
	EventFilterMatched = "filter.matched"
)

// AllEvents 全部已知宿主事件（注册表 / 契约测试枚举用）。
var AllEvents = []string{EventEntryCreated, EventRefreshDone, EventFilterMatched}

// ValidEvent 判断事件名是否已知。
func ValidEvent(name string) bool {
	for _, e := range AllEvents {
		if e == name {
			return true
		}
	}
	return false
}

// Event 一次宿主事件投递。
type Event struct {
	// Name 事件名（EventEntryCreated / EventRefreshDone / EventFilterMatched）。
	Name string `json:"name"`
	// PluginID 目标插件（宿主注入；插件自己填不了别人的 id）。
	PluginID string `json:"pluginId,omitempty"`
	// Payload 事件结构化载荷（按事件名解释；宿主不透明透传）。
	Payload json.RawMessage `json:"payload,omitempty"`
	// OccurredAt 事件发生时间（宿主注入，UTC）。
	OccurredAt time.Time `json:"occurredAt"`
}

// EventEntryCreatedPayload entry.created 载荷。
type EventEntryCreatedPayload struct {
	Feed  model.Feed  `json:"feed"`
	Entry model.Entry `json:"entry"`
}

// EventRefreshDonePayload refresh.done 载荷。
type EventRefreshDonePayload struct {
	// Total 本轮刷新的订阅数。
	Total int `json:"total"`
	// New 新增条目数。
	New int `json:"new"`
	// Updated 更新条目数。
	Updated int `json:"updated"`
	// Failed 失败订阅数。
	Failed int `json:"failed"`
	// OK 本轮是否整体成功（有失败订阅时为 false）。
	OK bool `json:"ok"`
}

// EventFilterMatchedPayload filter.matched 载荷。
type EventFilterMatchedPayload struct {
	Feed     model.Feed          `json:"feed"`
	Entry    model.Entry         `json:"entry"`
	FilterID int64               `json:"filterId"`
	Actions  model.FilterActions `json:"actions,omitempty"`
}

// EventHandler 事件处理器（内置轨实现；外部轨由 SDK 端点接 RPC）。
//
// 纪律与流水线阶段一致：出错由宿主隔离（记日志、跳过本次投递），不写库、不抛 panic；
// ctx 带超时与取消，阻塞操作必须尊重 ctx.Done()。
type EventHandler interface {
	// HandleEvent 处理一次事件；返回 error 时宿主记 warning 并跳过，不影响其他插件。
	HandleEvent(ctx context.Context, ev Event) error
}

// EventProvider 可选接口：插件声明自己订阅哪些事件。
//
// 内置插件在代码里实现；外部插件以 manifest Meta.Events 为准（宿主信任边界在磁盘），
// SDK 进程侧适配器把 meta.Events 报给宿主。
type EventProvider interface {
	SubscribedEvents() []string
}
