package plugin_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/plugin"
)

func TestReplaceTargets_KnownList(t *testing.T) {
	require.True(t, plugin.IsValidReplaceTarget(plugin.CoreReadability))
	require.True(t, plugin.IsValidReplaceTarget("  "+plugin.CoreReadability+"  "))
	require.False(t, plugin.IsValidReplaceTarget(""))
	require.False(t, plugin.IsValidReplaceTarget("core.unknown"))
	require.False(t, plugin.IsValidReplaceTarget("readability"))

	require.Contains(t, plugin.ReplaceTargets(), plugin.CoreReadability)
}

func TestNormalizeReplaces_TrimDedupeDropEmpty(t *testing.T) {
	got := plugin.NormalizeReplaces([]string{"  core.readability", "", "core.readability", " core.unknown ", "  "})
	require.Equal(t, []string{"core.readability", "core.unknown"}, got)
}

func TestSplitReplaces_KnownAndUnknown(t *testing.T) {
	valid, unknown := plugin.SplitReplaces([]string{"  core.readability", "core.unknown", "", "core.readability"})
	require.Equal(t, []string{"core.readability"}, valid)
	require.Equal(t, []string{"core.unknown"}, unknown)
}

func TestMetaReplaces_JSONTag(t *testing.T) {
	// 空 Replaces 不写进 JSON（omitempty）；有值时原样带下划线键。
	m := plugin.Meta{ID: "demo"}
	b, err := json.Marshal(m)
	require.NoError(t, err)
	require.NotContains(t, string(b), "replaces")

	m.Replaces = []string{plugin.CoreReadability}
	b, err = json.Marshal(m)
	require.NoError(t, err)
	require.Contains(t, string(b), `"replaces":["core.readability"]`)

	var back plugin.Meta
	require.NoError(t, json.Unmarshal(b, &back))
	require.Equal(t, []string{plugin.CoreReadability}, back.Replaces)
}
