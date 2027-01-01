package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
)

// Registry 插件注册表。并发安全：启动时 Register，运行时读（dispatch 路径）。
type Registry struct {
	mu      sync.RWMutex
	plugins map[string]Plugin
	actions map[string]Action // key = pluginID + "." + actionID
	enabled map[string]bool
	// caps 每个插件登记的能力（K0 · F3）。EntryProcessors() / Decorators() 也从这里派生 ——
	// 「插件实现了什么」只有这一处出处，不再各做一次类型断言。
	caps map[string][]capabilityEntry
}

// ActionMeta 一个动作的清单项（规则编辑器 / 设置页都用它渲染）。
type ActionMeta struct {
	PluginID   string  `json:"pluginId"`
	PluginName string  `json:"pluginName"`
	ActionID   string  `json:"actionId"`
	Label      string  `json:"label"`
	Fields     []Field `json:"fields"`
	Enabled    bool    `json:"enabled"`
}

// CatalogItem 一个插件的完整清单。
type CatalogItem struct {
	Meta
	Enabled  bool              `json:"enabled"`
	Actions  []ActionMeta      `json:"actions"`
	Sections []SettingsSection `json:"sections"`
	// LastError 外部插件最近一次故障原因（宿主填；非空 ⇒ UI 显示「崩溃 / 启动失败」）。
	LastError string `json:"lastError,omitempty"`
	// Tier / Source 插件来源（契约 v2）：official / community / local / builtin；
	// Source 记具体来源（registry 地址或 "builtin"）。由宿主按安装来源填，插件自报无效。
	Tier   string `json:"tier,omitempty"`
	Source string `json:"source,omitempty"`
	// Repo 来源仓库 owner/repo（宿主按来源填；审核匹配用）。
	Repo string `json:"repo,omitempty"`
	// Reviewed 是否命中官方审核清单（repo + id + 版本同时命中）；宿主按清单实时比对。
	Reviewed bool `json:"reviewed"`
}

func NewRegistry() *Registry {
	return &Registry{
		plugins: make(map[string]Plugin),
		actions: make(map[string]Action),
		enabled: make(map[string]bool),
		caps:    make(map[string][]capabilityEntry),
	}
}

func actionKey(pluginID, actionID string) string { return pluginID + "." + actionID }

