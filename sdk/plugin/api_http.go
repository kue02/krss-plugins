package plugin

import (
	"context"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
)

// PermissionAPIHTTP 允许插件向宿主声明需要鉴权的对外 API 路由（manifest 的 apiRoutes）。
// 与 public:http 的匿名只读路由不同：api:http 允许读写方法，鉴权与限流由插件自行负责，
// 宿主只负责按前缀把请求转发给插件、并统一做基础安全头 / 体积上限 / 超时与按来源限流。
// 声明 ≠ 授权：必须先启用插件且用户在授权页授予 api:http，路由才会对外生效。
const PermissionAPIHTTP = "api:http"

// APIRoute 是插件声明的一条需鉴权 API 路由前缀（如 {"prefix":"/api/greader.php"}）。
//
// 前缀只匹配路径段：/reader 命中 /reader 与 /reader/...，不命中 /readers。
type APIRoute struct {
	Prefix string `json:"prefix"`
}

// APIHTTPRequest 宿主转发给插件的需鉴权 API 请求（POST /api）。
// Path 是去掉声明前缀后的相对路径（恒以 / 开头），Query 是原始查询串（不重排）。
// Headers 是端到端请求头（含 Authorization / Cookie / Content-Type / User-Agent 等）。
type APIHTTPRequest struct {
	Prefix  string            `json:"prefix"`
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Query   string            `json:"query,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    []byte            `json:"body,omitempty"`
	BaseURL string            `json:"baseUrl,omitempty"`
}

// APIHTTPResponse 插件对需鉴权 API 请求的响应。宿主会统一覆盖安全头并限制响应体大小。
type APIHTTPResponse struct {
	Status      int               `json:"status"`
	ContentType string            `json:"contentType,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	Body        []byte            `json:"body,omitempty"`
}

// CapabilityAPIHTTP 插件进程 /meta.capabilities 自报「实现了 APIHTTPProvider」的扩展点名。
const CapabilityAPIHTTP = "api-http"

// APIHTTPProvider 可选扩展点：实现后宿主可把 manifest.apiRoutes 匹配的需鉴权请求转给插件处理。
type APIHTTPProvider interface {
	ServeAPI(ctx context.Context, req APIHTTPRequest) (APIHTTPResponse, error)
}

// apiRouteMaxLen 单个 API 路由前缀的最大长度。
const apiRouteMaxLen = 64

// reservedAPINamespaces 宿主 /api 下已占用的一级命名空间（从 router.go 与各 handler 注册路径实测汇总）。
// 插件只允许占用 /api/<单段>（恰好两段），且 <单段> 不得命中这里，避免劫持宿主既有接口。
var reservedAPINamespaces = map[string]bool{
	"ai":                  true,
	"auth":                true,
	"backup":              true,
	"credential-library":  true,
	"domain-rate-limits":  true,
	"entries":             true,
	"exports":             true,
	"favorites":           true,
	"feeds":               true,
	"filters":             true,
	"folders":             true,
	"fonts":               true,
	"hosts":               true,
	"icons":               true,
	"mcp":                 true,
	"opml":                true,
	"plugin-icons":        true,
	"plugin-login-verify": true,
	"plugins":             true,
	"podcast":             true,
	"proxy":               true,
	"remote-access":       true,
	"settings":            true,
	"site-credentials":    true,
	"starred-count":       true,
	"sync-source":         true,
	"tts":                 true,
	"unread-counts":       true,
	"update":              true,
	"video":               true,
	"views":               true,
	"ws":                  true,
}

// ValidateAPIRoutes 校验一个插件声明的全部 API 前缀：非空、规范、非保留、不重复。
func ValidateAPIRoutes(routes []APIRoute) error {
	seen := make(map[string]bool, len(routes))
	for _, route := range routes {
		prefix, err := NormalizeAPIPrefix(route.Prefix)
		if err != nil {
			return err
		}
		if seen[prefix] {
			return fmt.Errorf("重复的 API 路由前缀 %q", prefix)
		}
		seen[prefix] = true
	}
	return nil
}

