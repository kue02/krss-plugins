package cf

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestBuildArgs_QuickAlignedWithOfficial：quick 模式参数对齐官方 cloudflared / dsh-bridge：
// 只带 --no-autoupdate 与 --url，不强制 --protocol，也不加 --metrics。
func TestBuildArgs_QuickAlignedWithOfficial(t *testing.T) {
	t.Setenv("KRSS_PLUGIN_API", "http://127.0.0.1:8090")
	args := buildArgs(Config{Mode: ModeQuick})

	require.Equal(t, []string{
		"cloudflared", "tunnel", "--no-autoupdate", "--url", "http://127.0.0.1:8090",
	}, args)
	require.NotContains(t, args, "--protocol")
	require.NotContains(t, args, "--metrics")
}

// TestBuildArgs_Token：命名隧道只带 run --token，同样不强制协议 / 指标参数。
func TestBuildArgs_Token(t *testing.T) {
	args := buildArgs(Config{Mode: ModeToken, Token: "t-abc-secret"})

	require.Equal(t, []string{
		"cloudflared", "tunnel", "--no-autoupdate", "run", "--token", "t-abc-secret",
	}, args)
	require.NotContains(t, args, "--protocol")
	require.NotContains(t, args, "--metrics")
}
