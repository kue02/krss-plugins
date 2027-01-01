package conformance

import (
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

// 能力 key 契约自检（H 批：自定义命名空间能力 key）。
//
// 内置能力词的既有检查口径不动；这里补两类：
//   - manifest `provides` 声明的 key：内置词放行；自定义 key 必须格式合法且归属本插件命名空间；
//   - 运行时登记（CapabilityProvider / CapabilityDispatcher）的自定义 key：同上，且必须出现在 provides 声明里。

// checkProvides 校验 manifest Meta.Provides 里的每个能力 key。
func (c *checker) checkProvides(meta plugin.Meta) {
	for _, raw := range meta.Provides {
		c.check()
		key := strings.TrimSpace(raw)
		if key == "" {
			c.fail("provides 里有一个空能力 key")
			continue
		}
		switch {
		case plugin.IsBuiltinCapabilityKey(key):
			// 内置词放行（是否出现在 Permissions 里由 checkMeta 那条轨检查）。
		case plugin.IsCustomCapabilityKey(key):
			if !plugin.CustomCapabilityOwnedBy(meta.ID, key) {
				c.fail("provides 里的自定义能力 key %q 不属于本插件命名空间 %q", key, meta.ID)
			}
		default:
			c.fail("provides 里的能力 key %q 不是宿主内置词，也不是合法的自定义 key（<pluginId>.<name>）", key)
		}
	}
}

// checkRegisteredCapability 校验运行时已登记的一个能力 key。
// 与 checkCapabilities 既有口径一致：内置词必须在 Meta.Permissions 里声明；
// 自定义 key 必须归本插件命名空间，且出现在 Meta.Provides 声明里。
// 返回 false 时已在 report 里记了失败项。
func (c *checker) checkRegisteredCapability(meta plugin.Meta, key string) {
	word := strings.TrimSpace(key)
	switch {
	case word == plugin.CapabilityKeyEntryProcess || word == plugin.CapabilityKeyRenderDecorate:
		// 宿主在固定时机调用的内部能力：不走插件页授权，也不要求 provides 声明。
		return
	case plugin.IsValidPermission(word):
		if !declaredIn(meta.Permissions, word) {
			c.fail("登记了能力 %q，但 Meta.Permissions 没声明它", key)
		}
	case plugin.IsCustomCapabilityKey(word):
		if !plugin.CustomCapabilityOwnedBy(meta.ID, word) {
			c.fail("登记的能力 key %q 不属于本插件命名空间 %q", key, meta.ID)
			return
		}
		if !declaredIn(meta.Provides, word) {
			c.fail("登记了自定义能力 %q，但 Meta.Provides 没声明它", key)
		}
	default:
		c.fail("能力 key %q 宿主不认识（可派发的内置词：%s；或自定义 key <pluginId>.<name>）",
			key, strings.Join(plugin.CapabilityWords(), " / "))
	}
}

func declaredIn(list []string, want string) bool {
	for _, item := range list {
		if strings.TrimSpace(item) == want {
			return true
		}
	}
	return false
}
