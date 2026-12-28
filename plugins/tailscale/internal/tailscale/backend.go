package tailscale

import (
	"context"
	"net"
)

// Logf 插件日志回调（与 tsnet UserLogf 同形态）。
type Logf func(format string, args ...any)

// UpInfo 节点上线后对外暴露的信息。
type UpInfo struct {
	DNSName     string   // 节点 FQDN（已去尾点）
	CertDomains []string // 可签发 HTTPS 证书的域名
}

// Backend 把 tsnet 交互抽象成接口：生产实现包 tsnet，单测用 fake 驱动状态机，
// 不依赖真实 Tailscale 账号与外网。
type Backend interface {
	// Start 初始化并连接控制面；loginLink 回调用于上报浏览器登录链接。
	Start(ctx context.Context, cfg Config, logf Logf, loginLink func(url string)) error
	// Up 等待节点上线；返回节点 DNS 名与证书域名。
	Up(ctx context.Context) (*UpInfo, error)
	// WarmCertificate 预热 HTTPS 证书：Up 之后、宣布 running 之前触发签发/取缓存，
	// 避免首个访客触发 ACME 等待 30–60 秒。
	WarmCertificate(ctx context.Context, dnsName string) error
	// ListenTLS 仅在 Tailnet 内监听 TLS。
	ListenTLS(ctx context.Context) (net.Listener, error)
	// ListenFunnel 公网 Funnel 监听（默认同时在 Tailnet 与 Funnel 监听）。
	ListenFunnel(ctx context.Context) (net.Listener, error)
	// ListenHTTP 在 Tailnet 内网监听 :80，仅用于 http→https 跳转（不开 Funnel）。
	ListenHTTP(ctx context.Context) (net.Listener, error)
	// Close 停止后端，释放节点状态与监听器。
	Close() error
}