// Register 注册一个插件（内置插件由各包 init() 调）。默认启用；
// DB 里有记录时由 LoadEnabled 覆盖。重复 id / 空 id / 重复动作都报错。
func (r *Registry) Register(p Plugin) error {
	if p == nil {
		return fmt.Errorf("plugin: Register(nil)")
	}
	meta := p.Meta()
	if meta.ID == "" {
		return fmt.Errorf("plugin: Meta().ID 不能为空")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.plugins[meta.ID]; dup {
		return fmt.Errorf("plugin: 重复注册 %q", meta.ID)
	}
	if err := ValidatePublicRoutes(meta.PublicRoutes); err != nil {
		return fmt.Errorf("plugin %s: 公开路由声明无效: %w", meta.ID, err)
	}
	if len(meta.PublicRoutes) > 0 && !DeclaresPermission(meta, PermissionPublicHTTP) {
		return fmt.Errorf("plugin %s: 公开路由声明无效: 声明 publicRoutes 必须同时声明 public:http 权限", meta.ID)
	}
	if err := ValidateAPIRoutes(meta.APIRoutes); err != nil {
		return fmt.Errorf("plugin %s: API 路由声明无效: %w", meta.ID, err)
	}
	if len(meta.APIRoutes) > 0 && !DeclaresPermission(meta, PermissionAPIHTTP) {
		return fmt.Errorf("plugin %s: API 路由声明无效: 声明 apiRoutes 必须同时声明 api:http 权限", meta.ID)
	}
	existingRoutes := make(map[string][]PublicRoute, len(r.plugins))
	existingAPIRoutes := make(map[string][]APIRoute, len(r.plugins))
	for id, existing := range r.plugins {
		existingRoutes[id] = existing.Meta().PublicRoutes
		existingAPIRoutes[id] = existing.Meta().APIRoutes
	}
	if err := PublicRouteConflictWith(meta.ID, existingRoutes, meta.PublicRoutes); err != nil {
		return fmt.Errorf("plugin %s: %w", meta.ID, err)
	}
	if err := APIRouteConflictWith(meta.ID, existingAPIRoutes, meta.APIRoutes); err != nil {
		return fmt.Errorf("plugin %s: %w", meta.ID, err)
	}
	if err := APIRouteCrossConflictWith(meta.ID, existingRoutes, existingAPIRoutes, meta.PublicRoutes, meta.APIRoutes); err != nil {
		return fmt.Errorf("plugin %s: %w", meta.ID, err)
	}
	r.plugins[meta.ID] = p
	// 首次启停位：Meta.DefaultEnabled 说了算；nil = 默认启用（稳定能力的口径）。
	// DB 里有记录时由 LoadEnabled 覆盖（service.ensureBuiltin 负责落库）。
	on := true
	if meta.DefaultEnabled != nil {
		on = *meta.DefaultEnabled
	}
	r.enabled[meta.ID] = on
	for _, action := range p.Actions() {
		if action.ID() == "" {
			return fmt.Errorf("plugin %s: Action.ID() 不能为空", meta.ID)
		}
		key := actionKey(meta.ID, action.ID())
		if _, dup := r.actions[key]; dup {
			return fmt.Errorf("plugin: 重复动作 %q", key)
		}
		r.actions[key] = action
	}
	if err := r.registerCapabilitiesLocked(meta.ID, p); err != nil {
		return err
	}
	return nil
}

// registerCapabilitiesLocked 把一个插件实现的能力收进注册表：
//   - 插件主动注册的（CapabilityProvider）—— 按 key 派发；
//   - 现有可选接口 EntryProcessors() / RenderDecorator —— 包成内部能力，
//     EntryProcessors() / Decorators() 改从注册表派生（行为与顺序不变）。
func (r *Registry) registerCapabilitiesLocked(pluginID string, p Plugin) error {
	registrar := newCapabilityRegistrar(pluginID)
	if provider, ok := p.(CapabilityProvider); ok {
		if err := provider.RegisterCapabilities(context.Background(), registrar); err != nil {
			return fmt.Errorf("plugin %s: 注册能力失败: %w", pluginID, err)
		}
	}
	// 外部插件适配器：能力实现在插件进程里，按它自报的 key 逐条登记一个转发的 handler。
	if dispatcher, ok := p.(CapabilityDispatcher); ok && dispatcher != nil {
		for _, key := range dispatcher.CapabilityKeys() {
			key := key
			if err := registrar.Register(key, func(ctx context.Context, req CapabilityRequest) (CapabilityResult, error) {
				req.Key = key
				return dispatcher.DispatchCapability(ctx, req)
			}); err != nil {
				return fmt.Errorf("plugin %s: 注册能力失败: %w", pluginID, err)
			}
		}
	}
	for _, proc := range p.EntryProcessors() {
		if proc == nil {
			continue
		}
		registrar.registerInternal(capabilityEntry{
			key:       CapabilityKeyEntryProcess,
			handler:   entryProcessorCapability(proc),
			processor: proc,
		})
	}
	if decorator, ok := p.(RenderDecorator); ok && decorator != nil {
		registrar.registerInternal(capabilityEntry{
			key:       CapabilityKeyRenderDecorate,
			handler:   decoratorCapability(decorator),
			decorator: decorator,
		})
	}
	r.caps[pluginID] = registrar.entries
	return nil
}

// CapabilityKeys 一个插件登记的全部能力 key（登记顺序；不管启停）。
func (r *Registry) CapabilityKeys(pluginID string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	entries := r.caps[pluginID]
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry.key)
	}
	return out
}

// HasCapability 这个插件有没有实现某个能力（不管启停）。
func (r *Registry) HasCapability(pluginID, key string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, entry := range r.caps[pluginID] {
		if entry.key == key {
			return true
		}
	}
	return false
}

