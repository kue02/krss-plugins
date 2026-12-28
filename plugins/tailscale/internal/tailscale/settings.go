package tailscale

import "strings"

// 访问模式取值。
const (
	ModeTailnet = "tailnet" // 仅 Tailnet 内访问（HTTPS）
	ModeFunnel  = "funnel"  // 公网 Funnel 访问（同时在 Tailnet 监听）
)

// defaultHostname 机器名留空时的默认值。
const defaultHostname = "krss"

// MaskedValue 前端回填的密码掩码（与宿主 PluginMaskedValue 一致）；读到它视为未修改。
const MaskedValue = "••••••••"

// Config 插件运行配置（从 settings.json 读取）。
type Config struct {
	Mode     string // tailnet | funnel
	AuthKey  string // 首次登录用，可空；已有节点状态时可走浏览器登录链接
	Hostname string // Tailscale 机器名，默认 krss
}

// NormalizeConfig 归一化设置值：模式非法回落 tailnet，机器名留空取默认，掩码视为未填写。
func NormalizeConfig(mode, authKey, hostname string) Config {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != ModeFunnel {
		mode = ModeTailnet
	}
	hostname = strings.TrimSpace(hostname)
	if hostname == "" {
		hostname = defaultHostname
	}
	authKey = strings.TrimSpace(authKey)
	if authKey == MaskedValue {
		authKey = ""
	}
	return Config{Mode: mode, AuthKey: authKey, Hostname: hostname}
}

// Fingerprint 配置指纹：值变化才触发后端重启。
func (c Config) Fingerprint() string {
	return c.Mode + "\x00" + c.AuthKey + "\x00" + c.Hostname
}
