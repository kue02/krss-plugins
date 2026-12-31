package plugin

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNetworkProxyMode(t *testing.T) {
	require.Equal(t, NetworkProxyInherit, NetworkProxyMode(nil))
	require.Equal(t, NetworkProxyInherit, NetworkProxyMode(&NetworkConfig{}))
	require.Equal(t, NetworkProxyDirect, NetworkProxyMode(&NetworkConfig{Proxy: "Direct"}))
	require.Equal(t, NetworkProxyProxy, NetworkProxyMode(&NetworkConfig{Proxy: " proxy "}))
	require.Equal(t, NetworkProxySmart, NetworkProxyMode(&NetworkConfig{Proxy: "smart"}))
	require.Equal(t, NetworkProxyInherit, NetworkProxyMode(&NetworkConfig{Proxy: "unknown"}))
}

func TestNormalizeNetworkConfig(t *testing.T) {
	require.Nil(t, NormalizeNetworkConfig(nil))
	require.Nil(t, NormalizeNetworkConfig(&NetworkConfig{}))
	require.Nil(t, NormalizeNetworkConfig(&NetworkConfig{Proxy: NetworkProxyInherit}))
	require.Nil(t, NormalizeNetworkConfig(&NetworkConfig{Proxy: "unknown"}))
	require.Equal(t, &NetworkConfig{Proxy: NetworkProxyDirect}, NormalizeNetworkConfig(&NetworkConfig{Proxy: " DIRECT "}))
	require.Equal(t, &NetworkConfig{Proxy: NetworkProxyProxy}, NormalizeNetworkConfig(&NetworkConfig{Proxy: "proxy"}))
	require.Equal(t, &NetworkConfig{Proxy: NetworkProxySmart}, NormalizeNetworkConfig(&NetworkConfig{Proxy: "smart"}))
}

// TestNormalizeNetworkConfigHosts 声明 host 的 network 段必须原样保留（含未知/缺省 proxy 时）。
func TestNormalizeNetworkConfigHosts(t *testing.T) {
	got := NormalizeNetworkConfig(&NetworkConfig{Hosts: []string{" Bilibili.com.", "*.b23.tv", "bilibili.com", ""}})
	require.Equal(t, &NetworkConfig{Hosts: []string{"bilibili.com", "b23.tv"}}, got)

	// 只声明 hosts、未声明 proxy：等价 inherit，但 hosts 不能丢。
	got = NormalizeNetworkConfig(&NetworkConfig{Proxy: "unknown", Hosts: []string{"zhihu.com"}})
	require.Equal(t, &NetworkConfig{Hosts: []string{"zhihu.com"}}, got)

	// proxy + hosts 同时声明：两者都留。
	got = NormalizeNetworkConfig(&NetworkConfig{Proxy: "direct", Hosts: []string{"youtube.com"}})
	require.Equal(t, &NetworkConfig{Proxy: NetworkProxyDirect, Hosts: []string{"youtube.com"}}, got)
}

// TestNormalizeRequestHeaders 合法 token 保留并小写化/去重；敏感、逐跳、非法 token 名剔除。
func TestNormalizeRequestHeaders(t *testing.T) {
	got := NormalizeRequestHeaders([]string{
		"X-Zse-96", "x-zse-96", "X-Custom-Abc", "X-Auth-Token",
		"Authorization", "Cookie", "Host", "Proxy-Authorization", "Content-Length",
		"X Bad!", "", "connection",
	})
	require.Equal(t, []string{"x-zse-96", "x-custom-abc", "x-auth-token", "authorization"}, got)
}

// TestNormalizeNetworkConfigRequestHeaders 归一化后的附加头随 network 段一起保留。
func TestNormalizeNetworkConfigRequestHeaders(t *testing.T) {
	got := NormalizeNetworkConfig(&NetworkConfig{
		Hosts:          []string{"zhihu.com"},
		RequestHeaders: []string{"X-Zse-96", "Authorization"},
	})
	require.Equal(t, &NetworkConfig{Hosts: []string{"zhihu.com"}, RequestHeaders: []string{"x-zse-96", "authorization"}}, got)
}

// TestAttachManifestCarriesCredentialSites manifest 的 credentialSites 必须经 AttachManifest 挂到 Meta 上。
func TestAttachManifestCarriesCredentialSites(t *testing.T) {
	p := AttachManifest(&remotePlugin{}, nil, nil, []string{"network"}, &NetworkConfig{Hosts: []string{"bilibili.com"}}, []string{"bilibili", "zhihu"}, nil, nil)
	meta := p.Meta()
	require.Equal(t, []string{"bilibili", "zhihu"}, meta.CredentialSites)
	require.Equal(t, &NetworkConfig{Hosts: []string{"bilibili.com"}}, meta.Network)
	require.Equal(t, []string{"network"}, meta.Permissions)
}