// NormalizeAPIPrefix 规范化并校验单个 API 路由前缀。
// 前缀规则：以 / 开头、无 query/fragment/反斜杠/双斜杠/控制字符/空白、Clean 后等于自身、
// 不以 / 结尾、长度 ≤ 64、路径段字符限 [A-Za-z0-9._-]。
// 保留规则：顶层保留前缀继承 publicRoutes；放行 /api/<单段> 但不得命中宿主既有 /api 一级命名空间；
// 非 /api 顶层前缀允许（如 /reader、/fever），但不能命中顶层保留集。
func NormalizeAPIPrefix(raw string) (string, error) {
	prefix := strings.TrimSpace(raw)
	if prefix == "" {
		return "", errors.New("API 路由前缀不能为空")
	}
	if !strings.HasPrefix(prefix, "/") {
		return "", fmt.Errorf("API 路由前缀必须以 / 开头: %q", raw)
	}
	if prefix == "/" {
		return "", errors.New("API 路由前缀不能是根路径 /")
	}
	if strings.HasSuffix(prefix, "/") {
		return "", fmt.Errorf("API 路由前缀不能以 / 结尾: %q", raw)
	}
	if len(prefix) > apiRouteMaxLen {
		return "", fmt.Errorf("API 路由前缀过长（最多 %d 字节）: %q", apiRouteMaxLen, raw)
	}
	if strings.ContainsAny(prefix, "?#*\\ \t\r\n") || strings.Contains(prefix, "//") {
		return "", fmt.Errorf("API 路由前缀含非法字符: %q", raw)
	}
	for _, r := range prefix {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			return "", fmt.Errorf("API 路由前缀含控制字符: %q", raw)
		}
	}
	if path.Clean(prefix) != prefix {
		return "", fmt.Errorf("API 路由前缀不是规范路径: %q", raw)
	}
	segments := strings.Split(strings.TrimPrefix(prefix, "/"), "/")
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." {
			return "", fmt.Errorf("API 路由前缀含非法路径段: %q", raw)
		}
		for _, r := range segment {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
				continue
			}
			return "", fmt.Errorf("API 路由前缀含非法字符: %q", raw)
		}
	}
	top := strings.ToLower(segments[0])
	if top == "api" {
		if len(segments) != 2 {
			return "", fmt.Errorf("API 路由前缀在 /api 下只允许 /api/<单段>: %q", raw)
		}
		if reservedAPINamespaces[strings.ToLower(segments[1])] {
			return "", fmt.Errorf("API 路由前缀 %q 使用了宿主保留的 /api 命名空间", prefix)
		}
		return prefix, nil
	}
	if reservedPublicPrefixes[top] {
		return "", fmt.Errorf("API 路由前缀 %q 使用了宿主保留路径", prefix)
	}
	return prefix, nil
}

// APIRouteMatches 判断请求路径是否命中 API 前缀（按路径段边界匹配）。
func APIRouteMatches(prefix, path string) bool {
	if prefix == "" || !strings.HasPrefix(path, prefix) {
		return false
	}
	if len(path) == len(prefix) {
		return true
	}
	return path[len(prefix)] == '/'
}

