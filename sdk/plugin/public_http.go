package plugin

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// PermissionPublicHTTP 允许插件向宿主声明匿名公开只读路由（manifest 的 publicRoutes）。
// 宿主负责按前缀把匿名请求转发到插件的 POST /public，并统一做限流、安全头、超时与大小上限。
// 声明 ≠ 授权：必须先启用插件且用户在授权页授予 public:http，路由才会对外生效。
const PermissionPublicHTTP = "public:http"

// PublicRoute 是插件声明的一条匿名公开路由前缀（如 {"prefix":"/share"}）。
//
// 前缀只匹配路径段：/share 命中 /share 与 /share/...，不命中 /shares。
type PublicRoute struct {
	Prefix string `json:"prefix"`
}

// PublicHTTPRequest 宿主转发给插件的匿名公开请求（POST /public）。
// Path 是去掉公开前缀后的相对路径（恒以 / 开头），Query 是原始查询串；宿主只透传少量安全请求头。
type PublicHTTPRequest struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Query   string            `json:"query,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	BaseURL string            `json:"baseUrl,omitempty"`
}

// PublicHTTPResponse 插件对匿名公开请求的响应。宿主会统一覆盖安全头并限制响应体大小。
type PublicHTTPResponse struct {
	Status      int               `json:"status"`
	ContentType string            `json:"contentType,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	Body        []byte            `json:"body,omitempty"`
}

// CapabilityPublicHTTP 插件进程 /meta.capabilities 自报「实现了 PublicHTTPProvider」的扩展点名。
const CapabilityPublicHTTP = "public-http"

// PublicHTTPProvider 可选扩展点：实现后宿主可把 manifest.publicRoutes 匹配的匿名请求转给插件处理。
type PublicHTTPProvider interface {
	ServePublic(ctx context.Context, req PublicHTTPRequest) (PublicHTTPResponse, error)
}

// CapabilityReporter 可选接口：外部插件适配器用它自报是否真的实现了某个扩展点。
// 适配器（如 remotePlugin）为了类型适配会实现所有可选接口，宿主需先问一句再决定是否调用。
type CapabilityReporter interface {
	ReportsCapability(name string) bool
}

// ReportedCapabilityLister 可选接口：外部适配器列出进程 /meta.capabilities 自报的全部能力名。
// 仅供诊断比对 manifest 声明标签与运行态自报；不参与任何 RPC 派发门禁。
type ReportedCapabilityLister interface {
	ReportedCapabilities() []string
}

// 公开路由保留前缀：这些顶层路径属于宿主自身或敏感入口，插件不得占用。
var reservedPublicPrefixes = map[string]bool{
	"api": true, "swagger": true, "mcp": true, "health": true,
	"ws": true, "pprof": true, "icons": true, "fonts": true,
	"static": true, "assets": true,
}

// ValidatePublicRoutes 校验一个插件声明的全部公开前缀：非空、规范、非保留、不重复。
// 规范形如 /share 或 /plugins/share；禁止 root、查询串/片段、空段、点段与越界字符。
func ValidatePublicRoutes(routes []PublicRoute) error {
	seen := make(map[string]bool, len(routes))
	for _, route := range routes {
		prefix, err := NormalizePublicPrefix(route.Prefix)
		if err != nil {
			return err
		}
		if seen[prefix] {
			return fmt.Errorf("重复的公开路由前缀 %q", prefix)
		}
		seen[prefix] = true
	}
	return nil
}

// NormalizePublicPrefix 规范化并校验单个公开前缀。
func NormalizePublicPrefix(raw string) (string, error) {
	prefix := strings.TrimSpace(raw)
	if prefix == "" {
		return "", errors.New("公开路由前缀不能为空")
	}
	if !strings.HasPrefix(prefix, "/") {
		return "", fmt.Errorf("公开路由前缀必须以 / 开头: %q", raw)
	}
	if prefix == "/" {
		return "", errors.New("公开路由前缀不能是根路径 /")
	}
	if strings.HasSuffix(prefix, "/") {
		return "", fmt.Errorf("公开路由前缀不能以 / 结尾: %q", raw)
	}
	if strings.ContainsAny(prefix, "?#*\\ \t\r\n") || strings.Contains(prefix, "//") {
		return "", fmt.Errorf("公开路由前缀含非法字符: %q", raw)
	}
	segments := strings.Split(strings.TrimPrefix(prefix, "/"), "/")
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." {
			return "", fmt.Errorf("公开路由前缀含非法路径段: %q", raw)
		}
		for _, r := range segment {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
				continue
			}
			return "", fmt.Errorf("公开路由前缀含非法字符: %q", raw)
		}
	}
	if reservedPublicPrefixes[strings.ToLower(segments[0])] {
		return "", fmt.Errorf("公开路由前缀 %q 使用了宿主保留路径", prefix)
	}
	return prefix, nil
}

// PublicRouteMatches 判断请求路径是否命中公开前缀（按路径段边界匹配）。
func PublicRouteMatches(prefix, path string) bool {
	if prefix == "" || !strings.HasPrefix(path, prefix) {
		return false
	}
	if len(path) == len(prefix) {
		return true
	}
	return path[len(prefix)] == '/'
}

// ValidatePublicRouteSet 校验多插件之间不存在相同或嵌套的公开前缀，返回冲突说明。
// byPlugin 的键是插件 id；调用方负责只传入「声明了 publicRoutes」的插件。
func ValidatePublicRouteSet(byPlugin map[string][]PublicRoute) error {
	ids := make([]string, 0, len(byPlugin))
	for id := range byPlugin {
		ids = append(ids, id)
	}
	// 固定顺序，保证测试与报错稳定。
	for i := 0; i < len(ids); i++ {
		for j := i + 1; j < len(ids); j++ {
			if ids[j] < ids[i] {
				ids[i], ids[j] = ids[j], ids[i]
			}
		}
	}
	for i, a := range ids {
		for _, pa := range byPlugin[a] {
			na, err := NormalizePublicPrefix(pa.Prefix)
			if err != nil {
				return fmt.Errorf("插件 %s: %w", a, err)
			}
			for _, b := range ids[i+1:] {
				for _, pb := range byPlugin[b] {
					nb, err := NormalizePublicPrefix(pb.Prefix)
					if err != nil {
						return fmt.Errorf("插件 %s: %w", b, err)
					}
					if PublicRouteMatches(na, nb) || PublicRouteMatches(nb, na) {
						return fmt.Errorf("公开路由前缀冲突：插件 %s 的 %s 与插件 %s 的 %s", a, na, b, nb)
					}
				}
			}
		}
	}
	return nil
}

// PublicRouteConflictWith 检查 own 插件的 routes 是否与 existing 中其它插件冲突（注册表增量校验用）。
func PublicRouteConflictWith(pluginID string, existing map[string][]PublicRoute, routes []PublicRoute) error {
	merged := make(map[string][]PublicRoute, len(existing)+1)
	for id, list := range existing {
		if id == pluginID || len(list) == 0 {
			continue
		}
		merged[id] = list
	}
	if len(routes) > 0 {
		merged[pluginID] = routes
	}
	return ValidatePublicRouteSet(merged)
}
