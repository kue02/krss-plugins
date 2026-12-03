package plugin

import "sort"

// ReadabilityExtractors 返回所有「已启用且实现了 ReadabilityExtractor」的插件，按插件 id 排序。
//
// 口径与 FeedIconProviders()/Decorators() 一致：只看已启用插件、类型断言、按 id 排序、注入 PluginID。
func (r *Registry) ReadabilityExtractors() []NamedReadabilityExtractor {
	r.mu.RLock()
	defer r.mu.RUnlock()

	ids := make([]string, 0, len(r.plugins))
	for id := range r.plugins {
		if !r.enabled[id] {
			continue
		}
		if _, ok := r.plugins[id].(ReadabilityExtractor); ok {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)

	out := make([]NamedReadabilityExtractor, 0, len(ids))
	for _, id := range ids {
		out = append(out, NamedReadabilityExtractor{
			PluginID:  id,
			Extractor: r.plugins[id].(ReadabilityExtractor),
		})
	}
	return out
}

// OriginalSiteRenderers 返回所有「已启用且实现了 OriginalSiteRenderer」的插件，按插件 id 排序。
func (r *Registry) OriginalSiteRenderers() []NamedOriginalSiteRenderer {
	r.mu.RLock()
	defer r.mu.RUnlock()

	ids := make([]string, 0, len(r.plugins))
	for id := range r.plugins {
		if !r.enabled[id] {
			continue
		}
		if _, ok := r.plugins[id].(OriginalSiteRenderer); ok {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)

	out := make([]NamedOriginalSiteRenderer, 0, len(ids))
	for _, id := range ids {
		out = append(out, NamedOriginalSiteRenderer{
			PluginID: id,
			Renderer: r.plugins[id].(OriginalSiteRenderer),
		})
	}
	return out
}
