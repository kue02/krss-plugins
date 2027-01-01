package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/kue02/krss/sdk/model"
)

// 能力注册表（K0 · F3）。
//
// 三句话讲清这套机制：
//
//  1. 插件**主动注册**自己实现的能力（CapabilityProvider.RegisterCapabilities），
//     宿主按 key 派发（Registry.DispatchCapability）—— 宿主不认识「主题商店」这种功能，
//     只认识「theme.write」这种**设施**。
//  2. 能力词按**宿主设施**命名（theme.write / entries.read / settings.write…），
//     不按插件功能命名（不叫 theme-store.apply）：词表跟着宿主长，插件换了功能也不换词。
//  3. **声明不等于授权**：manifest 的 permissions 只是申请；给不给由宿主单独存
//     （granted_capabilities，默认关，插件页显式启用）。注册表只管「谁实现了什么」，
//     授权门在宿主 service 层，插件自己绕不过去。

// PermissionThemeWrite 声明「我要写宿主主题」（theme.write）。
//
// 首批新增的能力词。词表与授权存储是通用机制，以后加词只需要在这里加一行 + 宿主实现一个 handler。
const PermissionThemeWrite = "theme.write"

// 现有可选接口收进注册表后的 key。
//
// 它们不是权限词（宿主本来就会对每个启用插件调一遍），只是为了让「插件实现了什么」
// 在注册表里有唯一出处：EntryProcessors() / Decorators() 都从注册表派生，
// 不再各做一次类型断言。
const (
	CapabilityKeyEntryProcess   = "entry.process"
	CapabilityKeyRenderDecorate = "render.decorate"
)

// capabilityWords 可以经通用派发入口（POST /api/plugins/:id/capabilities/:key）调用的能力词。
//
// 必须是权限词表里的词（IsValidPermission），这样「声明 → 授权 → 派发」三步用同一套词；
// entry.process / render.decorate 这类内部 key 不在里面 —— 它们由宿主在固定时机调用，
// 不该被前端当成通用能力随便打。
var capabilityWords = map[string]bool{
	PermissionThemeWrite:        true,
	PermissionSyncSource:        true,
	PermissionTranslateText:     true,
	PermissionSummaryGenerate:   true,
	PermissionQualityJudge:      true,
	PermissionClassifyTag:       true,
	PermissionASRTranscribe:     true,
	PermissionNotifySend:        true,
	PermissionEmbeddingGenerate: true,
	PermissionMemoryContext:     true,
	PermissionFavoritesSync:     true,
	PermissionFavoritesWrite:    true,
	PermissionMCPTool:           true,
	PermissionSearchProvider:    true,
	PermissionCommentsProvider:  true,
	PermissionEntryCardDecorate: true,
}

// IsCapabilityWord 该词是不是一个「按 key 派发」的能力词。
func IsCapabilityWord(key string) bool { return capabilityWords[key] }

