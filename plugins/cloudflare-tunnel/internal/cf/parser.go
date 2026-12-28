package cf

import (
	"regexp"
	"strings"
)

// 临时隧道地址：cloudflared 把 https://<随机>.trycloudflare.com 单独打一行（AsciiBox）。
var quickTunnelURLRe = regexp.MustCompile(`https://[a-z0-9][a-z0-9-]*\.trycloudflare\.com`)

// 连接注册成功标记（connection/observer.go：Registered tunnel connection）。
const markerRegistered = "Registered tunnel connection"

// 日志行归类出的错误类别（空串 = 不是错误行）。
const (
	errKindToken   = "token"   // token 无效 / 无权限
	errKindRate    = "rate"    // 429 / error code 1015：出口 IP 被 Cloudflare 边缘限流（非临时隧道固有缺陷）
	errKindNetwork = "network" // 网络不可达
)

// lineEvent 一条 cloudflared 日志行解析出的事件。
type lineEvent struct {
	QuickURL   string // 临时隧道地址（quick 模式）
	Registered bool   // 连接已注册到 Cloudflare 边缘
	ErrorKind  string // 见 errKind* 常量；空串 = 非错误
}

// parseLine 解析一行 cloudflared 日志。只做模式匹配，不脱敏（脱敏在 manager 回写日志前做）。
func parseLine(line string) lineEvent {
	ev := lineEvent{}
	if u := quickTunnelURLRe.FindString(line); u != "" {
		ev.QuickURL = u
	}
	if strings.Contains(line, markerRegistered) {
		ev.Registered = true
	}
	if kind := classifyLine(line); kind != "" {
		ev.ErrorKind = kind
	}
	return ev
}
