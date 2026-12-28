package tailscale

import (
	"strings"
)

// classifyError 把 tsnet / 控制面英文错误归一成中文可操作提示。
//
// 红线：message 会下发到前端，不许包含 authKey 等凭据；这里只做类别映射，
// 不把原始错误整体回吐给用户。
func classifyError(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.TrimSpace(err.Error())
	lower := strings.ToLower(msg)

	switch {
	case strings.Contains(lower, "magicdns") || strings.Contains(lower, "magic dns"):
		return "Tailscale 管理后台未开启 MagicDNS：打开管理后台 → DNS → 启用 MagicDNS 后重试。"

	case strings.Contains(lower, "https") && (strings.Contains(lower, "cert") || strings.Contains(lower, "enable")):
		return "Tailscale 管理后台未开启 HTTPS 证书：管理后台 → DNS → HTTPS Certificates 启用后重试。"

	case strings.Contains(lower, "node attribute") ||
		(strings.Contains(lower, "funnel") && strings.Contains(lower, "set")):
		return "Funnel 未开通：在 Tailscale 管理后台 Access Controls 的 nodeAttrs 中为本节点添加 funnel 属性" +
			"（nodeAttrs: [{attr: [\"funnel\"]}]）后重试。"

	case strings.Contains(lower, "not allowed for funnel"):
		return "Funnel 端口未放行：当前端口不在 Funnel 允许端口列表中（默认仅允许 443）。"

	case strings.Contains(lower, "auth key") || strings.Contains(lower, "unauthorized") ||
		strings.Contains(lower, "401") || strings.Contains(lower, "expired"):
		return "Auth Key 无效或已过期：请到 Tailscale 管理后台 → Keys 重新生成，粘贴到插件设置后重试。"

	case strings.Contains(lower, "permission denied") || strings.Contains(lower, "read-only"):
		return "状态目录不可写：请检查插件目录的磁盘读写权限。"

	case strings.Contains(lower, "network") || strings.Contains(lower, "dial") || strings.Contains(lower, "timeout"):
		return "网络连接失败：请检查本机网络后重试。"

	default:
		return "Tailscale 连接失败：" + truncateForUser(msg)
	}
}

// truncateForUser 兜底错误文案截断，避免长堆栈 / 大段英文进前端。
func truncateForUser(msg string) string {
	const max = 200
	runes := []rune(msg)
	if len(runes) <= max {
		return msg
	}
	return string(runes[:max]) + "…"
}
