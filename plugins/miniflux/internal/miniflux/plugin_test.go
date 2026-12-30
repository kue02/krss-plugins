package miniflux_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"testing"

	"github.com/kue02/krss-plugins/plugins/miniflux/internal/miniflux"
	"github.com/kue02/krss/sdk/plugin"

	"github.com/stretchr/testify/require"
)

// TestPlugin_ProviderDescriptor 注册 sync.source 类目的 Miniflux Provider。
func TestPlugin_ProviderDescriptor(t *testing.T) {
	p, _ := newHarness(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{}`)) })
	providers := p.Providers()
	require.Len(t, providers, 1)
	require.Equal(t, plugin.PermissionSyncSource, providers[0].Kind)
	require.Equal(t, "miniflux", providers[0].ID)
	require.Equal(t, "Miniflux适配", providers[0].Label)
}

// TestPlugin_RegistersSyncSourceCapability 登记 sync.source 能力 key，可派发 pull/push。
func TestPlugin_RegistersSyncSourceCapability(t *testing.T) {
	p, _ := newHarness(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/entries" {
			w.Write([]byte(entriesResponse()))
			return
		}
		w.Write([]byte(`[]`))
	})
	ctx := context.Background()
	host, err := plugin.NewCapabilityHost(ctx, p, "miniflux")
	require.NoError(t, err)
	require.Contains(t, host.Keys(), plugin.CapabilityKeySyncSource)

	// pull 派发
	pullPayload, _ := json.Marshal(plugin.SyncRequest{Op: plugin.SyncOpPull})
	res, err := host.Dispatch(ctx, plugin.CapabilityRequest{
		Key:     plugin.CapabilityKeySyncSource,
		Payload: pullPayload,
	})
	require.NoError(t, err)
	var out plugin.SyncResponse
	require.NoError(t, json.Unmarshal(res.Payload, &out))
	require.Equal(t, plugin.SyncOpPull, out.Op)
	require.NotNil(t, out.Pull)

	// push 派发
	pushPayload, _ := json.Marshal(plugin.SyncRequest{
		Op:      plugin.SyncOpPush,
		Changes: []plugin.SyncChange{{EntryKey: "1", Action: plugin.SyncActionRead}},
	})
	res2, err := host.Dispatch(ctx, plugin.CapabilityRequest{
		Key:     plugin.CapabilityKeySyncSource,
		Payload: pushPayload,
	})
	require.NoError(t, err)
	var out2 plugin.SyncResponse
	require.NoError(t, json.Unmarshal(res2.Payload, &out2))
	require.Equal(t, plugin.SyncOpPush, out2.Op)
	require.NotNil(t, out2.Push)
}

// TestPlugin_UnknownOpRejected 未知 op 报错。
func TestPlugin_UnknownOpRejected(t *testing.T) {
	p, _ := newHarness(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{}`)) })
	host, _ := plugin.NewCapabilityHost(context.Background(), p, "miniflux")
	payload, _ := json.Marshal(plugin.SyncRequest{Op: "explode"})
	_, err := host.Dispatch(context.Background(), plugin.CapabilityRequest{
		Key:     plugin.CapabilityKeySyncSource,
		Payload: payload,
	})
	require.Error(t, err)
}

func testAction(t *testing.T, p *miniflux.Plugin) plugin.Action {
	t.Helper()
	for _, a := range p.Actions() {
		if a.ID() == "testConnection" {
			return a
		}
	}
	t.Fatal("缺少 testConnection 动作")
	return nil
}

// TestTestConnection_Success GET /v1/me 成功，返回账号与版本信息。
func TestTestConnection_Success(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/me":
			w.Write([]byte(`{"username":"admin","is_admin":true,"language":"zh_CN"}`))
		case "/v1/version":
			w.Write([]byte(`{"version":"2.3.2"}`))
		}
	}
	p, _ := newHarness(t, handler)
	action := testAction(t, p)
	invoker, ok := action.(plugin.Invoker)
	require.True(t, ok)

	res, err := invoker.Invoke(context.Background(), plugin.InvokeRequest{})
	require.NoError(t, err)
	require.Equal(t, plugin.ResultKindInline, res.Kind)
	require.Contains(t, res.Message, "admin")
	require.Contains(t, res.Message, "2.3.2")
}

