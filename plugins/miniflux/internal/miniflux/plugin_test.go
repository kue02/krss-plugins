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

// TestPlugin_MetaAndManifestNameAndVersion 插件改名 Miniflux适配 / Miniflux Adapter，版本按 SemVer 升到 0.2.0。
func TestPlugin_MetaAndManifestNameAndVersion(t *testing.T) {
	p, _ := newHarness(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{}`)) })
	meta := p.Meta()
	require.Equal(t, "miniflux", meta.ID)
	require.Equal(t, "Miniflux适配", meta.Name)
	require.Equal(t, "0.2.0", meta.Version)

	raw, err := os.ReadFile("../../plugin.json")
	require.NoError(t, err)
	var manifest struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Title struct {
			T string `json:"$t"`
		} `json:"title"`
		Version       string                       `json:"version"`
		I18n          map[string]map[string]string `json:"i18n"`
		Contributions []struct {
			ID                 string   `json:"id"`
			Surface            string   `json:"surface"`
			Action             string   `json:"action"`
			Label              string   `json:"label"`
			Icon               string   `json:"icon"`
			Selection          string   `json:"selection"`
			MatchOwnerPlugin   bool     `json:"matchOwnerPlugin"`
			RequirePermissions []string `json:"requirePermissions"`
			Confirm            string   `json:"confirm"`
		} `json:"contributions"`
	}
	require.NoError(t, json.Unmarshal(raw, &manifest))
	require.Equal(t, "miniflux", manifest.ID, "插件 id 不变，设置/授权/映射不丢")
	require.Equal(t, "Miniflux适配", manifest.Name)
	require.Equal(t, "0.2.0", manifest.Version)
	require.Equal(t, "Miniflux适配", manifest.I18n["zh"]["title"])
	require.Equal(t, "Miniflux Adapter", manifest.I18n["en"]["title"])
	require.Len(t, manifest.Contributions, 1)
	c := manifest.Contributions[0]
	require.Equal(t, "convertToLocal", c.ID)
	require.Equal(t, "feed.contextmenu", c.Surface)
	require.Equal(t, "convertToLocal", c.Action)
	require.Equal(t, "转换为订阅", c.Label)
	require.Equal(t, "download", c.Icon)
	require.Equal(t, "single", c.Selection)
	require.True(t, c.MatchOwnerPlugin, "只在订阅由本插件托管时显示")
	require.Equal(t, []string{"sync.source"}, c.RequirePermissions, "复用已有授权，不新增需重授权 permission")
	require.Contains(t, c.Confirm, "不会取消 Miniflux 里的订阅")
	require.Contains(t, c.Confirm, "四条规则")
	require.Contains(t, c.Confirm, "不会迁移到 Krss")
}

func convertAction(t *testing.T, p *miniflux.Plugin) plugin.Action {
	t.Helper()
	for _, a := range p.Actions() {
		if a.ID() == "convertToLocal" {
			return a
		}
	}
	t.Fatal("缺少 convertToLocal 动作")
	return nil
}

// TestConvertToLocalAction_ReturnsHostOpsWithoutRemoteCall 右键动作只产出通用 hostOps，不访问远端。
func TestConvertToLocalAction_ReturnsHostOpsWithoutRemoteCall(t *testing.T) {
	calls := 0
	p, _ := newHarness(t, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Write([]byte(`{}`))
	})
	action := convertAction(t, p)
	require.Equal(t, "转换为订阅", action.Label())
	invoker, ok := action.(plugin.Invoker)
	require.True(t, ok)

	res, err := invoker.Invoke(context.Background(), plugin.InvokeRequest{
		Surface:   plugin.SurfaceFeedContextMenu,
		Selection: plugin.Selection{FeedIDs: []int64{123456789}},
	})
	require.NoError(t, err)
	require.Equal(t, plugin.ResultKindHostOps, res.Kind)
	require.Equal(t, "已转换为本地订阅", res.Message)
	var payload struct {
		Ops []struct {
			Op     string `json:"op"`
			FeedID int64  `json:"feedId"`
		} `json:"ops"`
	}
	require.NoError(t, json.Unmarshal(res.Payload, &payload))
	require.Len(t, payload.Ops, 1)
	require.Equal(t, "feed.convertToLocal", payload.Ops[0].Op)
	require.Equal(t, int64(123456789), payload.Ops[0].FeedID)
	require.Zero(t, calls, "插件动作不得发任何远端请求（不取消 Miniflux 订阅）")
}

func TestConvertToLocalAction_RequiresSinglePositiveFeed(t *testing.T) {
	p, _ := newHarness(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{}`)) })
	invoker := convertAction(t, p).(plugin.Invoker)
	for _, selection := range []plugin.Selection{
		{},
		{FeedIDs: []int64{1, 2}},
		{FeedIDs: []int64{0}},
	} {
		_, err := invoker.Invoke(context.Background(), plugin.InvokeRequest{Selection: selection})
		require.Error(t, err)
	}
}
