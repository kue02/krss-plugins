package githubstars

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDetectAssetPlatform(t *testing.T) {
	cases := []struct {
		name    string
		file    string
		mime    string
		want    string
	}{
		// 决定性后缀
		{"dmg", "krss.dmg", "", "macos"},
		{"app.tar.gz", "krss.app.tar.gz", "", "macos"},
		{"pkg", "krss.pkg", "", "macos"},
		{"exe", "krss-windows-amd64.exe", "", "windows"},
		{"msi", "setup.msi", "", "windows"},
		{"deb", "krss-linux-amd64.deb", "", "linux"},
		{"rpm", "krss.rpm", "", "linux"},
		{"pkg.tar.zst", "krss-1.0.0-1-x86_64.pkg.tar.zst", "", "linux"},
		{"apk", "krss.apk", "", "android"},
		{"aab", "krss.aab", "", "android"},
		{"ipa", "krss.ipa", "", "ios"},
		// 文件名 OS 段（GoReleaser / Rust triple）
		{"darwin token", "krss-darwin-arm64.tar.gz", "", "macos"},
		{"linux token", "krss-linux-amd64.tar.gz", "", "linux"},
		{"windows token", "krss-windows-amd64.zip", "", "windows"},
		{"apple darwin", "aarch64-apple-darwin", "", "macos"},
		{"ubuntu", "krss-ubuntu-x64.tar.gz", "", "linux"},
		// MIME 兜底
		{"mime android", "krss.bin", "application/vnd.android.package-archive", "android"},
		{"mime dmg", "krss.bin", "application/x-apple-diskimage", "macos"},
		{"mime msi", "krss.bin", "application/x-msi", "windows"},
		{"mime deb", "krss.bin", "application/x-debian-package", "linux"},
		// 未命中 / 架构词不误判 / BSD 不映射 Linux
		{"freebsd", "krss-freebsd-amd64", "", ""},
		{"arch only", "krss-arm64", "", ""},
		{"unknown mime", "krss.bin", "application/octet-stream", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, detectAssetPlatform(tc.file, tc.mime))
		})
	}
}

func TestResolvePlatforms_ThresholdAndOrder(t *testing.T) {
	// topic 单独权重 4：通过。
	require.Equal(t, []string{"macos"}, resolvePlatforms([]string{"macos"}, "", "", nil))

	// description 单独权重 2：不通过。
	require.Nil(t, resolvePlatforms(nil, "windows desktop client", "", nil))

	// description 2 + 主语言 C# 2 = 4：通过。
	require.Equal(t, []string{"windows"}, resolvePlatforms(nil, "windows client", "c#", nil))

	// description macos 2 + Swift 2 = 4：macos 达标；ios 仅语言 2 未到阈值。
	require.Equal(t, []string{"macos"}, resolvePlatforms(nil, "macos app", "swift", nil))

	// docker topic 单独通过。
	require.Equal(t, []string{"docker"}, resolvePlatforms([]string{"docker"}, "", "", nil))

	// cross-platform topic 展开 macos/windows/linux，按固定顺序。
	require.Equal(t, []string{"macos", "windows", "linux"},
		resolvePlatforms([]string{"cross-platform"}, "", "", nil))

	// release 资产权重 10 单独通过，macos 在 linux 前。
	require.Equal(t, []string{"macos", "linux"},
		resolvePlatforms(nil, "", "", []string{"linux", "macos"}))

	// 无信号：空。
	require.Nil(t, resolvePlatforms(nil, "", "", nil))
}

func TestResolvePlatforms_MetadataPlusReleaseAssets(t *testing.T) {
	// 资产命中 macos/linux（10），topic cli（4），无 description / 语言信号。
	platforms := resolvePlatforms(
		[]string{"cli"}, "cross-platform desktop", "Go",
		[]string{"macos", "linux"},
	)
	require.Equal(t, []string{"macos", "linux", "cli"}, platforms)
}