// DispatchCapability 宿主按 key 派发一次能力调用。
// 这里只管「谁实现了什么」—— 声明（manifest.permissions）与授权（granted）由宿主 service 把关，
// 注册表不替它们放行。插件没注册这个 key ⇒ ErrCapabilityUnknown。
func (r *Registry) DispatchCapability(ctx context.Context, pluginID, key string, payload json.RawMessage) (CapabilityResult, error) {
	r.mu.RLock()
	_, known := r.plugins[pluginID]
	entries := r.caps[pluginID]
	r.mu.RUnlock()
	if !known {
		return CapabilityResult{}, fmt.Errorf("plugin: 未注册的插件 %q", pluginID)
	}
	for _, entry := range entries {
		if entry.key == key {
			req := CapabilityRequest{PluginID: pluginID, Key: key, Payload: payload}
			if chain := InteropChainFromContext(ctx); !chain.Empty() {
				req.Chain = &chain
			}
			return entry.handler(ctx, req)
		}
	}
	return CapabilityResult{}, fmt.Errorf("%w: %s", ErrCapabilityUnknown, key)
}

// AllAreaContributions 全部**已启用**插件的统一形状界面贡献（K0 · F1）。
// 插件 id 排序 + 各插件内部按 area→order→id 稳定排序；没有贡献时返回空切片（不是 nil）。
// 宿主把它下发给前端按 area 渲染；插件停用 ⇒ 一条都不在这里（零残留）。
func (r *Registry) AllAreaContributions() []AreaContribution {
	type pluginAreas struct {
		items       []AreaContribution
		permissions []string
	}
	r.mu.RLock()
	ids := make([]string, 0, len(r.plugins))
	raw := make(map[string]pluginAreas, len(r.plugins))
	for id, p := range r.plugins {
		if !r.enabled[id] {
			continue
		}
		ids = append(ids, id)
		entry := pluginAreas{permissions: append([]string(nil), withTransport(p.Meta()).Permissions...)}
		if provider, ok := p.(AreaContributionsProvider); ok {
			entry.items = provider.AreaContributions()
		}
		raw[id] = entry
	}
	r.mu.RUnlock()

	sort.Strings(ids)
	out := make([]AreaContribution, 0, len(ids))
	for _, id := range ids {
		entry := raw[id]
		out = append(out, NormalizeAreaContributions(id, entry.items, entry.permissions)...)
	}
	return out
}

// PluginAreaContributions 单个插件声明的统一形状贡献（已清洗；**不管启停** —— 设置页要能预览停用插件会加什么）。
func (r *Registry) PluginAreaContributions(pluginID string) []AreaContribution {
	r.mu.RLock()
	p, ok := r.plugins[pluginID]
	var meta Meta
	if ok {
		meta = withTransport(p.Meta())
	}
	r.mu.RUnlock()
	if !ok {
		return nil
	}
	var items []AreaContribution
	if provider, ok := p.(AreaContributionsProvider); ok {
		items = provider.AreaContributions()
	}
	return NormalizeAreaContributions(pluginID, items, append([]string(nil), meta.Permissions...))
}

// AllI18n 全部**已启用**插件自带的字典（K0 · F1）：pluginID → lang → key → 文案。
// 前端拿它解析贡献里的 {"$t":"key"}；缺失键回落成 key 本身。
func (r *Registry) AllI18n() map[string]map[string]map[string]string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]map[string]map[string]string, len(r.plugins))
	for id, p := range r.plugins {
		if !r.enabled[id] {
			continue
		}
		dict := withTransport(p.Meta()).I18n
		if len(dict) == 0 {
			continue
		}
		out[id] = dict
	}
	return out
}

// LoadEnabled 用 DB 启停记录覆盖默认值（启动时调一次）。
// 表里没有的插件保持默认启用；表里多出来的 id（插件代码已不在）忽略。
func (r *Registry) LoadEnabled(states map[string]bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id := range r.plugins {
		if on, ok := states[id]; ok {
			r.enabled[id] = id != "" && on
		}
	}
}

// EnabledStates 导出当前启停（service 落库 / 比对用）。
func (r *Registry) EnabledStates() map[string]bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]bool, len(r.enabled))
	for id, on := range r.enabled {
		out[id] = on
	}
	return out
}

// SetEnabled 改内存启停（PATCH 接口调它；DB 由 service 负责落）。返回 false = 插件不存在。
func (r *Registry) SetEnabled(id string, on bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.plugins[id]; !ok {
		return false
	}
	r.enabled[id] = on
	return true
}

func (r *Registry) Enabled(id string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.enabled[id]
}