// ValidateAPIPrefixSet 校验多插件之间不存在相同或嵌套的 API 前缀，返回冲突说明。
// byPlugin 的键是插件 id；调用方负责只传入「声明了 apiRoutes」的插件。
func ValidateAPIPrefixSet(byPlugin map[string][]APIRoute) error {
	ids := make([]string, 0, len(byPlugin))
	for id := range byPlugin {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for i, a := range ids {
		for _, pa := range byPlugin[a] {
			na, err := NormalizeAPIPrefix(pa.Prefix)
			if err != nil {
				return fmt.Errorf("插件 %s: %w", a, err)
			}
			for _, b := range ids[i+1:] {
				for _, pb := range byPlugin[b] {
					nb, err := NormalizeAPIPrefix(pb.Prefix)
					if err != nil {
						return fmt.Errorf("插件 %s: %w", b, err)
					}
					if APIRouteMatches(na, nb) || APIRouteMatches(nb, na) {
						return fmt.Errorf("API 路由前缀冲突：插件 %s 的 %s 与插件 %s 的 %s", a, na, b, nb)
					}
				}
			}
		}
	}
	return nil
}

// ValidatePublicAPIRouteSet 校验公开只读前缀与需鉴权 API 前缀之间不存在交叉冲突（含同插件内）。
// 同一路径同时声明为匿名公开与需鉴权 API 会产生语义歧义，一律拒绝。
func ValidatePublicAPIRouteSet(publicByPlugin map[string][]PublicRoute, apiByPlugin map[string][]APIRoute) error {
	publicIDs := make([]string, 0, len(publicByPlugin))
	for id := range publicByPlugin {
		if len(publicByPlugin[id]) > 0 {
			publicIDs = append(publicIDs, id)
		}
	}
	apiIDs := make([]string, 0, len(apiByPlugin))
	for id := range apiByPlugin {
		if len(apiByPlugin[id]) > 0 {
			apiIDs = append(apiIDs, id)
		}
	}
	sort.Strings(publicIDs)
	sort.Strings(apiIDs)
	for _, a := range publicIDs {
		for _, pa := range publicByPlugin[a] {
			na, err := NormalizePublicPrefix(pa.Prefix)
			if err != nil {
				return fmt.Errorf("插件 %s: %w", a, err)
			}
			for _, b := range apiIDs {
				for _, pb := range apiByPlugin[b] {
					nb, err := NormalizeAPIPrefix(pb.Prefix)
					if err != nil {
						return fmt.Errorf("插件 %s: %w", b, err)
					}
					if PublicRouteMatches(na, nb) || PublicRouteMatches(nb, na) {
						return fmt.Errorf("路由前缀冲突：插件 %s 的公开路由 %s 与插件 %s 的 API 路由 %s", a, na, b, nb)
					}
				}
			}
		}
	}
	return nil
}

// APIRouteConflictWith 检查 own 插件的 apiRoutes 是否与 existing 中其它插件冲突（注册表增量校验用）。
func APIRouteConflictWith(pluginID string, existing map[string][]APIRoute, routes []APIRoute) error {
	merged := make(map[string][]APIRoute, len(existing)+1)
	for id, list := range existing {
		if id == pluginID || len(list) == 0 {
			continue
		}
		merged[id] = list
	}
	if len(routes) > 0 {
		merged[pluginID] = routes
	}
	return ValidateAPIPrefixSet(merged)
}

// APIRouteCrossConflictWith 检查 own 插件新增/变更的 publicRoutes + apiRoutes 与其它插件的交叉冲突，
// 以及同插件内 public 与 api 的交叉冲突（安装/注册增量校验用）。
func APIRouteCrossConflictWith(pluginID string, existingPublic map[string][]PublicRoute, existingAPI map[string][]APIRoute, publicRoutes []PublicRoute, apiRoutes []APIRoute) error {
	mergedPublic := make(map[string][]PublicRoute, len(existingPublic)+1)
	for id, list := range existingPublic {
		if id == pluginID || len(list) == 0 {
			continue
		}
		mergedPublic[id] = list
	}
	mergedAPI := make(map[string][]APIRoute, len(existingAPI)+1)
	for id, list := range existingAPI {
		if id == pluginID || len(list) == 0 {
			continue
		}
		mergedAPI[id] = list
	}
	if len(publicRoutes) > 0 {
		mergedPublic[pluginID] = publicRoutes
	}
	if len(apiRoutes) > 0 {
		mergedAPI[pluginID] = apiRoutes
	}
	return ValidatePublicAPIRouteSet(mergedPublic, mergedAPI)
}
