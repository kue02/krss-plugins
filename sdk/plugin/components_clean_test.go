package plugin_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/plugin"
)

// TestCleanComponentTree_混合新旧组件保留合法节点 未知组件跳过，其余合法节点保留。
func TestCleanComponentTree_混合新旧组件保留合法节点(t *testing.T) {
	tree := []plugin.ComponentNode{
		{Type: plugin.ComponentAlert, Props: map[string]any{"tone": "info", "title": "提示"}},
		{Type: "future-widget", Props: map[string]any{"title": "宿主还不认识的组件"}},
		{Type: plugin.ComponentChip, Props: map[string]any{"text": "徽标"}},
	}
	cleaned := plugin.CleanComponentTree(tree)
	require.Len(t, cleaned, 2)
	require.Equal(t, plugin.ComponentAlert, cleaned[0].Type)
	require.Equal(t, plugin.ComponentChip, cleaned[1].Type)

	// 严格口径仍然报错（契约测试不放宽）。
	require.Error(t, plugin.ValidateComponentTree(tree))
}

// TestCleanComponentTree_非法props节点丢弃 带 HTML / 非法 props 的节点被跳过，合法兄弟保留。
func TestCleanComponentTree_非法props节点丢弃(t *testing.T) {
	tree := []plugin.ComponentNode{
		{Type: plugin.ComponentAlert, Props: map[string]any{"title": "<b>粗体</b>"}},
		{Type: plugin.ComponentChip, Props: map[string]any{"text": "安全"}},
	}
	cleaned := plugin.CleanComponentTree(tree)
	require.Len(t, cleaned, 1)
	require.Equal(t, plugin.ComponentChip, cleaned[0].Type)
	require.Error(t, plugin.ValidateComponentTree(tree))
}

// TestCleanComponentTree_列表非listItem子节点丢弃 list 下只保留 list-item。
func TestCleanComponentTree_列表非listItem子节点丢弃(t *testing.T) {
	tree := []plugin.ComponentNode{{
		Type: plugin.ComponentList,
		Children: []plugin.ComponentNode{
			{Type: plugin.ComponentListItem, Props: map[string]any{"title": "一行"}},
			{Type: plugin.ComponentAlert, Props: map[string]any{"title": "不该在 list 里"}},
		},
	}}
	cleaned := plugin.CleanComponentTree(tree)
	require.Len(t, cleaned, 1)
	require.Len(t, cleaned[0].Children, 1)
	require.Equal(t, plugin.ComponentListItem, cleaned[0].Children[0].Type)
	require.Error(t, plugin.ValidateComponentTree(tree))
}

// TestCleanComponentTree_超限截断 节点数超上限时截断，不丢整棵树。
func TestCleanComponentTree_超限截断(t *testing.T) {
	var tree []plugin.ComponentNode
	for i := 0; i < plugin.MaxComponentNodes+20; i++ {
		tree = append(tree, plugin.ComponentNode{Type: plugin.ComponentChip, Props: map[string]any{"text": "x"}})
	}
	cleaned := plugin.CleanComponentTree(tree)
	require.LessOrEqual(t, len(cleaned), plugin.MaxComponentNodes)
	require.NotEmpty(t, cleaned)
	require.Error(t, plugin.ValidateComponentTree(tree))
}

// TestNormalizeAreaContributions_坏组件树不丢贡献 modal 里混了未知组件时，贡献仍保留，
// 树被清洗成合法节点。
func TestNormalizeAreaContributions_坏组件树不丢贡献(t *testing.T) {
	item := plugin.AreaContribution{
		ID:    "demo",
		Area:  plugin.AreaSettingsGeneral,
		Title: plugin.Plain("入口"),
		Modal: &plugin.ModalSpec{
			Title: plugin.Plain("模态框"),
			Body: []plugin.ComponentNode{
				{Type: plugin.ComponentAlert, Props: map[string]any{"title": "合法"}},
				{Type: "mystery-panel", Props: map[string]any{"title": "未知"}},
			},
		},
	}
	out := plugin.NormalizeAreaContributions("demo", []plugin.AreaContribution{item}, nil)
	require.Len(t, out, 1)
	require.NotNil(t, out[0].Modal)
	require.Len(t, out[0].Modal.Body, 1)
	require.Equal(t, plugin.ComponentAlert, out[0].Modal.Body[0].Type)
}
