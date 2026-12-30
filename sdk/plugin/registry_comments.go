package plugin

import "sort"

// 评论来源注册表枚举（comments.provider 扩展点）。
//
// CommentProviders() 只列**已启用**插件；LookupCommentProvider 不管启停（宿主调用前
// 再单独校验启用位与授权）。与 FavoriteSources / SearchProviders 同一套口径。

// CommentProviders 全部**已启用**插件实现的评论来源提供方（按 pluginID 排序）。
func (r *Registry) CommentProviders() []NamedCommentProvider {
	r.mu.RLock()
	ids := make([]string, 0, len(r.plugins))
	for id, p := range r.plugins {
		if !r.enabled[id] {
			continue
		}
		if _, ok := p.(CommentProvider); !ok {
			continue
		}
		ids = append(ids, id)
	}
	plugins := make(map[string]CommentProvider, len(ids))
	for _, id := range ids {
		plugins[id] = r.plugins[id].(CommentProvider)
	}
	r.mu.RUnlock()

	sort.Strings(ids)
	out := make([]NamedCommentProvider, 0, len(ids))
	for _, id := range ids {
		out = append(out, NamedCommentProvider{PluginID: id, Provider: plugins[id]})
	}
	return out
}

// LookupCommentProvider 取一个评论来源提供方（**不管启停**；宿主调用前再单独校验启用位与授权）。
func (r *Registry) LookupCommentProvider(pluginID, providerID string) (CommentProvider, CommentProviderInfo, bool) {
	r.mu.RLock()
	p, ok := r.plugins[pluginID]
	r.mu.RUnlock()
	if !ok {
		return nil, CommentProviderInfo{}, false
	}
	provider, ok := p.(CommentProvider)
	if !ok {
		return nil, CommentProviderInfo{}, false
	}
	for _, info := range provider.CommentProviders() {
		if info.ID == providerID {
			return provider, info, true
		}
	}
	return nil, CommentProviderInfo{}, false
}
