package plugin

import (
	"sort"
	"strings"
)

// 注册表扩展点枚举（P4-3 异步任务 / P4-4 Provider / P4-5 流水线）。
//
// 这些都是可选接口：没实现的插件在对应方法里自然落空。内置轨与外部轨同形 ——
// 外部适配器（remotePlugin）实现同一组可选接口，只是方法体走 RPC。

// ProviderEntry 一个已登记的 Provider（带归属插件）。
type ProviderEntry struct {
	PluginID string
	Desc     ProviderDescriptor
}

// Providers 全部**已启用**插件声明的 Provider（按 kind/order/id 稳定排序）。
func (r *Registry) Providers() []ProviderEntry {
	r.mu.RLock()
	ids := make([]string, 0, len(r.plugins))
	raw := make(map[string][]ProviderDescriptor, len(r.plugins))
	for id, p := range r.plugins {
		if !r.enabled[id] {
			continue
		}
		provider, ok := p.(ProviderProvider)
		if !ok {
			continue
		}
		raw[id] = NormalizeProviderDescriptors(id, provider.Providers())
		ids = append(ids, id)
	}
	r.mu.RUnlock()

	sort.Strings(ids)
	out := make([]ProviderEntry, 0)
	for _, id := range ids {
		for _, desc := range raw[id] {
			out = append(out, ProviderEntry{PluginID: id, Desc: desc})
		}
	}
	return out
}

// PluginProviders 单个插件声明的 Provider（**不管启停**，设置页预览用）。
func (r *Registry) PluginProviders(pluginID string) []ProviderDescriptor {
	r.mu.RLock()
	p, ok := r.plugins[pluginID]
	r.mu.RUnlock()
	if !ok {
		return nil
	}
	provider, ok := p.(ProviderProvider)
	if !ok {
		return nil
	}
	return NormalizeProviderDescriptors(pluginID, provider.Providers())
}

// TaskDescriptors 全部**已启用**插件的任务处理器描述（按 pluginID/handlerID 排序）。
func (r *Registry) TaskDescriptors() []TaskDescriptor {
	r.mu.RLock()
	ids := make([]string, 0, len(r.plugins))
	raw := make(map[string][]TaskHandler, len(r.plugins))
	for id, p := range r.plugins {
		if !r.enabled[id] {
			continue
		}
		tp, ok := p.(TaskProvider)
		if !ok {
			continue
		}
		raw[id] = tp.TaskHandlers()
		ids = append(ids, id)
	}
	r.mu.RUnlock()

	sort.Strings(ids)
	out := make([]TaskDescriptor, 0)
	for _, id := range ids {
		for _, h := range raw[id] {
			if h == nil || h.HandlerID() == "" {
				continue
			}
			desc := TaskDescriptor{
				PluginID: id,
				ID:       h.HandlerID(),
			}
			if scheduled, ok := h.(ScheduledTaskHandler); ok {
				desc.Schedule = scheduled.TaskSchedule()
			}
			out = append(out, desc)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].PluginID != out[j].PluginID {
			return out[i].PluginID < out[j].PluginID
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// LookupTaskHandler 取一个任务处理器（**不管启停**；宿主提交前再单独校验启用位）。
func (r *Registry) LookupTaskHandler(pluginID, handlerID string) (TaskHandler, bool) {
	r.mu.RLock()
	p, ok := r.plugins[pluginID]
	r.mu.RUnlock()
	if !ok {
		return nil, false
	}
	tp, ok := p.(TaskProvider)
	if !ok {
		return nil, false
	}
	for _, h := range tp.TaskHandlers() {
		if h != nil && h.HandlerID() == handlerID {
			return h, true
		}
	}
	return nil, false
}

// subscribedEventsOf 一个插件声明订阅的事件：manifest Meta.Events 优先；
// 内置轨实现 EventProvider 时作为兜底（外部轨以磁盘 manifest 为准）。
func subscribedEventsOf(p Plugin) []string {
	meta := p.Meta()
	if len(meta.Events) > 0 {
		return meta.Events
	}
	if ep, ok := p.(EventProvider); ok {
		return ep.SubscribedEvents()
	}
	return nil
}

// EventSubscriptions 全部**已启用**插件订阅的事件（pluginID → 事件名，去重稳定排序）。
func (r *Registry) EventSubscriptions() map[string][]string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string][]string, len(r.plugins))
	for id, p := range r.plugins {
		if !r.enabled[id] {
			continue
		}
		events := subscribedEventsOf(p)
		kept := make([]string, 0, len(events))
		seen := map[string]bool{}
		for _, e := range events {
			if ValidEvent(e) && !seen[e] {
				seen[e] = true
				kept = append(kept, e)
			}
		}
		if len(kept) > 0 {
			sort.Strings(kept)
			out[id] = kept
		}
	}
	return out
}

