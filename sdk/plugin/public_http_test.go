package plugin

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizePublicPrefix(t *testing.T) {
	good := []string{"/share", "/share2", "/plugins/share-links", "/a/b.c_d"}
	for _, raw := range good {
		got, err := NormalizePublicPrefix(raw)
		require.NoError(t, err, raw)
		require.Equal(t, raw, got)
	}
	// 前后空白裁剪后校验。
	got, err := NormalizePublicPrefix("  /share  ")
	require.NoError(t, err)
	require.Equal(t, "/share", got)

	bad := []string{
		"", " ", "share", "/", "/share/", "/a//b", "/a/../b", "/a/./b", "/a?x=1", "/a#x",
		"/a b", "/a\tb", "/a\\b", "/a*b", "/api", "/api/x", "/swagger/x", "/mcp/x",
		"/health", "/ws", "/pprof", "/icons/a", "/fonts/a", "/static", "/assets/a",
	}
	for _, raw := range bad {
		_, err := NormalizePublicPrefix(raw)
		require.Error(t, err, "应拒绝 %q", raw)
	}

	// 保留前缀只拦顶层段：/share/api 合法。
	_, err = NormalizePublicPrefix("/share/api")
	require.NoError(t, err)
	// 大小写不同的保留段也拦（/API）。
	_, err = NormalizePublicPrefix("/API/x")
	require.Error(t, err)
}

func TestPublicRouteMatches(t *testing.T) {
	require.True(t, PublicRouteMatches("/share", "/share"))
	require.True(t, PublicRouteMatches("/share", "/share/"))
	require.True(t, PublicRouteMatches("/share", "/share/t/abc/json"))
	require.False(t, PublicRouteMatches("/share", "/shares"))
	require.False(t, PublicRouteMatches("/share", "/share2/t/abc"))
	require.False(t, PublicRouteMatches("/share", "/other/share"))
	require.False(t, PublicRouteMatches("", "/share"))
}

func TestValidatePublicRoutes(t *testing.T) {
	require.NoError(t, ValidatePublicRoutes(nil))
	require.NoError(t, ValidatePublicRoutes([]PublicRoute{{Prefix: "/share"}, {Prefix: "/share2"}}))
	require.Error(t, ValidatePublicRoutes([]PublicRoute{{Prefix: "/share"}, {Prefix: " /share "}}), "规范化后重复应拒绝")
	require.Error(t, ValidatePublicRoutes([]PublicRoute{{Prefix: "/api"}}))
}

func TestValidatePublicRouteSet_Conflicts(t *testing.T) {
	// 相同前缀冲突。
	err := ValidatePublicRouteSet(map[string][]PublicRoute{
		"a": {{Prefix: "/share"}},
		"b": {{Prefix: "/share"}},
	})
	require.ErrorContains(t, err, "公开路由前缀冲突")

	// 嵌套前缀冲突（双向）。
	err = ValidatePublicRouteSet(map[string][]PublicRoute{
		"a": {{Prefix: "/share"}},
		"b": {{Prefix: "/share/extra"}},
	})
	require.ErrorContains(t, err, "公开路由前缀冲突")
	err = ValidatePublicRouteSet(map[string][]PublicRoute{
		"b": {{Prefix: "/share/extra"}},
		"a": {{Prefix: "/share"}},
	})
	require.ErrorContains(t, err, "公开路由前缀冲突")

	// 同层但非父子（/share 与 /share2）不冲突。
	require.NoError(t, ValidatePublicRouteSet(map[string][]PublicRoute{
		"a": {{Prefix: "/share"}},
		"b": {{Prefix: "/share2"}},
	}))

	// 同插件内嵌套不视为跨插件冲突（均由该插件处理）。
	require.NoError(t, ValidatePublicRouteSet(map[string][]PublicRoute{
		"a": {{Prefix: "/share"}, {Prefix: "/share/extra"}},
	}))

	// 非法前缀也会报错并带插件 id。
	err = ValidatePublicRouteSet(map[string][]PublicRoute{"a": {{Prefix: "/api"}}})
	require.ErrorContains(t, err, "插件 a")
}

func TestPublicRouteConflictWith(t *testing.T) {
	existing := map[string][]PublicRoute{
		"a": {{Prefix: "/share"}},
	}
	require.Error(t, PublicRouteConflictWith("b", existing, []PublicRoute{{Prefix: "/share/x"}}))
	require.NoError(t, PublicRouteConflictWith("a", existing, []PublicRoute{{Prefix: "/share/x"}}), "换自己的路由不应与自己冲突")
	require.NoError(t, PublicRouteConflictWith("b", existing, []PublicRoute{{Prefix: "/blog"}}))
}

type regPublicPlugin struct {
	meta Meta
}

func (p regPublicPlugin) Meta() Meta                          { return p.meta }
func (p regPublicPlugin) Actions() []Action                   { return nil }
func (p regPublicPlugin) SettingsSections() []SettingsSection { return nil }
func (p regPublicPlugin) EntryProcessors() []EntryProcessor   { return nil }
func (p regPublicPlugin) FetchClassifiers() []FetchClassifier { return nil }

func TestRegistry_RejectsPublicRouteConflicts(t *testing.T) {
	reg := NewRegistry()
	require.NoError(t, reg.Register(regPublicPlugin{meta: Meta{
		ID: "a", Permissions: []string{PermissionPublicHTTP}, PublicRoutes: []PublicRoute{{Prefix: "/share"}},
	}}))

	// 另一插件同前缀/嵌套：注册直接拒绝。
	err := reg.Register(regPublicPlugin{meta: Meta{ID: "b", Permissions: []string{PermissionPublicHTTP}, PublicRoutes: []PublicRoute{{Prefix: "/share/x"}}}})
	require.ErrorContains(t, err, "公开路由前缀冲突")
	_, exists := reg.Meta("b")
	require.False(t, exists)

	// 保留前缀：拒绝。
	err = reg.Register(regPublicPlugin{meta: Meta{ID: "c", Permissions: []string{PermissionPublicHTTP}, PublicRoutes: []PublicRoute{{Prefix: "/api"}}}})
	require.ErrorContains(t, err, "公开路由声明无效")

	// 声明 publicRoutes 但未声明 public:http 权限：拒绝。
	err = reg.Register(regPublicPlugin{meta: Meta{ID: "e", PublicRoutes: []PublicRoute{{Prefix: "/blog2"}}}})
	require.ErrorContains(t, err, "必须同时声明 public:http 权限")
	_, exists = reg.Meta("e")
	require.False(t, exists)

	// 不同顶层段：允许。
	require.NoError(t, reg.Register(regPublicPlugin{meta: Meta{ID: "d", Permissions: []string{PermissionPublicHTTP}, PublicRoutes: []PublicRoute{{Prefix: "/blog"}}}}))
	metaA, ok := reg.Meta("a")
	require.True(t, ok)
	require.Equal(t, []PublicRoute{{Prefix: "/share"}}, metaA.PublicRoutes)
	metaD, ok := reg.Meta("d")
	require.True(t, ok)
	require.Equal(t, []PublicRoute{{Prefix: "/blog"}}, metaD.PublicRoutes)
}
