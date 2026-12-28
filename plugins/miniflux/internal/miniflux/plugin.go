// Package miniflux Miniflux 官方同步源插件的插件装配层：Meta / Provider / 能力登记 / 设置动作。
package miniflux

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

// 包级装配状态：main.go 在装配期用 Configure 填入宿主通道与设置存储；测试直接 New 注入 fake。
var (
	sharedHost  netClient
	sharedStore plugin.SettingsStore
	sharedData  dataStore
)

// Configure 装宿主通道、设置存储与数据通道（sdk.Serve 经 SettingsReceiver 调一次）。
func Configure(host netClient, store plugin.SettingsStore, data ...dataStore) {
	sharedHost = host
	sharedStore = store
	if len(data) > 0 {
		sharedData = data[0]
	}
}

// New 造插件实例（测试注入 fake doer、store 与 data）。
func New(doer netClient, store plugin.SettingsStore, data ...dataStore) *Plugin {
	p := &Plugin{doer: doer, store: store}
	if len(data) > 0 {
		p.data = data[0]
	}
	return p
}

// Plugin Miniflux 同步源插件。
type Plugin struct {
	doer  netClient
	store plugin.SettingsStore
	data  dataStore

	// noBatchStarred 记住该服务器不支持批量 starred（<2.3.2），避免每次回写都先试一次批量再回退。
	noBatchStarred bool
}

// 编译期确认扩展点实现。
var (
	_ plugin.Plugin             = (*Plugin)(nil)
	_ plugin.ProviderProvider   = (*Plugin)(nil)
	_ plugin.CapabilityProvider = (*Plugin)(nil)
	_ plugin.Invoker            = testConnectionAction{}
	_ plugin.ActionTester       = testConnectionAction{}
	_ plugin.Invoker            = convertToLocalAction{}
)

func (Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:          "miniflux",
		Name:        "Miniflux适配",
		Description: "把 Miniflux 实例的订阅与条目双向同步到 Krss：拉取订阅与条目，回写已读/未读与星标，并支持在 Krss 侧新建、修改、删除订阅；也可将托管订阅脱离为普通本地 RSS 订阅（仅解除 Krss 侧同步托管，不取消 Miniflux 里的订阅）。",
		Version:     "0.2.0",
		Icon:        "miniflux",
		Builtin:     false,
		Permissions: []string{plugin.PermissionNetwork, plugin.PermissionSyncSource},
		Network: &plugin.NetworkConfig{
			Hosts:          []string{"*"},
			RequestHeaders: []string{"x-auth-token"},
		},
	}
}

// Providers 声明本插件提供 sync.source 类目的 Miniflux 实现。
func (Plugin) Providers() []plugin.ProviderDescriptor {
	return []plugin.ProviderDescriptor{{
		Kind:  plugin.PermissionSyncSource,
		ID:    "miniflux",
		Label: "Miniflux适配",
	}}
}

// RegisterCapabilities 登记 sync.source 能力（key 与权限词同名），宿主按 key 派发 pull/push。
func (p *Plugin) RegisterCapabilities(_ context.Context, r *plugin.CapabilityRegistrar) error {
	return r.Register(plugin.CapabilityKeySyncSource, p.handleSync)
}

// Actions 对外动作：设置页 testConnection（测试连接）与订阅右键的 convertToLocal（转换为本地订阅）。
// convertToLocal 只返回通用 hostOps（feed.convertToLocal），由宿主校验归属并做本地事务；插件不访问远端。
func (p *Plugin) Actions() []plugin.Action {
	return []plugin.Action{testConnectionAction{p: p}, convertToLocalAction{}}
}

