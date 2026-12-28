package cf

import (
	"regexp"
	"strings"
)

// 面向用户的中文错误文案（人话 + 可照做的提示；不堆英文堆栈）。
const (
	msgInvalidToken = "隧道 Token 无效或已失效。请到 Cloudflare Zero Trust → Networks → Tunnels 检查该隧道，并重新复制 Tunnel token。"
	// msgRateLimited：429 / error code 1015 是 Cloudflare 边缘对当前出口 IP 在 trycloudflare
	// 分配接口上的按 IP 限流（1015 = You are being rate limited），不是临时隧道功能缺陷，
	// 也与请求头 / UA / 内嵌实现无关。短时间反复重试会延长限流窗口，所以退避要拉长。
	msgRateLimited = "Cloudflare 临时隧道分配接口按出口 IP 限流（HTTP 429 / error code 1015）：当前网络出口被暂时限流，不是临时隧道功能限制；插件会自动拉长间隔重试，也可稍后重试或改用命名隧道（Token）。"
	msgNetwork     = "连接 Cloudflare 边缘失败：网络不可达，或被代理 / 防火墙拦截。请检查本机网络后重试。"
)

// 归类用正则：HTTP 状态码 / 错误码按词边界匹配，避免 4032 / 14290 这类数字串误命中；
// 文案短语小写后匹配。1015 覆盖响应体里的 `error code: 1015`。
var (
	rateRe  = regexp.MustCompile(`\b429\b|too many requests|error code: 1015|\b1015\b`)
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
