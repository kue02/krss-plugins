package conformance

import (
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

// checkCLIJSON 校验 cli-json 传输形态的清单声明：cli 段必须存在且合法，契约所需权限词
// 必须在 Meta.Permissions 里声明。非 cli-json 插件直接跳过。
func (c *checker) checkCLIJSON(meta plugin.Meta) {
	if meta.Transport != plugin.TransportCLIJSON {
		return
	}
	c.check()
	if meta.CLI == nil {
		c.fail("transport=cli-json 必须在 manifest 声明 cli 段")
		return
	}
	spec, err := plugin.NormalizeCliJSONSpec(meta.CLI)
	if err != nil {
		c.fail("cli 段无效: %v", err)
		return
	}
	required := plugin.CliJSONContractPermissions(spec.Contract)
	if len(required) == 0 {
		return
	}
	declared := make(map[string]bool, len(meta.Permissions))
	for _, perm := range meta.Permissions {
		declared[strings.TrimSpace(perm)] = true
	}
	for _, perm := range required {
		if !declared[perm] {
			c.fail("cli.contract=%q 需要权限词 %q，但 Meta.Permissions 没声明它", spec.Contract, perm)
		}
	}
}