// SubscribedPlugins 订阅了某事件的**已启用**插件 ID（稳定排序）。
func (r *Registry) SubscribedPlugins(event string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0)
	for id, p := range r.plugins {
		if !r.enabled[id] {
			continue
		}
		for _, e := range subscribedEventsOf(p) {
			if e == event {
				out = append(out, id)
				break
			}
		}
	}
	sort.Strings(out)
	return out
}

// LookupEventHandler 取一个插件的事件处理器（**不管启停**；宿主投递前再单独校验启用位）。
func (r *Registry) LookupEventHandler(pluginID string) (EventHandler, bool) {
	r.mu.RLock()
	p, ok := r.plugins[pluginID]
	r.mu.RUnlock()
	if !ok {
		return nil, false
	}
	handler, ok := p.(EventHandler)
	return handler, ok
}

// LookupLifecycleHandler 取一个插件的生命周期钩子处理器（不管启停；宿主在生命周期节点调用）。
func (r *Registry) LookupLifecycleHandler(pluginID string) (LifecycleHandler, bool) {
	r.mu.RLock()
	p, ok := r.plugins[pluginID]
	r.mu.RUnlock()
	if !ok {
		return nil, false
	}
	handler, ok := p.(LifecycleHandler)
	return handler, ok
}

// PipelineStagesByPlugin 全部**已启用**插件注册的流水线阶段（pluginID → 阶段列表）。
// 阶段顺序由宿主流水线编排器按 PipelineStages 固定顺序调度，这里只负责收集。
func (r *Registry) PipelineStagesByPlugin() map[string][]PipelineStage {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string][]PipelineStage, len(r.plugins))
	for id, p := range r.plugins {
		if !r.enabled[id] {
			continue
		}
		pp, ok := p.(PipelineProvider)
		if !ok {
			continue
		}
		stages := pp.PipelineStages()
		kept := make([]PipelineStage, 0, len(stages))
		for _, s := range stages {
			if s != nil && ValidPipelineStage(s.StageName()) {
				kept = append(kept, s)
			}
		}
		if len(kept) > 0 {
			out[id] = kept
		}
	}
	return out
}

// FavoriteSources 全部**已启用**插件声明的收藏来源（按 pluginID/order/id 稳定排序）。
func (r *Registry) FavoriteSources() []FavoriteSourceEntry {
	r.mu.RLock()
	ids := make([]string, 0, len(r.plugins))
	raw := make(map[string][]FavoriteSourceDescriptor, len(r.plugins))
	for id, p := range r.plugins {
		if !r.enabled[id] {
			continue
		}
		provider, ok := p.(FavoriteSourceProvider)
		if !ok {
			continue
		}
		raw[id] = provider.FavoriteSources()
		ids = append(ids, id)
	}
	r.mu.RUnlock()

	sort.Strings(ids)
	out := make([]FavoriteSourceEntry, 0)
	for _, id := range ids {
		for _, desc := range raw[id] {
			if strings.TrimSpace(desc.ID) == "" {
				continue
			}
			out = append(out, FavoriteSourceEntry{PluginID: id, Desc: desc})
		}
	}
	return out
}

