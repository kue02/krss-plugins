// Package cf Cloudflare Tunnel 插件核心：设置解析、隧道 runner 抽象、后台状态机。
//
// 外部依赖 cloudflared 官方 Go 模块嵌入本进程（插件沙箱 deny process-fork，不能派生子进程）；
// Runner 接口把 cloudflared 调用抽象掉，单测用 fake runner 驱动状态机，不依赖外网。
package cf

import (
	"context"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

// Mode 隧道模式。
type Mode string

const (
	// ModeQuick 临时隧道（trycloudflare.com）：无需账号，每次地址随机变化。
	ModeQuick Mode = "quick"
	// ModeToken 自有域名：Cloudflare Zero Trust 建好的命名隧道，粘 Tunnel token。
	ModeToken Mode = "token"
)

// Config 一次隧道连接的配置（全部来自插件设置，token 属敏感信息，不进日志 / 状态）。
type Config struct {
	Mode  Mode
	Token string
	URL   string // token 模式下对外展示用的访问地址（如 https://krss.example.com）
}

// Equals 两份配置是否一致（一致就不重启隧道）。
func (c Config) Equals(other Config) bool {
	return c.Mode == other.Mode && c.Token == other.Token && c.URL == other.URL
}

// Configured 该配置是否足以启动隧道：token 模式必须填 token。
func (c Config) Configured() bool {
	return c.Mode != ModeToken || strings.TrimSpace(c.Token) != ""
}

// ReadConfig 从插件设置存储读配置；store 为空时返回 quick 模式的零值配置。
func ReadConfig(ctx context.Context, store plugin.SettingsStore) Config {
	s := plugin.Settings{PluginID: "cloudflare-tunnel", Store: store}
	mode := strings.TrimSpace(s.Get(ctx, "mode"))
	if mode != string(ModeToken) {
		mode = string(ModeQuick)
	}
	return Config{
		Mode:  Mode(mode),
		Token: s.Get(ctx, "token"),
		URL:   s.Get(ctx, "url"),
	}
}
