package plugin

import "sort"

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