// LookupFavoriteSource 取一个收藏来源提供方（**不管启停**；宿主调用前再单独校验启用位与授权）。
func (r *Registry) LookupFavoriteSource(pluginID, sourceID string) (FavoriteSourceProvider, FavoriteSourceDescriptor, bool) {
	r.mu.RLock()
	p, ok := r.plugins[pluginID]
	r.mu.RUnlock()
	if !ok {
		return nil, FavoriteSourceDescriptor{}, false
	}
	provider, ok := p.(FavoriteSourceProvider)
	if !ok {
		return nil, FavoriteSourceDescriptor{}, false
	}
	for _, desc := range provider.FavoriteSources() {
		if desc.ID == sourceID {
			return provider, desc, true
		}
	}
	return nil, FavoriteSourceDescriptor{}, false
}

// MCPTools 全部**已启用**插件声明的 MCP 工具（按 pluginID/id 稳定排序）。
func (r *Registry) MCPTools() []MCPToolEntry {
	r.mu.RLock()
	ids := make([]string, 0, len(r.plugins))
	raw := make(map[string][]MCPToolDescriptor, len(r.plugins))
	for id, p := range r.plugins {
		if !r.enabled[id] {
			continue
		}
		provider, ok := p.(MCPToolProvider)
		if !ok {
			continue
		}
		raw[id] = provider.MCPTools()
		ids = append(ids, id)
	}
	r.mu.RUnlock()

	sort.Strings(ids)
	out := make([]MCPToolEntry, 0)
	for _, id := range ids {
		for _, desc := range raw[id] {
			if strings.TrimSpace(desc.ID) == "" {
				continue
			}
			out = append(out, MCPToolEntry{PluginID: id, Desc: desc})
		}
	}
	return out
}

// LookupMCPTool 取一个 MCP 工具提供方（**不管启停**）。
func (r *Registry) LookupMCPTool(pluginID, toolID string) (MCPToolProvider, MCPToolDescriptor, bool) {
	r.mu.RLock()
	p, ok := r.plugins[pluginID]
	r.mu.RUnlock()
	if !ok {
		return nil, MCPToolDescriptor{}, false
	}
	provider, ok := p.(MCPToolProvider)
	if !ok {
		return nil, MCPToolDescriptor{}, false
	}
	for _, desc := range provider.MCPTools() {
		if desc.ID == toolID {
			return provider, desc, true
		}
	}
	return nil, MCPToolDescriptor{}, false
}

// SearchProviders 全部**已启用**插件声明的搜索来源（按 pluginID/id 稳定排序）。
func (r *Registry) SearchProviders() []SearchProviderEntry {
	r.mu.RLock()
	ids := make([]string, 0, len(r.plugins))
	raw := make(map[string][]SearchProviderInfo, len(r.plugins))
	for id, p := range r.plugins {
		if !r.enabled[id] {
			continue
		}
		provider, ok := p.(SearchProvider)
		if !ok {
			continue
		}
		raw[id] = provider.SearchProviders()
		ids = append(ids, id)
	}
	r.mu.RUnlock()

	sort.Strings(ids)
	out := make([]SearchProviderEntry, 0)
	for _, id := range ids {
		for _, info := range raw[id] {
			if strings.TrimSpace(info.ID) == "" {
				continue
			}
			out = append(out, SearchProviderEntry{PluginID: id, Info: info})
		}
	}
	return out
}

// LookupSearchProvider 取一个搜索提供方（**不管启停**）。
func (r *Registry) LookupSearchProvider(pluginID, providerID string) (SearchProvider, SearchProviderInfo, bool) {
	r.mu.RLock()
	p, ok := r.plugins[pluginID]
	r.mu.RUnlock()
	if !ok {
		return nil, SearchProviderInfo{}, false
	}
	provider, ok := p.(SearchProvider)
	if !ok {
		return nil, SearchProviderInfo{}, false
	}
	for _, info := range provider.SearchProviders() {
		if info.ID == providerID {
			return provider, info, true
		}
	}
	return nil, SearchProviderInfo{}, false
}