// Unregister 摘除一个插件（外部插件停用 / 卸载 / 重装时用）。返回 false = 本来就不在。
// 动作、启停位一并删干净，免得残留的 dispatch 键指向死进程。
func (r *Registry) Unregister(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.plugins[id]; !ok {
		return false
	}
	delete(r.plugins, id)
	delete(r.enabled, id)
	delete(r.caps, id)
	for key := range r.actions {
		if pluginID, _, found := strings.Cut(key, "."); found && pluginID == id {
			delete(r.actions, key)
		}
	}
	return true
}

// Meta 查一个插件的元信息（transport 已兜底）；外部插件宿主用它区分两条轨。
func (r *Registry) Meta(id string) (Meta, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.plugins[id]
	if !ok {
		return Meta{}, false
	}
	return withTransport(p.Meta()), true
}

// Lookup 取插件本体（只按 id，不管启停）。
// 给「可选接口」用：UIAssets / ViewProvider / RenderDecorator 这类能力不在 Plugin 里，
// 调用方必须拿到本体做类型断言。
func (r *Registry) Lookup(id string) (Plugin, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.plugins[id]
	return p, ok
}

// withTransport 输出侧兜底：老内置插件没写 Transport ⇒ "builtin"。
func withTransport(meta Meta) Meta {
	if meta.Transport == "" {
		meta.Transport = TransportBuiltin
	}
	return meta
}

// LookupAction 查动作本体，**不管启停**（引擎要区分「没装」与「停用」两种错误文案）。
func (r *Registry) LookupAction(pluginID, actionID string) (Action, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	action, ok := r.actions[actionKey(pluginID, actionID)]
	return action, ok
}

