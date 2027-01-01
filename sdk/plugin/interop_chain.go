package plugin

import "context"

// InteropChain 插件间互调链状态：跨宿主 ↔ 插件进程的 HTTP / socket 跳传递，
// 让深度上限与成环检测在整条链上累积，而不是每跳重新归零。
//
// 协议字段对旧 SDK 向后兼容：旧插件不带 chain，宿主按零值（单跳）处理。
type InteropChain struct {
	// Depth 已走过的跳数（宿主直接派发插件不算入链）。
	Depth int `json:"depth,omitempty"`
	// Seen 链路上已经出现过的插件 id（含调用方与目标），成环检测用。
	Seen []string `json:"seen,omitempty"`
}

// Empty 链状态是否为零值（无上游链）。
func (c InteropChain) Empty() bool {
	return c.Depth <= 0 && len(c.Seen) == 0
}

type interopChainContextKey struct{}

// InteropChainIntoContext 把链状态挂进 ctx，供后续跳的派发 / 互调读取。
func InteropChainIntoContext(ctx context.Context, chain InteropChain) context.Context {
	return context.WithValue(ctx, interopChainContextKey{}, chain)
}

// InteropChainFromContext 读出 ctx 里的链状态；没有时返回零值。
func InteropChainFromContext(ctx context.Context) InteropChain {
	if chain, ok := ctx.Value(interopChainContextKey{}).(InteropChain); ok {
		return chain
	}
	return InteropChain{}
}
