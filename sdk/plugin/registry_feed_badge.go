package plugin

import "sort"

// FeedBadgeProviders 返回所有「已启用且实现了 FeedBadgeProvider」的插件，按插件 id 排序。
// 口径与 FeedIconProviders() 一致：只看已启用插件、类型断言、按 id 排序、注入 PluginID。
func (r *Registry) FeedBadgeProviders() []NamedFeedBadgeProvider {
	r.mu.RLock()
	defer r.mu.RUnlock()

	ids := make([]string, 0, len(r.plugins))
	for id := range r.plugins {
		if !r.enabled[id] {
			continue
		}
		if _, ok := r.plugins[id].(FeedBadgeProvider); ok {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)

	out := make([]NamedFeedBadgeProvider, 0, len(ids))
	for _, id := range ids {
		out = append(out, NamedFeedBadgeProvider{
			PluginID: id,
			Provider: r.plugins[id].(FeedBadgeProvider),
		})
	}
	return out
}
