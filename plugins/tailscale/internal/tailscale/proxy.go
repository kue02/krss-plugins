package tailscale

import (
	"net/http"
	"net/http/httputil"
	"net/url"
)

// newProxy 反代到 Krss 本机上游（KRSS_PLUGIN_API）。
//
//   - 保留原始 Host（入站 Host 随请求 Clone 带到 Director；NewSingleHostReverseProxy
//     默认会覆盖成上游 Host，这里在覆盖前先存下来恢复）；
//   - X-Forwarded-Proto 置 https：tsnet 终结 TLS，回源是 HTTP；
//   - FlushInterval = -1：SSE 流式响应即时刷新，不缓冲；
//   - WebSocket / 协议升级：stdlib ReverseProxy 在检测到 Upgrade 时会把
//     Connection: Upgrade 与 Upgrade 头回传上游，帧数据随 Body 透传。
func newProxy(upstream string) (*httputil.ReverseProxy, error) {
	target, err := url.Parse(upstream)
	if err != nil {
		return nil, err
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	defaultDirector := proxy.Director
	proxy.Director = func(out *http.Request) {
		host := out.Host // 入站原始 Host（Director 入口处仍是入站请求的 Host）
		defaultDirector(out)
		out.Host = host // 恢复原始 Host
		out.Header.Set("X-Forwarded-Host", host)
		out.Header.Set("X-Forwarded-Proto", "https")
	}
	// -1：每写一次立即 flush，保证 SSE / WebSocket 流式不被缓冲。
	proxy.FlushInterval = -1
	return proxy, nil
}
