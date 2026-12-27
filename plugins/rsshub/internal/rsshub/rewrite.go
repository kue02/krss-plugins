package rsshub

// RSSHub 地址改写（rsshub.ts 的 Go 移植）。
//
// 前端原实现见 plugin-ui-p1/frontend/src/plugins/rsshub/rsshub.ts：
//   isRssHubUrl(raw, extraHosts) / rewriteRssHubUrl(raw, base, accessKey, extraHosts)
// 这里逐项对齐其语义：保留原路径与查询（路由后缀不动），accessKey 非空时写入 key 参数、
// 为空时清掉 key；目标实例带路径前缀时拼在前面。为了「逐字节」贴近 JS 的 URL/URLSearchParams
// 行为，查询串按 application/x-www-form-urlencoded 有序解析/序列化（见 setQueryKey）。

import (
	"net/url"
	"strings"
)

// isRssHubURL 判断是否像是 RSSHub 的地址：公共实例、主机名含 rsshub，或用户显式声明的实例。
func isRssHubURL(raw string, extraHosts []string) bool {
	source, ok := safeParseURL(raw)
	if !ok {
		return false
	}
	host := strings.ToLower(source.Hostname())
	if host == "rsshub.app" || strings.Contains(host, "rsshub") {
		return true
	}
	for _, item := range extraHosts {
		extra, ok := safeParseURL(item)
		if ok && strings.ToLower(extra.Hostname()) == host {
			return true
		}
	}
	return false
}

// safeParseURL 对齐 TS 的 safeParse：只接受 http/https 且 hostname 非空的绝对地址，否则视为非法。
func safeParseURL(raw string) (*url.URL, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, false
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, false
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, false
	}
	if parsed.Hostname() == "" {
		return nil, false
	}
	return parsed, true
}

// rewriteRssHubURL 把 RSSHub 地址换到目标实例。返回新地址；不是 RSSHub 地址或解析失败返回 ""。
func rewriteRssHubURL(raw, base, accessKey string, extraHosts []string) string {
	source, ok := safeParseURL(raw)
	if !ok {
		return ""
	}
	target, ok := safeParseURL(base)
	if !ok {
		return ""
	}
	if !isRssHubURL(raw, extraHosts) {
		return ""
	}

	// parsed = new URL(target.toString())：沿用 target 的 scheme / host / port / userinfo。
	out := *target

	// pathname = prefix + source.pathname（都用百分号编码形态拼，避免二次解码/编码）。
	prefix := strings.TrimRight(target.EscapedPath(), "/")
	joined := prefix + source.EscapedPath()
	if decoded, err := url.PathUnescape(joined); err == nil {
		out.Path = decoded
		out.RawPath = joined
	} else {
		out.Path = joined
		out.RawPath = ""
	}

	// search = source.search；hash = ""。
	out.RawQuery = source.RawQuery
	out.ForceQuery = false
	out.Fragment = ""
	out.RawFragment = ""

	// key = trim(accessKey)：非空写入 key，空则清掉 key。
	out.RawQuery = setQueryKey(out.RawQuery, strings.TrimSpace(accessKey))
	return out.String()
}

// setQueryKey 对齐 JS URLSearchParams 的 set/delete("key") 语义：
//   - key 非空：若已有 key 则就地替换第一处并删除其余重复项，没有则追加到末尾；
//   - key 为空：删除所有 key；若原本就没有 key，则查询串保持原样（JS 不触发重新序列化）。
//
// 只有真正发生改动时才按 form-urlencoded 重新序列化整串（与 JS 一致）。
func setQueryKey(raw, key string) string {
	pairs := parseQueryPairs(raw)
	hasKey := false
	for _, pair := range pairs {
		if pair[0] == "key" {
			hasKey = true
			break
		}
	}
	if key == "" && !hasKey {
		return raw
	}

	out := make([][2]string, 0, len(pairs)+1)
	replaced := false
	for _, pair := range pairs {
		if pair[0] == "key" {
			if !replaced {
				if key != "" {
					out = append(out, [2]string{"key", key})
				}
				replaced = true
			}
			continue
		}
		out = append(out, pair)
	}
	if key != "" && !replaced {
		out = append(out, [2]string{"key", key})
	}
	return serializeQueryPairs(out)
}

// parseQueryPairs 按 & 拆成有序键值对，键与值都按 form-urlencoded 解码（'+' → 空格，%XX 解码）。
// 空片段跳过（与 URLSearchParams 一致）。
func parseQueryPairs(raw string) [][2]string {
	pairs := make([][2]string, 0)
	if raw == "" {
		return pairs
	}
	for _, part := range strings.Split(raw, "&") {
		if part == "" {
			continue
		}
		name, value := part, ""
		if i := strings.IndexByte(part, '='); i >= 0 {
			name, value = part[:i], part[i+1:]
		}
		pairs = append(pairs, [2]string{decodeForm(name), decodeForm(value)})
	}
	return pairs
}

func serializeQueryPairs(pairs [][2]string) string {
	parts := make([]string, 0, len(pairs))
	for _, pair := range pairs {
		parts = append(parts, encodeForm(pair[0])+"="+encodeForm(pair[1]))
	}
	return strings.Join(parts, "&")
}

// decodeForm 对齐 application/x-www-form-urlencoded 解码：'+' 视为空格，再做 %XX 解码。
func decodeForm(s string) string {
	decoded, err := url.QueryUnescape(s)
	if err != nil {
		return s
	}
	return decoded
}

const hexUpper = "0123456789ABCDEF"

// encodeForm 对齐 application/x-www-form-urlencoded 序列化：字母数字与 * - . _ 原样，空格 → '+'，
// 其余按 UTF-8 字节 %XX（大写十六进制）。与 JS URLSearchParams.toString() 逐字节一致。
func encodeForm(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z',
			c >= 'A' && c <= 'Z',
			c >= '0' && c <= '9',
			c == '*', c == '-', c == '.', c == '_':
			b.WriteByte(c)
		case c == ' ':
			b.WriteByte('+')
		default:
			b.WriteByte('%')
			b.WriteByte(hexUpper[c>>4])
			b.WriteByte(hexUpper[c&0x0f])
		}
	}
	return b.String()
}