// TestTestConnection_VersionOptional 版本端点不可用时不阻断连通性判定，只回账号名。
func TestTestConnection_VersionOptional(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/me" {
			w.Write([]byte(`{"username":"admin"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}
	p, _ := newHarness(t, handler)
	res, err := testAction(t, p).(plugin.Invoker).Invoke(context.Background(), plugin.InvokeRequest{})
	require.NoError(t, err)
	require.Contains(t, res.Message, "admin")
	require.NotContains(t, res.Message, "版本")
}

// TestTestConnection_Unauthorized 401 报「API Token 无效」。
func TestTestConnection_Unauthorized(t *testing.T) {
	handler := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error_message":"access unauthorized"}`))
	}
	p, _ := newHarness(t, handler)
	action := testAction(t, p)
	_, err := action.(plugin.Invoker).Invoke(context.Background(), plugin.InvokeRequest{})
	require.Error(t, err)
	require.Contains(t, err.Error(), "API Token 无效")
}

// TestTestConnection_Forbidden 403 同样明确报错（不冒充 token 无效）。
func TestTestConnection_Forbidden(t *testing.T) {
	handler := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error_message":"access forbidden"}`))
	}
	p, _ := newHarness(t, handler)
	action := testAction(t, p)
	_, err := action.(plugin.Invoker).Invoke(context.Background(), plugin.InvokeRequest{})
	require.Error(t, err)
	require.NotContains(t, err.Error(), "API Token 无效")
}

// TestTestConnection_MissingSettings 缺配置明确报错，不发请求。
func TestTestConnection_MissingSettings(t *testing.T) {
	p := miniflux.New(nil, &fakeStore{})
	action := testAction(t, p)
	_, err := action.(plugin.Invoker).Invoke(context.Background(), plugin.InvokeRequest{})
	require.Error(t, err)
	require.Contains(t, err.Error(), "API Token")
}

