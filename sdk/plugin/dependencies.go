package plugin

// PluginDependency 插件 manifest 里声明的一条依赖（plugin.json "dependencies"）。
//
// 语义：
//   - ID 必须是合法插件 id；不能依赖自己，也不能重复声明同一个 ID；
//   - MinVersion 省略 = 不限版本；填写时必须是严格 SemVer（宿主按 >= 比较）；
//   - Optional=true 表示可选依赖：缺失 / 未启用 / 版本不足都不阻塞本插件启用，只作展示。
//
// 宿主在启用前校验必选依赖（已安装 + 已启用 + 版本 >= MinVersion）；停用 / 卸载被已启用插件依赖的插件会被拒绝。
type PluginDependency struct {
	ID         string `json:"id"`
	MinVersion string `json:"minVersion,omitempty"`
	Optional   bool   `json:"optional,omitempty"`
}

// IsLifecycleEvent 判断生命周期事件名是否已知。
func IsLifecycleEvent(name string) bool {
	for _, e := range AllLifecycleEvents {
		if e == name {
			return true
		}
	}
	return false
}