// CapabilityWords 全部可派发能力词（排序，供插件页 / 契约测试枚举）。
func CapabilityWords() []string {
	out := make([]string, 0, len(capabilityWords))
	for key := range capabilityWords {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

var (
	// ErrCapabilityUnknown 宿主按 key 派发时，插件没有注册这个 key。
	ErrCapabilityUnknown = errors.New("plugin: 插件没有实现这个能力")
	// ErrCapabilityDuplicate 同一个插件把同一个 key 注册了两次。
	ErrCapabilityDuplicate = errors.New("plugin: 能力重复注册")
)

// CapabilityRequest 一次能力调用的入参。Payload 是不透明 JSON（宿主不解释）。
type CapabilityRequest struct {
	// PluginID 由宿主注入（外部插件经 socket 调用时由 SDK 注入），插件自己填不了别人的 id。
	PluginID string          `json:"pluginId,omitempty"`
	Key      string          `json:"key"`
	Payload  json.RawMessage `json:"payload,omitempty"`
	// Chain 插件间互调链状态（跨跳传递）；单跳派发 / 旧插件缺省为 nil。
	Chain *InteropChain `json:"chain,omitempty"`
}

// CapabilityResult 一次能力调用的出参。Payload 同样不透明。
type CapabilityResult struct {
	Payload json.RawMessage `json:"payload,omitempty"`
	// ErrorCode 结构化错误码（四码名单 plugin.ValidErrorCode 内；空 = 无错误码）。
	// 能力派发链的通用载体：外部轨经既有 /capabilities 报文自动透传；未知码由适配器在边界拒绝，
	// 不冒充合法码。注意：翻译 / 收藏 / 同步等既有契约的响应体有各自的错误形状（TranslateResponse /
	// FavoriteError / SyncError），该字段只做派发链上的附加引导码，不替代契约自身的错误对象。
	ErrorCode string `json:"errorCode,omitempty"`
}

// CapabilityHandler 一个能力实现。
type CapabilityHandler func(ctx context.Context, req CapabilityRequest) (CapabilityResult, error)

// CapabilityRegistrar 插件注册能力用的登记簿（一次注册一个插件）。
type CapabilityRegistrar struct {
	pluginID string
	entries  []capabilityEntry
	seen     map[string]bool
}

type capabilityEntry struct {
	key       string
	handler   CapabilityHandler
	processor EntryProcessor
	decorator RenderDecorator
}

func newCapabilityRegistrar(pluginID string) *CapabilityRegistrar {
	return &CapabilityRegistrar{pluginID: pluginID, seen: make(map[string]bool)}
}

// Register 登记一个能力实现。key 不能为空、不能重复；handler 不能为 nil。
// 注册表只管「谁实现了什么」：key 是内置词还是自定义命名空间 key、声明 / 授权门禁都在
// 宿主 service 层与契约自检那里把关（与本文件头部的模型一致）。
func (r *CapabilityRegistrar) Register(key string, handler CapabilityHandler) error {
	if r == nil {
		return errors.New("plugin: CapabilityRegistrar 为 nil")
	}
	if key == "" {
		return errors.New("plugin: 能力 key 不能为空")
	}
	if handler == nil {
		return fmt.Errorf("plugin: 能力 %q 的 handler 不能为 nil", key)
	}
	if r.seen[key] {
		return fmt.Errorf("%w: %s", ErrCapabilityDuplicate, key)
	}
	r.seen[key] = true
	r.entries = append(r.entries, capabilityEntry{key: key, handler: handler})
	return nil
}

// Keys 这个插件已登记的能力 key（登记顺序）。
func (r *CapabilityRegistrar) Keys() []string {
	if r == nil {
		return nil
	}
	out := make([]string, 0, len(r.entries))
	for _, entry := range r.entries {
		out = append(out, entry.key)
	}
	return out
}

// registerInternal 登记一个宿主内部能力（EntryProcessor / RenderDecorator 这类「固定时机调用」的）。
// 与 Register 的区别：同一个 key 可以有多条（一个插件可以注册好几个阅读期处理器），
// 且它们不经通用派发入口，只供 EntryProcessors() / Decorators() 派生。
func (r *CapabilityRegistrar) registerInternal(entry capabilityEntry) {
	if r == nil || entry.key == "" || entry.handler == nil {
		return
	}
	r.entries = append(r.entries, entry)
}

// PluginID 正在登记的插件 id（外部插件侧由 SDK 注入宿主给的 id）。
func (r *CapabilityRegistrar) PluginID() string {
	if r == nil {
		return ""
	}
	return r.pluginID
}

// CapabilityProvider 可选接口：插件主动注册自己实现的能力。
//
// 内置插件由注册表在 Register 时调一次；外部插件由 SDK 在启动时调一次，
// 然后经 /meta 的 capabilities 报给宿主，宿主侧适配器再按同一份 key 注册 RPC handler。
// 两边用的是同一个接口 —— 插件作者写一遍，编进宿主或编成外部进程都能跑。
type CapabilityProvider interface {
	RegisterCapabilities(ctx context.Context, r *CapabilityRegistrar) error
}

// CapabilityDispatcher 可选接口：能力实现不在本进程、按 key 派发要走 RPC 的插件（外部插件适配器）。
// 注册表在 Register 时按 CapabilityKeys() 逐 key 登记一个转发的 handler ——
// 于是「谁实现了什么」在宿主侧仍然只有注册表一处出处，EntryProcessors() / Decorators() 照旧从它派生。
type CapabilityDispatcher interface {
	CapabilityKeys() []string
	DispatchCapability(ctx context.Context, req CapabilityRequest) (CapabilityResult, error)
}

// CapabilityHost 插件进程侧的能力宿主：启动时把插件主动登记的能力收成一张表，
// 供 SDK 的 POST /capabilities/<key> 路由按 key 派发（与宿主注册表同一套 key、同一份请求 / 响应结构）。
type CapabilityHost struct {
	pluginID string
	entries  []capabilityEntry
}

// NewCapabilityHost 收集 p 主动登记的能力。pluginID 是宿主给这个进程注入的插件 id
// （外部实例以 manifest 为准，由 SDK 从 KRSS_PLUGIN_ID 读）。
// p 没实现 CapabilityProvider 时返回空表（/capabilities/<key> 一律 404）。
// 实现 CommentProvider 的插件自动登记 comments.provider 能力 handler（插件作者无需手写
// RegisterCapabilities；见 comments.go）。
func NewCapabilityHost(ctx context.Context, p Plugin, pluginID string) (*CapabilityHost, error) {
	host := &CapabilityHost{pluginID: pluginID}
	registrar := newCapabilityRegistrar(pluginID)
	var regErrs []error
	if provider, ok := p.(CapabilityProvider); ok && provider != nil {
		if err := provider.RegisterCapabilities(ctx, registrar); err != nil {
			// 出错时仍把已经登记上的部分交回去：调用方要先判 err（serve.go 就是这么用的），
			// 契约测试则靠它把「登记失败」和「已登记的 key 有问题」一次报全，而不是只报第一条。
			regErrs = append(regErrs, err)
		}
	}
	// CommentProvider 自动登记 comments.provider：顶层 / 楼中楼拉取走同一能力派发。
	if cp, ok := p.(CommentProvider); ok && cp != nil {
		if err := registrar.Register(PermissionCommentsProvider, commentCapabilityHandler(cp)); err != nil {
			regErrs = append(regErrs, err)
		}
	}
	// FavoriteSourceProvider 自动登记 favorites.sync / favorites.write：拉取 / 范围 / 正文 / 公开账号走 sync，
	// 取消收藏 / 解析公开账号走 write（插件作者无需手写 CapabilityProvider；见 favorite_capability.go）。
	if fp, ok := p.(FavoriteSourceProvider); ok && fp != nil {
		if err := registrar.Register(PermissionFavoritesSync, favoriteSyncCapabilityHandler(fp)); err != nil {
			regErrs = append(regErrs, err)
		}
		if err := registrar.Register(PermissionFavoritesWrite, favoriteWriteCapabilityHandler(fp)); err != nil {
			regErrs = append(regErrs, err)
		}
	}
	host.entries = registrar.entries
	if len(regErrs) > 0 {
		return host, fmt.Errorf("plugin %s: 注册能力失败: %w", pluginID, errors.Join(regErrs...))
	}
	return host, nil
}

// PluginID 这个进程代表的插件 id。
func (h *CapabilityHost) PluginID() string {
	if h == nil {
		return ""
	}
	return h.pluginID
}

// Keys 已登记的能力 key（登记顺序）。
func (h *CapabilityHost) Keys() []string {
	if h == nil {
		return nil
	}
	out := make([]string, 0, len(h.entries))
	for _, entry := range h.entries {
		out = append(out, entry.key)
	}
	return out
}

// Dispatch 按 key 派发一次能力调用；未登记的 key ⇒ ErrCapabilityUnknown（SDK 回 404）。
func (h *CapabilityHost) Dispatch(ctx context.Context, req CapabilityRequest) (CapabilityResult, error) {
	if h == nil {
		return CapabilityResult{}, fmt.Errorf("%w: %s", ErrCapabilityUnknown, req.Key)
	}
	for _, entry := range h.entries {
		if entry.key == req.Key {
			if req.PluginID == "" {
				req.PluginID = h.pluginID
			}
			return entry.handler(ctx, req)
		}
	}
	return CapabilityResult{}, fmt.Errorf("%w: %s", ErrCapabilityUnknown, req.Key)
}

// entryProcessorCapability 把一个 EntryProcessor 包成能力实现。
func entryProcessorCapability(proc EntryProcessor) CapabilityHandler {
	return func(ctx context.Context, req CapabilityRequest) (CapabilityResult, error) {
		var payload struct {
			Feed  model.Feed  `json:"feed"`
			Entry model.Entry `json:"entry"`
		}
		if len(req.Payload) > 0 {
			if err := json.Unmarshal(req.Payload, &payload); err != nil {
				return CapabilityResult{}, fmt.Errorf("plugin: %s 载荷解析失败: %w", CapabilityKeyEntryProcess, err)
			}
		}
		if !proc.Matches(payload.Feed, payload.Entry) {
			return CapabilityResult{}, nil
		}
		out, err := proc.Process(ctx, payload.Entry)
		if err != nil {
			return CapabilityResult{}, err
		}
		raw, err := json.Marshal(out)
		if err != nil {
			return CapabilityResult{}, err
		}
		return CapabilityResult{Payload: raw}, nil
	}
}

// decoratorCapability 把一个 RenderDecorator 包成能力实现。
func decoratorCapability(decorator RenderDecorator) CapabilityHandler {
	return func(ctx context.Context, req CapabilityRequest) (CapabilityResult, error) {
		var payload DecorateRequest
		if len(req.Payload) > 0 {
			if err := json.Unmarshal(req.Payload, &payload); err != nil {
				return CapabilityResult{}, fmt.Errorf("plugin: %s 载荷解析失败: %w", CapabilityKeyRenderDecorate, err)
			}
		}
		items, err := decorator.Decorate(ctx, payload)
		if err != nil {
			return CapabilityResult{}, err
		}
		raw, err := json.Marshal(items)
		if err != nil {
			return CapabilityResult{}, err
		}
		return CapabilityResult{Payload: raw}, nil
	}
}
