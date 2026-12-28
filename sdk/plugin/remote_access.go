package plugin

import (
	"context"
	"net/http"
)

// PermissionRemoteAccess 提供远程访问：把本机 Krss 通过隧道 / 组网开放出去（Cloudflare、Tailscale 等）。
//
// 它是宿主「远程访问」设施的能力词：声明它的外部插件在 macOS 沙箱里额外放行 loopback 出站与
// 网络入站/绑定，且宿主包装进程跳过 CPU / 地址空间两项 rlimit（长驻隧道进程会被累计 CPU 杀死、
// 嵌入 cloudflared / tsnet 的大二进制虚拟内存也不够）。授权门禁与其它能力词一致：声明 ≠ 授权，
// 未授权时不调用、不生效。
const PermissionRemoteAccess = "remote.access"

// 远程访问状态取值（RemoteAccessStatus.State）。宿主/前端按这一份枚举展示。
const (
	// RemoteAccessStateUnconfigured 尚未配置（缺 token / 没建隧道等）。
	RemoteAccessStateUnconfigured = "unconfigured"
	// RemoteAccessStateStarting 正在启动 / 连接中。
	RemoteAccessStateStarting = "starting"
	// RemoteAccessStateNeedsLogin 等待用户在浏览器完成登录（Tailscale 登录链接）。
	RemoteAccessStateNeedsLogin = "needs_login"
	// RemoteAccessStateRunning 隧道已运行，Endpoints 给出访问地址。
	RemoteAccessStateRunning = "running"
	// RemoteAccessStateError 出错（Message 给人话原因与可操作提示）。
	RemoteAccessStateError = "error"
	// RemoteAccessStateStopped 已停用 / 已主动关闭。
	RemoteAccessStateStopped = "stopped"
)

// 远程访问地址类型（RemoteAccessEndpoint.Kind）。
const (
	RemoteAccessKindPublic  = "public"  // 公网可访问（Cloudflare 隧道 / Tailscale Funnel）
	RemoteAccessKindTailnet = "tailnet" // 仅 Tailnet 内可访问
	RemoteAccessKindLogin   = "login"   // 登录引导链接（不是 Krss 访问地址）
)

// RemoteAccessEndpoint 一条对外访问地址（或登录引导链接）。
type RemoteAccessEndpoint struct {
	Label string `json:"label"`          // 界面展示名，如「临时隧道」「自有域名」「Tailnet」
	URL   string `json:"url"`            // 地址（http(s) URL）
	Kind  string `json:"kind,omitempty"` // public | tailnet | login
}

// RemoteAccessStatus 插件上报的远程访问状态（GET /remote-access 的响应体）。
//
// 敏感信息红线：Message / Endpoints 会下发到前端，**不许**包含 token / authKey 等凭据。
type RemoteAccessStatus struct {
	State     string                 `json:"state"`               // 见 RemoteAccessState* 枚举
	Message   string                 `json:"message,omitempty"`   // 人话状态说明 / 可操作提示
	Endpoints []RemoteAccessEndpoint `json:"endpoints,omitempty"` // 可访问地址（running 时给）
}

// RemoteAccessProvider 可选接口：插件实现它即向宿主上报远程访问状态。
//
// 外部插件轨：SDK 新增 GET /remote-access，把实现转发过来；/meta.capabilities 带 "remote-access"。
// 内置插件轨：宿主直接类型断言。实现方必须并发安全且快速返回（宿主单次调用 1–2s 超时），
// 不要在这里做阻塞网络等待 —— 后台状态机维护当前状态，这里只读快照。
type RemoteAccessProvider interface {
	RemoteAccess(ctx context.Context) RemoteAccessStatus
}

// RemoteAccessPath 远程访问状态路由（服务端 handler 与客户端适配器共用）。
func RemoteAccessPath() string { return RouteRemoteAccess }

// RemoteAccess 宿主侧适配器实现 RemoteAccessProvider：向插件进程 GET /remote-access。
//
// 插件没在 /meta 自报 remote-access 能力时直接返回 error 状态（不发 RPC）；RPC 失败也只
// 降级为 error 状态，不 panic、不阻塞其它插件。
func (p *remotePlugin) RemoteAccess(ctx context.Context) RemoteAccessStatus {
	if !p.hasCapability("remote-access") {
		return RemoteAccessStatus{State: RemoteAccessStateError, Message: "插件未实现远程访问能力"}
	}
	return p.client.RemoteAccess(ctx)
}

// RemoteAccess 向插件进程查一次远程访问状态（15s 通用超时兜底；宿主调用方另设更短超时）。
func (c *RemoteClient) RemoteAccess(ctx context.Context) RemoteAccessStatus {
	var st RemoteAccessStatus
	if err := c.do(ctx, http.MethodGet, RouteRemoteAccess, nil, &st); err != nil {
		return RemoteAccessStatus{State: RemoteAccessStateError, Message: err.Error()}
	}
	if st.State == "" {
		st.State = RemoteAccessStateError
		if st.Message == "" {
			st.Message = "插件返回了空的远程访问状态"
		}
	}
	return st
}