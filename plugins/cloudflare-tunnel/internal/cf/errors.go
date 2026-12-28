package cf

import (
	"regexp"
	"strings"
)

// 面向用户的中文错误文案（人话 + 可照做的提示；不堆英文堆栈）。
const (
	msgInvalidToken = "隧道 Token 无效或已失效。请到 Cloudflare Zero Trust → Networks → Tunnels 检查该隧道，并重新复制 Tunnel token。"
	msgRateLimited  = "Cloudflare 接口限流（429），请稍后再试；临时隧道受 Cloudflare 风控影响较大。"
	msgNetwork      = "连接 Cloudflare 边缘失败：网络不可达，或被代理 / 防火墙拦截。请检查本机网络后重试。"
)

// 归类用正则：HTTP 状态码按词边界匹配，避免 4032 / 14290 这类数字串误命中；
// 文案短语小写后匹配。
var (
	rateRe  = regexp.MustCompile(`\b429\b|too many requests`)
	tokenRe = regexp.MustCompile(`\b403\b|unauthorized|forbidden|invalid tunnel|invalid token|authentication failed|failed to authenticate`)
	netRe   = regexp.MustCompile(`dial tcp|no such host|connection refused|i/o timeout|network is unreachable|dns lookup`)
)

// errorMessage 错误类别 → 中文文案。
func errorMessage(kind string) string {
	switch kind {
	case errKindToken:
		return msgInvalidToken
	case errKindRate:
		return msgRateLimited
	case errKindNetwork:
		return msgNetwork
	default:
		return ""
	}
}

// classifyLine 从一行日志 / 退出错误文本归类错误类别；匹配不到返回空串。
// 顺序：限流 → 鉴权 → 网络，避免更具体的模式被泛化模式抢匹配。
func classifyLine(line string) string {
	lower := strings.ToLower(line)
	switch {
	case rateRe.MatchString(lower):
		return errKindRate
	case tokenRe.MatchString(lower):
		return errKindToken
	case netRe.MatchString(lower):
		return errKindNetwork
	}
	return ""
}
