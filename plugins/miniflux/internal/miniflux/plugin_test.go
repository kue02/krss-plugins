package miniflux_test

import (
	"context"
	"encoding/json"
	"net/http"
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
	require.Equal(t, "Miniflux", providers[0].Label)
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