// TestPlugin_MetaAndManifestNameAndVersion 插件改名 Miniflux适配 / Miniflux Adapter；
// 0.0.1 新增轻量订阅元数据同步（op=feeds / sync.metadataSync），SDK 0.1.6；
// 0.0.2 声明 credentialSiteFrom 并接入统一站点凭证。
func TestPlugin_MetaAndManifestNameAndVersion(t *testing.T) {
	p, _ := newHarness(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{}`)) })
	meta := p.Meta()
	require.Equal(t, "miniflux", meta.ID)
	require.Equal(t, "Miniflux适配", meta.Name)
	require.Equal(t, "0.0.2", meta.Version)

	raw, err := os.ReadFile("../../plugin.json")
	require.NoError(t, err)
	var manifest struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Title struct {
			T string `json:"$t"`
		} `json:"title"`
		Version       string                       `json:"version"`
		SDKVersion    string                       `json:"sdkVersion"`
		I18n          map[string]map[string]string `json:"i18n"`
		Contributions []struct {
			ID      string `json:"id"`
			Surface string `json:"surface"`
			Action  string `json:"action"`
		} `json:"contributions"`
		Sync struct {
			MetadataSync bool `json:"metadataSync"`
			FeedFields   []struct {
				ID       string   `json:"id"`
				Label    string   `json:"label"`
				Type     string   `json:"type"`
				Help     string   `json:"help"`
				Contexts []string `json:"contexts"`
			} `json:"feedFields"`
		} `json:"sync"`
	}
	require.NoError(t, json.Unmarshal(raw, &manifest))
	require.Equal(t, "miniflux", manifest.ID, "插件 id 不变，设置/授权/映射不丢")
	require.Equal(t, "Miniflux适配", manifest.Name)
	require.Equal(t, "0.0.2", manifest.Version)
	require.Equal(t, "0.1.7", manifest.SDKVersion)
	require.True(t, manifest.Sync.MetadataSync, "必须声明 sync.metadataSync 以支持 op=feeds")
	require.Equal(t, "Miniflux适配", manifest.I18n["zh"]["title"])
	require.Equal(t, "Miniflux Adapter", manifest.I18n["en"]["title"])
	require.Empty(t, manifest.Contributions, "转换入口已收敛为宿主原生，插件不得再声明 feed.contextmenu 贡献")

	wantIDs := []string{
		"scraper_rules", "blocklist_rules", "keeplist_rules", "rewrite_rules",
		"block_filter_entry_rules", "keep_filter_entry_rules", "urlrewrite_rules",
	}
	wantLabels := []string{
		"采集规则", "正则屏蔽规则", "正则保留规则", "内容重写规则",
		"条目屏蔽规则（表达式）", "条目保留规则（表达式）", "URL 重写规则",
	}
	require.Len(t, manifest.Sync.FeedFields, len(wantIDs))
	for i, field := range manifest.Sync.FeedFields {
		require.Equal(t, wantIDs[i], field.ID, "feedFields 顺序与 id 必须和代码一致")
		require.Equal(t, wantLabels[i], field.Label)
		require.Equal(t, "textarea", field.Type)
		require.Equal(t, []string{"edit"}, field.Contexts)
		require.Contains(t, field.Help, field.ID)
		require.Contains(t, field.Help, "原样提交、不在 Krss 执行")
	}
}

// TestPlugin_RegistryEntry 商店清单里 miniflux 条目版本/SDK 与四平台产物与 manifest 一致。
func TestPlugin_RegistryEntry(t *testing.T) {
	raw, err := os.ReadFile("../../../../registry.json")
	require.NoError(t, err)
	var registry struct {
		Plugins []struct {
			ID         string `json:"id"`
			Version    string `json:"version"`
			SDKVersion string `json:"sdkVersion"`
			Platforms  map[string]struct {
				URL    string `json:"url"`
				SHA256 string `json:"sha256"`
				Size   int64  `json:"size"`
			} `json:"platforms"`
		} `json:"plugins"`
	}
	require.NoError(t, json.Unmarshal(raw, &registry))

	var entry *struct {
		ID         string `json:"id"`
		Version    string `json:"version"`
		SDKVersion string `json:"sdkVersion"`
		Platforms  map[string]struct {
			URL    string `json:"url"`
			SHA256 string `json:"sha256"`
			Size   int64  `json:"size"`
		} `json:"platforms"`
	}
	for i := range registry.Plugins {
		if registry.Plugins[i].ID == "miniflux" {
			entry = &registry.Plugins[i]
			break
		}
	}
	require.NotNil(t, entry, "registry 必须包含 miniflux 条目")
	require.Equal(t, "0.0.2", entry.Version)
	require.Equal(t, "0.1.7", entry.SDKVersion)

	wantPlatforms := []string{"darwin-amd64", "darwin-arm64", "linux-amd64", "linux-arm64"}
	require.Len(t, entry.Platforms, len(wantPlatforms))
	for _, p := range wantPlatforms {
		platform, ok := entry.Platforms[p]
		require.True(t, ok, "缺少平台 %s", p)
		require.Contains(t, platform.URL, "miniflux-0.0.2-")
		require.NotEmpty(t, platform.SHA256)
		require.Greater(t, platform.Size, int64(0))
	}
}

// TestPlugin_NoConversionActionOrContribution 插件只保留 testConnection；
// 不再暴露 convertToLocal 动作，也不声明 feed.contextmenu 贡献（避免宿主原生入口旁重复按钮）。
func TestPlugin_NoConversionActionOrContribution(t *testing.T) {
	p, _ := newHarness(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{}`)) })
	actions := p.Actions()
	require.Len(t, actions, 1)
	require.Equal(t, "testConnection", actions[0].ID())
	for _, action := range actions {
		require.NotEqual(t, "convertToLocal", action.ID())
	}

	raw, err := os.ReadFile("../../plugin.json")
	require.NoError(t, err)
	require.NotContains(t, string(raw), "feed.contextmenu")
	require.NotContains(t, string(raw), "convertToLocal")
}