// Plugins 全部插件元信息（按 ID 排序，保证输出稳定）。
func (r *Registry) Plugins() []Meta {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Meta, 0, len(r.plugins))
	for _, p := range r.plugins {
		out = append(out, withTransport(p.Meta()))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Catalog 完整清单（设置页 / 规则编辑器一份数据）。
func (r *Registry) Catalog() []CatalogItem {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]CatalogItem, 0, len(r.plugins))
	for _, p := range r.plugins {
		meta := withTransport(p.Meta())
		item := CatalogItem{
			Meta:     meta,
			Enabled:  r.enabled[meta.ID],
			Sections: p.SettingsSections(),
		}
		for _, action := range p.Actions() {
			item.Actions = append(item.Actions, ActionMeta{
				PluginID:   meta.ID,
				PluginName: meta.Name,
				ActionID:   action.ID(),
				Label:      action.Label(),
				Fields:     action.Fields(),
				Enabled:    r.enabled[meta.ID],
			})
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// EntryProcessors 全部**已启用**插件的阅读期处理器（按插件 ID 排序，顺序稳定）。
func (r *Registry) EntryProcessors() []EntryProcessor {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []EntryProcessor
	ids := make([]string, 0, len(r.caps))
	for id := range r.caps {
		if !r.enabled[id] {
			continue
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		for _, entry := range r.caps[id] {
			if entry.key == CapabilityKeyEntryProcess && entry.processor != nil {
				out = append(out, entry.processor)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID() < out[j].ID() })
	return out
}

// Decorators 全部**已启用**插件的正文装饰器（按插件 ID 排序，顺序稳定）。
// 没实现 RenderDecorator 的插件跳过（装饰是可选能力，不该逼每个插件都写一遍）。
func (r *Registry) Decorators() []NamedDecorator {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ids := make([]string, 0, len(r.caps))
	for id := range r.caps {
		if !r.enabled[id] {
			continue
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]NamedDecorator, 0, len(ids))
	for _, id := range ids {
		for _, entry := range r.caps[id] {
			if entry.key == CapabilityKeyRenderDecorate && entry.decorator != nil {
				out = append(out, NamedDecorator{PluginID: id, Decorator: entry.decorator})
			}
		}
	}
	return out
}

// AllViews 全部**已启用**插件注册的视图（56-27；按 plugin id 排序、宿主注入 Plugin）。
// 清洗规则（丢一条就留一条 warn，插件作者的错要能在日志里查到）：
//   - kind 空 / 非法 ⇒ 降级成 declarative（视图还在，只是按宿主的方式画）；
//   - kind=custom 却没声明 ui:custom ⇒ 丢弃（自定义视图 = 沙箱 iframe 入口，权限绕不过去）；
//   - kind=custom 但 Entry 空 ⇒ 丢弃（装了也打不开）；
//   - 没 id / 同插件内 id 重复 ⇒ 丢弃。
func (r *Registry) AllViews() []View {
	type pluginViews struct {
		items []View
		// customAllowed 该插件是否声明了 ui:custom（在锁内取，免得注册/停用并发时读到半截）
		customAllowed bool
		// permissions 该插件声明的全部权限（注入给沙箱 bridge，缺了 data 之类会 permission denied）
		permissions []string
	}
	r.mu.RLock()
	ids := make([]string, 0, len(r.plugins))
	raw := make(map[string]pluginViews, len(r.plugins))
	for id, p := range r.plugins {
		if !r.enabled[id] {
			continue
		}
		provider, ok := p.(ViewProvider)
		if !ok {
			continue
		}
		ids = append(ids, id)
		meta := withTransport(p.Meta())
		raw[id] = pluginViews{
			items:         provider.Views(),
			customAllowed: DeclaresPermission(meta, PermissionUICustom),
			permissions:   normalizeRequirePermissions(meta.Permissions),
		}
	}
	r.mu.RUnlock()

	sort.Strings(ids)
	out := make([]View, 0, len(ids))
	for _, id := range ids {
		entry := raw[id]
		out = append(out, sanitizeViews(id, entry.items, entry.customAllowed, entry.permissions)...)
	}
	return out
}

// sanitizeViews 清洗一个插件注册的视图并注入归属插件。
func sanitizeViews(pluginID string, items []View, customAllowed bool, permissions []string) []View {
	out := make([]View, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		key := strings.TrimSpace(item.ID)
		reason := ""
		switch strings.TrimSpace(item.Kind) {
		case "", ViewKindDeclarative:
			item.Kind = ViewKindDeclarative
		case ViewKindCustom:
			item.Kind = ViewKindCustom
			// custom 的两种丢法：没权限（想绕过 /ui/ 门禁）、没入口（装了也打不开）
			if !customAllowed {
				reason = "custom view without ui:custom"
			} else if strings.TrimSpace(item.Entry) == "" {
				reason = "custom view without entry"
			}
		default:
			// 未知 kind 不丢视图，只降级：插件可能写的是未来形态，先按宿主会的画
			item.Kind = ViewKindDeclarative
		}
		if reason == "" && (key == "" || seen[key]) {
			reason = "empty id"
			if key != "" {
				reason = "duplicate id"
			}
		}
		if reason != "" {
			slog.Warn("plugin view dropped",
				"module", "plugin", "action", "sanitize", "resource", "view", "result", "dropped",
				"pluginId", pluginID, "id", item.ID, "kind", item.Kind, "reason", reason)
			continue
		}
		seen[key] = true
		// 归属插件与权限都由宿主注入，插件声明时不必（也不该）自己填。
		item.Plugin = pluginID
		// 注入的权限词必须是规范词（裁空白 + 去重 + 丢空串）：前端 bridge 用 new Set(permissions)
		// 精确匹配，带空白的原样词会让沙箱界面静默 permission denied。
		item.Permissions = normalizeRequirePermissions(permissions)
		out = append(out, item)
	}
	return out
}

// FetchClassifiers 全部**已启用**插件的抓取失败归类器。
func (r *Registry) FetchClassifiers() []FetchClassifier {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []FetchClassifier
	for _, p := range r.plugins {
		if !r.enabled[p.Meta().ID] {
			continue
		}
		out = append(out, p.FetchClassifiers()...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID() < out[j].ID() })
	return out
}

// PluginContributions 单个插件声明的界面贡献（已清洗；**不管启停** —— 设置页要能预览停用插件会加什么）。
// 没装 / 没实现 ContributionsProvider 都返回空。
func (r *Registry) PluginContributions(pluginID string) []Contribution {
	r.mu.RLock()
	p, ok := r.plugins[pluginID]
	var meta Meta
	if ok {
		meta = withTransport(p.Meta())
	}
	r.mu.RUnlock()
	if !ok {
		return nil
	}
	var items []Contribution
	if provider, ok := p.(ContributionsProvider); ok {
		items = provider.Contributions()
	}
	items = append(items, schemaContributions(pluginID, meta)...)
	return sanitizeContributions(pluginID, items,
		normalizeRequirePermissions(meta.Permissions), DeclaresPermission(meta, PermissionUICustom))
}

// schemaContributions 把插件 Meta.Settings 的 groups[].actions[] 归一成 settings.section 的
// Contribution，并执行 §3.4 的权限门：动作声明的 RequirePermissions 必须逐条落在词表内，
// 且（内置插件之外）必须是该插件 Meta.Permissions 的子集；任何一条不满足就丢弃该动作并留一条 warn。
//
// 内置插件是随二进制分发的可信代码，视为已授予其声明的动作权限；外部插件必须显式把用到的权限
// 写进 Meta.Permissions，否则对应动作不会出现在可调用列表里——即便被直接 invoke 也会在
// plugin_service.Invoke 的权限门处被再拒一次（双重保险）。
func schemaContributions(pluginID string, meta Meta) []Contribution {
	if meta.Settings == nil || len(meta.Settings.Groups) == 0 {
		return nil
	}
	granted := make(map[string]bool, len(meta.Permissions))
	for _, perm := range meta.Permissions {
		granted[strings.TrimSpace(perm)] = true
	}
	filtered := make([]SchemaGroup, 0, len(meta.Settings.Groups))
	for _, group := range meta.Settings.Groups {
		actions := make([]SchemaAction, 0, len(group.Actions))
		for _, action := range group.Actions {
			ok := true
			for _, perm := range normalizeRequirePermissions(action.Permissions) {
				if !IsValidPermission(perm) || (!meta.Builtin && !granted[perm]) {
					ok = false
					slog.Warn("plugin: drop settings action with ungranted permission",
						"plugin", pluginID, "group", group.ID, "action", action.ID, "permission", perm)
					break
				}
			}
			if ok {
				actions = append(actions, action)
			}
		}
		if len(actions) > 0 {
			filtered = append(filtered, SchemaGroup{ID: group.ID, Actions: actions})
		}
	}
	if len(filtered) == 0 {
		return nil
	}
	return SchemaActionsToContributions(pluginID, filtered)
}

// AllContributions 全部**已启用**插件贡献的界面项，按 surface 分组。
// 组内按插件 id 排序（稳定输出，前端不会因 map 迭代顺序跳位）；没有贡献时返回空 map（不是 nil）。
func (r *Registry) AllContributions() map[Surface][]Contribution {
	type pluginContribs struct {
		items []Contribution
		// permissions 该插件声明的全部权限（注入给沙箱 bridge；富面板 bridge 靠它放行 network/data）
		permissions []string
		// customAllowed 该插件是否声明了 ui:custom（富面板 Page 的前置条件）
		customAllowed bool
	}
	ids := make([]string, 0, 4)
	raw := make(map[string]pluginContribs, 4)
	r.mu.RLock()
	for id, p := range r.plugins {
		if !r.enabled[id] {
			continue
		}
		meta := withTransport(p.Meta())
		var items []Contribution
		if provider, ok := p.(ContributionsProvider); ok {
			items = provider.Contributions()
		}
		items = append(items, schemaContributions(id, meta)...)
		ids = append(ids, id)
		raw[id] = pluginContribs{
			items:         items,
			permissions:   normalizeRequirePermissions(meta.Permissions),
			customAllowed: DeclaresPermission(meta, PermissionUICustom),
		}
	}
	r.mu.RUnlock()

	sort.Strings(ids)
	out := make(map[Surface][]Contribution, len(ids))
	for _, id := range ids {
		entry := raw[id]
		for _, item := range sanitizeContributions(id, entry.items, entry.permissions, entry.customAllowed) {
			out[item.Surface] = append(out[item.Surface], item)
		}
	}
	return out
}

// sanitizeContributions 清掉插件写错的界面项：未知 surface / 没 action（富面板改为校验 page）/
// 没 id / 同 surface 内 id 重复。
// 富面板（声明了 Page）：surface 只能是富面板挂点（entry.detail.footer /
// settings.section / feed.edit）且插件声明了 ui:custom，否则丢弃 —— 防止把 iframe
// 面板塞进按钮 / 右键菜单。Page 还必须是安全的相对路径（不许绝对路径、不许 ../ 穿越、
// 不许带协议）。没声明 Page 的旧贡献行为不变。
// permissions / customAllowed 由调用方在锁内从插件 Meta 取出传入。
// 丢弃一律留一条 warn（插件作者的错要能在日志里查到，不能静默少一个按钮）。
// isPanelSurface 允许带 Page 的挂点：详情页脚、设置分区、订阅编辑弹窗，以及新增的
// 添加来源入口、阅读器侧栏、详情页侧栏（沙箱 HTML 面板）。
// view.toolbar 是 app 级动作挂点，前端只渲染 action、不承载 iframe，故不在此列。
func isPanelSurface(surface Surface) bool {
	switch surface {
	case SurfaceEntryDetailFooter, SurfaceSettingsSection, SurfaceFeedEdit,
		SurfaceAddFeedSource, SurfaceReaderSidebar, SurfaceEntryDetailSidebar:
		return true
	default:
		return false
	}
}

// safePanelPage Page 是相对 /api/plugins/:id/ui/ 的 HTML 入口：必须相对、不带协议、
// 不许出现 ".."/"~"/反斜杠或 URL 编码的 "%2e"（防目录穿越到插件目录之外）。
func safePanelPage(page string) bool {
	p := strings.TrimSpace(page)
	if p == "" {
		return false
	}
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, "\\") || strings.HasPrefix(p, "~") {
		return false
	}
	if strings.Contains(p, "\\") || strings.Contains(p, "://") {
		return false
	}
	lower := strings.ToLower(p)
	if strings.Contains(lower, "%2e") || strings.Contains(lower, "%2f") || strings.Contains(lower, "%5c") {
		return false
	}
	for _, segment := range strings.Split(p, "/") {
		if segment == ".." {
			return false
		}
	}
	return true
}

func sanitizeContributions(pluginID string, items []Contribution, permissions []string, customAllowed bool) []Contribution {
	out := make([]Contribution, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		key := string(item.Surface) + "|" + item.ID
		hasPage := strings.TrimSpace(item.Page) != ""
		reason := ""
		switch {
		case !IsSupportedSurface(item.Surface):
			reason = "unsupported surface"
		case strings.TrimSpace(item.ID) == "":
			reason = "empty id"
		// feed.edit / folder.edit 是订阅与文件夹编辑弹窗的「来自插件」挂点：feed.edit 接受
		// Page 沙箱面板或 Panel 声明式面板；folder.edit 只接受 Panel 声明式面板。
		// 不带 Page/Panel 的动作类贡献在此丢弃并留 warn —— 不能静默保留成前端不渲染的死项。
		case item.Surface == SurfaceFeedEdit && !hasPage && !item.Panel:
			reason = "feed.edit contribution requires page or panel"
		case item.Surface == SurfaceFolderEdit && !item.Panel:
			reason = "folder.edit contribution requires panel"
		case hasPage && !isPanelSurface(item.Surface):
			reason = "page on non-panel surface"
		case hasPage && !safePanelPage(item.Page):
			reason = "unsafe page path"
		case hasPage && !customAllowed:
			reason = "page without ui:custom"
		case item.Panel && item.Surface != SurfaceSettingsSection &&
			item.Surface != SurfaceFeedEdit && item.Surface != SurfaceFolderEdit:
			reason = "panel on unsupported surface"
		case item.Panel && hasPage:
			reason = "panel cannot have page"
		case !hasPage && strings.TrimSpace(item.Action) == "":
			// 富面板不带 Action（点不到动作，直接渲染面板）；其它挂点仍必须有 action。
			reason = "empty action"
		case seen[key]:
			reason = "duplicate id in surface"
		}
		if reason != "" {
			slog.Warn("plugin contribution dropped",
				"module", "plugin", "action", "sanitize", "resource", "contribution", "result", "dropped",
				"pluginId", pluginID, "id", item.ID, "surface", string(item.Surface), "reason", reason)
			continue
		}
		seen[key] = true
		if item.Selection == "" {
			item.Selection = SelectionNone
		}
		// 归属插件与权限都由宿主注入，插件声明时不必（也不该）自己填。
		item.Plugin = pluginID
		// 注入的权限词必须是规范词（裁空白 + 去重 + 丢空串）：前端 bridge 用 new Set(permissions)
		// 精确匹配，带空白的原样词会让沙箱面板静默 permission denied。
		item.Permissions = normalizeRequirePermissions(permissions)
		out = append(out, item)
	}
	return out
}
