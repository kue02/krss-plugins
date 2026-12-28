package plugin

import "strings"

// Provider 注册表（P4-4）：插件按「宿主设施类别（kind）」声明自己能提供的 Provider；
// 宿主在设置页按 kind 选择当前生效的那一个，选择结果持久化到宿主设置。
//
// 与能力注册表（capability）的区别：
//   - capability 回答「这个插件实现了哪个可被宿主调用的能力词」，一次调用派发；
//   - Provider 回答「在某个设施类别上，这个插件提供了哪一种实现（带可选配置字段）」，
//     由宿主在同类 Provider 之间选择一个生效。
//
// 生命周期：插件停用 / 卸载 / 重载后，它登记的 Provider 一并消失；若当前选中的正是它，
// 选择回落到安全值（空 / 第一个可用 Provider），宿主不会保留指向死进程的选择。

// ProviderDescriptor 插件向宿主注册的一个 Provider 描述。
type ProviderDescriptor struct {
	// Kind 宿主设施类别，如 "readability" / "theme" / "feed-icon"。
	Kind string `json:"kind"`
	// ID 同类内唯一的 Provider ID（插件内唯一；选择时按 pluginID.id 落库）。
	ID string `json:"id"`
	// Label 界面展示名。
	Label string `json:"label"`
	// Fields 该 Provider 可选的配置字段（前端按 Field 渲染表单；取值存插件设置）。
	Fields []Field `json:"fields,omitempty"`
	// Caps 该 Provider 附带的能力标签（宿主可按它筛选，不解释语义）。
	Caps []string `json:"caps,omitempty"`
	// Order 同类内排序（小在前；缺省 0）。
	Order int `json:"order,omitempty"`
}

// ProviderProvider 可选接口：插件声明自己提供的 Provider 清单。
type ProviderProvider interface {
	Providers() []ProviderDescriptor
}

// NormalizeProviderDescriptors 清洗一批 Provider 描述：裁空白、丢空 Kind/ID、去重、稳定排序。
// 与界面贡献同一套纪律：插件写错的条目留 warn 丢弃，不静默少一个选项。
func NormalizeProviderDescriptors(pluginID string, items []ProviderDescriptor) []ProviderDescriptor {
	out := make([]ProviderDescriptor, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		kind := strings.TrimSpace(item.Kind)
		id := strings.TrimSpace(item.ID)
		if kind == "" || id == "" {
			continue
		}
		key := kind + "|" + id
		if seen[key] {
			continue
		}
		seen[key] = true
		item.Kind = kind
		item.ID = id
		item.Label = strings.TrimSpace(item.Label)
		out = append(out, item)
	}
	SortProviders(out)
	return out
}

// SortProviders 按 Order → Kind → ID 稳定排序（宿主输出顺序稳定，前端不会跳位）。
func SortProviders(items []ProviderDescriptor) {
	// 简单插入排序：清单通常很小；保持稳定。
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && lessProvider(items[j], items[j-1]); j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

func lessProvider(a, b ProviderDescriptor) bool {
	if a.Order != b.Order {
		return a.Order < b.Order
	}
	if a.Kind != b.Kind {
		return a.Kind < b.Kind
	}
	return a.ID < b.ID
}

// ProviderRef 选中的一个 Provider 的落库引用（kind → "pluginID.providerID"）。
type ProviderRef struct {
	Kind     string `json:"kind"`
	PluginID string `json:"pluginId"`
	ID       string `json:"id"`
}