func (Plugin) SettingsSections() []plugin.SettingsSection { return nil }
func (Plugin) EntryProcessors() []plugin.EntryProcessor   { return nil }
func (Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// settings 插件自己的设置助手（键 plugin.miniflux.serverUrl / apiToken）。
func (p *Plugin) settings() plugin.Settings {
	return plugin.Settings{PluginID: "miniflux", Store: p.store}
}

// client 取设置并造 API 客户端；缺配置 / 宿主通道不可用直接报错（不泄露 token）。
func (p *Plugin) client(ctx context.Context) (*Client, error) {
	store := p.store
	if store == nil {
		store = sharedStore
	}
	settings := plugin.Settings{PluginID: "miniflux", Store: store}
	base := strings.TrimSpace(settings.Get(ctx, "serverUrl"))
	token := strings.TrimSpace(settings.Get(ctx, "apiToken"))
	if base == "" || token == "" {
		return nil, errors.New("请先填写 Miniflux 服务器地址与 API Token")
	}
	host := p.doer
	if host == nil {
		host = sharedHost
	}
	if host == nil {
		return nil, errors.New("宿主网络通道不可用")
	}
	return NewClient(host, base, token), nil
}

// handleSync 通用能力派发入口：载荷是不透明 JSON（SyncRequest），按 op 分发 pull/push 与订阅写操作。
func (p *Plugin) handleSync(ctx context.Context, req plugin.CapabilityRequest) (result plugin.CapabilityResult, err error) {
	var in plugin.SyncRequest
	defer func() {
		if r := recover(); r != nil {
			resp := plugin.SyncResponse{Op: in.Op}
			resp.Error = syncError(plugin.SyncErrorCodeUpstream, "插件内部错误: "+fmt.Sprint(r), 0, false)
			raw, _ := json.Marshal(resp)
			result = plugin.CapabilityResult{Payload: raw}
			err = nil
		}
	}()

	if len(req.Payload) > 0 {
		if err := json.Unmarshal(req.Payload, &in); err != nil {
			return plugin.CapabilityResult{}, fmt.Errorf("解析同步请求失败: %w", err)
		}
	}
	resp := plugin.SyncResponse{Op: in.Op}
	switch in.Op {
	case plugin.SyncOpPull:
		pull, err := p.Pull(ctx, in.Cursor, in.IconHashes)
		if err != nil {
			return plugin.CapabilityResult{}, err
		}
		resp.Pull = pull
	case plugin.SyncOpPush:
		push, err := p.Push(ctx, in.Changes)
		if err != nil {
			return plugin.CapabilityResult{}, err
		}
		resp.Push = push
	case plugin.SyncOpFeedCreate:
		p.handleFeedCreate(ctx, &in, &resp)
	case plugin.SyncOpFeedUpdate:
		p.handleFeedUpdate(ctx, &in, &resp)
	case plugin.SyncOpFeedDelete:
		p.handleFeedDelete(ctx, &in, &resp)
	default:
		return plugin.CapabilityResult{}, fmt.Errorf("未知同步操作：%s", in.Op)
	}
	raw, _ := json.Marshal(resp)
	return plugin.CapabilityResult{Payload: raw}, nil
}

// ---- 设置页动作：测试连接 ----

type testConnectionAction struct{ p *Plugin }

func (testConnectionAction) ID() string    { return "testConnection" }
func (testConnectionAction) Label() string { return "测试连接" }
func (testConnectionAction) Fields() []plugin.Field {
	return nil
}

// Execute 仅满足 plugin.Action 接口；该动作只由设置页直调。
func (a testConnectionAction) Execute(context.Context, plugin.ActionRequest) error {
	return errors.New("该动作仅用于设置页直调，不能配进自动化规则")
}

// Invoke 调 GET /v1/me 验证连通性；401 报「API Token 无效」，其他给出明确错误。
func (a testConnectionAction) Invoke(ctx context.Context, _ plugin.InvokeRequest) (plugin.InvokeResult, error) {
	client, err := a.p.client(ctx)
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	me, err := client.Me(ctx)
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.TokenInvalid {
			return plugin.InvokeResult{}, errors.New("API Token 无效")
		}
		return plugin.InvokeResult{}, err
	}
	message := fmt.Sprintf("已连接：%s", me.Username)
	// 版本端点缺失/报错时不阻断连通性判定，只回账号名。
	if ver, verErr := client.Version(ctx); verErr == nil && strings.TrimSpace(ver.Version) != "" {
		message += "（版本 " + ver.Version + "）"
	}
	return plugin.InvokeResult{
		Kind:    plugin.ResultKindInline,
		Message: message,
		Level:   "success",
	}, nil
}

// Test 兼容 /actions/testConnection/test 旧按钮路径。
func (a testConnectionAction) Test(ctx context.Context) error {
	_, err := a.Invoke(ctx, plugin.InvokeRequest{})
	return err
}

// ---- 订阅右键动作：转换为本地订阅（只声明 hostOps，不动远端） ----

type convertToLocalAction struct{}

func (convertToLocalAction) ID() string    { return "convertToLocal" }
func (convertToLocalAction) Label() string { return "转换为订阅" }
func (convertToLocalAction) Fields() []plugin.Field {
	return nil
}

// Execute 仅满足 plugin.Action 接口；该动作只由订阅右键菜单直调。
func (convertToLocalAction) Execute(context.Context, plugin.ActionRequest) error {
	return errors.New("该动作仅用于订阅右键菜单，不能配进自动化规则")
}

// Invoke 把单个选中订阅映射为通用 hostOps（feed.convertToLocal）。
// 插件不发远端请求、不取消 Miniflux 订阅；实际脱离（本地事务 + durable exclusion）由宿主执行。
func (convertToLocalAction) Invoke(_ context.Context, req plugin.InvokeRequest) (plugin.InvokeResult, error) {
	if len(req.Selection.FeedIDs) != 1 || req.Selection.FeedIDs[0] <= 0 {
		return plugin.InvokeResult{}, errors.New("请选择一个订阅")
	}
	payload, err := json.Marshal(map[string]any{
		"ops": []map[string]any{{
			"op":     "feed.convertToLocal",
			"feedId": req.Selection.FeedIDs[0],
		}},
	})
	if err != nil {
		return plugin.InvokeResult{}, fmt.Errorf("构造转换请求失败: %w", err)
	}
	return plugin.InvokeResult{
		Kind:    plugin.ResultKindHostOps,
		Payload: payload,
		Message: "已转换为本地订阅",
		Level:   "success",
	}, nil
}
