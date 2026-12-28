package tailscale

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"tailscale.com/tsnet"
)

// loginURLRe 从 tsnet 用户日志里解析 Tailscale 登录链接（login.tailscale.com/a/...）。
// 不同版本日志文案不同，按 URL 形态匹配，避免版本耦合。
var loginURLRe = regexp.MustCompile(`https://login\.tailscale\.com/a/[A-Za-z0-9_-]+`)

// tsnetBackend 生产后端：包一层官方嵌入库 tailscale.com/tsnet（用户态 netstack，
// 无需 TUN / root，不监听真实网卡）。
type tsnetBackend struct {
	server *tsnet.Server
}

// NewTSnetBackend 构造 tsnet 后端；状态目录固定在 <pluginDir>/tsnet，登录一次后持久化。
func NewTSnetBackend(pluginDir string, cfg Config) (Backend, error) {
	stateDir := filepath.Join(pluginDir, "tsnet")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return nil, err
	}
	b := &tsnetBackend{server: &tsnet.Server{
		Dir:      stateDir,
		Hostname: cfg.Hostname,
		AuthKey:  cfg.AuthKey,
	}}
	return b, nil
}

func (b *tsnetBackend) Start(ctx context.Context, cfg Config, logf Logf, loginLink func(string)) error {
	b.server.UserLogf = func(format string, args ...any) {
		if logf != nil {
			logf(format, args...)
		}
		line := fmt.Sprintf(format, args...)
		if u := loginURLRe.FindString(line); u != "" {
			loginLink(u)
		}
	}
	b.server.Logf = func(format string, args ...any) {
		if logf != nil {
			logf(format, args...)
		}
	}
	return b.server.Start()
}

func (b *tsnetBackend) Up(ctx context.Context) (*UpInfo, error) {
	st, err := b.server.Up(ctx)
	if err != nil {
		return nil, err
	}
	info := &UpInfo{CertDomains: st.CertDomains}
	if st.Self != nil {
		info.DNSName = strings.TrimSuffix(st.Self.DNSName, ".")
	}
	return info, nil
}

func (b *tsnetBackend) ListenTLS(_ context.Context) (net.Listener, error) {
	return b.server.ListenTLS("tcp", ":443")
}

func (b *tsnetBackend) ListenFunnel(_ context.Context) (net.Listener, error) {
	return b.server.ListenFunnel("tcp", ":443")
}

func (b *tsnetBackend) Close() error {
	return b.server.Close()
}
