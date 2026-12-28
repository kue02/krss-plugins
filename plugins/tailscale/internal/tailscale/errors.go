package tailscale

import (
	"context"
	"errors"
	"regexp"
	"strings"
)

// tskeyRe 匹配 Tailscale 凭据形态（tskey-auth-xxxx / tskey-node-xxxx 等）。
var tskeyRe = regexp.MustCompile(`tskey-[a-z]+-[A-Za-z0-9]+`)

// secretQueryRe 匹配 URL 查询串里的敏感参数（key/token/auth 等）。
var secretQueryRe = regexp.MustCompile(`([?&](?:key|token|auth|authkey|api_key))=[^&\s]+`)

// classifyError 把 tsnet / 控制面英文错误归一成中文可操作提示。
//
// 红线：message 会下发到前端，不许包含 authKey 等凭据；这里只做类别映射，
// 不把原始错误整体回吐给用户，兜底文案也先做凭据脱敏。
func classifyError(err error, secret string) string {
	if err == nil {
		return ""
	}
	msg := scrubSecrets(err.Error(), secret)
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

// classifyWarmError 证书预热失败归类：超时与网络问题给出可操作的证书开通提示。
func classifyWarmError(err error, secret string) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "HTTPS 证书签发超时：请确认 Tailscale 管理后台已启用 MagicDNS 与 HTTPS 证书（CertDomains），稍后自动重试。"
	}
	base := classifyError(err, secret)
	if strings.Contains(base, "连接失败") {
		return "HTTPS 证书签发失败：请确认管理后台已启用 MagicDNS 与 HTTPS 证书（CertDomains）；" +
			truncateForUser(scrubSecrets(err.Error(), secret))
	}
	return base
}

// scrubSecrets 兜底脱敏：即使原始错误里意外带出 authKey 或凭据形态的串，也不透出给前端。
func scrubSecrets(msg, secret string) string {
	if msg == "" {
		return msg
	}
	if secret = strings.TrimSpace(secret); secret != "" && len(secret) >= 4 {
		msg = strings.ReplaceAll(msg, secret, "••••")
	}
	msg = tskeyRe.ReplaceAllString(msg, "tskey-••••")
	msg = secretQueryRe.ReplaceAllString(msg, "$1=••••")
	return msg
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
