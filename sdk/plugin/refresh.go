package plugin

// 动作结果 / 贡献声明里的 refresh 名单：通知宿主动作后失效哪几块缓存。
// 名单由宿主单方面决定，插件只能引用这里列出的语义名；未知取值被宿主忽略，
// 契约测试（conformance）对声明里的未知值直接报错。

// RefreshTargets 全部已知的刷新目标（排序）。
var RefreshTargets = []string{
	"entries",
	"feeds",
	"filters",
	"views",
	"decorations",
}

// ValidRefreshTarget 判断 name 是不是已知的刷新目标。
func ValidRefreshTarget(name string) bool {
	for _, item := range RefreshTargets {
		if item == name {
			return true
		}
	}
	return false
}
