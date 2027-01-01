package plugin_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/plugin"
)

func TestIsIconAssetPath(t *testing.T) {
	valid := []string{
		"icons/bilibili.svg",
		"assets/logo.png",
		"icon.svg",
		"logo.jpg",
		"logo.jpeg",
		"logo.webp",
		"logo.gif",
		"logo.ico",
		"logo.avif",
		"dir/./logo.png",
		"a/b/c/logo.PNG",
	}
	for _, v := range valid {
		require.Truef(t, plugin.IsIconAssetPath(v), "应是合法包内资产路径：%q", v)
	}

	invalid := []string{
		"",
		"   ",
		"https://x/y.svg",
		"http://x/y.png",
		"/abs/a.svg",
		"\\abs\\a.svg",
		"../a.svg",
		"icons/../../a.svg",
		"icons/..\\..\\a.svg",
		"a.pngx",
		"icon",
		"a//b.svg",
		"a/b .svg",
		"data:image/svg+xml,xxx",
		"icons/bad.bmp",
	}
	for _, v := range invalid {
		require.Falsef(t, plugin.IsIconAssetPath(v), "应判为非法包内资产路径：%q", v)
	}
}

func TestIsBuiltinIconNameSyntax(t *testing.T) {
	valid := []string{"gauge", "youtube", "triangle-alert", "a", "a1", "1abc", "store-2", " gauge "}
	for _, v := range valid {
		require.Truef(t, plugin.IsBuiltinIconNameSyntax(v), "应是合法内置图标名语法：%q", v)
	}
	invalid := []string{"", "triangle_alert", "Triangle", "store alert", "a/b", "-abc", "已读", "icons/bilibili.svg"}
	for _, v := range invalid {
		require.Falsef(t, plugin.IsBuiltinIconNameSyntax(v), "应判为非法内置图标名语法：%q", v)
	}
}

func TestIsValidIconReference(t *testing.T) {
	require.True(t, plugin.IsValidIconReference("gauge"))
	require.True(t, plugin.IsValidIconReference("icons/bilibili.svg"))
	require.False(t, plugin.IsValidIconReference("https://x/y.svg"))
	require.False(t, plugin.IsValidIconReference("../a.svg"))
	require.False(t, plugin.IsValidIconReference(""))
}

func TestIconAssetExtensionsMatchesBackend(t *testing.T) {
	// 与后端 pluginIconContentTypes 的扩展名集合保持一致（顺序也对齐）。
	require.Equal(t,
		[]string{".svg", ".png", ".jpg", ".jpeg", ".webp", ".gif", ".ico", ".avif"},
		plugin.IconAssetExtensions)
}
