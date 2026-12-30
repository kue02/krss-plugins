// Package tailscale Tailscale 远程访问插件：用 tsnet 把本机 Krss 开放到 Tailnet 或公网 Funnel。
package tailscale

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

// Plugin 外部插件实现：plugin.Plugin 核心接口 + RemoteAccessProvider 状态上报 +
// SettingsReceiver 注入设置存储。
type Plugin struct {
	manager *Manager
	store   plugin.SettingsStore
}

// New 构造插件实例；manager 延迟到 ConfigureSettings（SDK 注入设置存储后）创建。
func New() *Plugin {
	return &Plugin{}
}

// 编译期断言：实现核心接口与远程访问 Provider。
var (
	_ plugin.Plugin                = (*Plugin)(nil)
	_ plugin.RemoteAccessProvider  = (*Plugin)(nil)
	_ plugin.SettingsReceiver      = (*Plugin)(nil)
)

func (p *Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:          "tailscale",
		Name:        "Tailscale",
		Description: "通过 Tailscale 内网或 Funnel 公网访问 Krss。",
		Version:     "0.0.2",
		Transport:   plugin.TransportHTTP,
		Permissions: []string{plugin.PermissionRemoteAccess},
		Settings:    settingsSchema(),
	}
}

func (p *Plugin) Actions() []plugin.Action                   { return nil }
func (p *Plugin) SettingsSections() []plugin.SettingsSection { return nil }
func (p *Plugin) EntryProcessors() []plugin.EntryProcessor   { return nil }
func (p *Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// ConfigureSettings SDK 注入设置存储；管理器随设置存储一起装配并起后台轮询。
func (p *Plugin) ConfigureSettings(store plugin.SettingsStore) {
	p.store = store
	if p.manager == nil {
		p.manager = NewManager("tailscale", store, nil, pluginDir(), upstreamAPI())
		go p.manager.Run(context.Background())
		return
	}
	p.manager.SetStore(store)
}

// RemoteAccess 上报当前远程访问状态快照（只读内存、并发安全）。
func (p *Plugin) RemoteAccess(ctx context.Context) plugin.RemoteAccessStatus {
	if p.manager == nil {
		return plugin.RemoteAccessStatus{State: plugin.RemoteAccessStateUnconfigured, Message: "插件尚未就绪。"}
	}
	return p.manager.RemoteAccess(ctx)
}

// pluginDir 插件工作目录：优先取 KRSS_PLUGIN_SOCKET 所在目录（与 settings.json 同目录），
// 回落当前工作目录。tsnet 状态目录放在插件目录内持久化。
func pluginDir() string {
	if sock := strings.TrimSpace(os.Getenv("KRSS_PLUGIN_SOCKET")); sock != "" {
		return filepath.Dir(sock)
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "."
}

// upstreamAPI 宿主注入的 Krss 本机 HTTP 基址（KRSS_PLUGIN_API）。
func upstreamAPI() string {
	return strings.TrimSpace(os.Getenv("KRSS_PLUGIN_API"))
}
