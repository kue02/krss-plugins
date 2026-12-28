package plugin

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// settingsJSON 两种形状都含 2 组，组 id 为 connection / interactive。
const (
	flatSettingsJSON   = `{"version":1,"groups":[{"id":"connection","fields":[{"type":"text","key":"base_url"}]},{"id":"interactive","fields":[{"type":"password","key":"access_key","secret":true}]}]}`
	nestedSettingsJSON = `{"version":1,"schema":{"version":1,"groups":[{"id":"connection","fields":[{"type":"text","key":"base_url"}]},{"id":"interactive","fields":[{"type":"password","key":"access_key","secret":true}]}]}}`
)

func TestSettingsSchemaUnmarshal_FlatAndNested(t *testing.T) {
	for name, data := range map[string]string{
		"flat":   flatSettingsJSON,
		"nested": nestedSettingsJSON,
	} {
		t.Run(name, func(t *testing.T) {
			var s SettingsSchema
			require.NoError(t, json.Unmarshal([]byte(data), &s))
			require.Equal(t, 1, s.Version)
			require.Len(t, s.Groups, 2)
			require.Equal(t, "connection", s.Groups[0].ID)
			require.Equal(t, "interactive", s.Groups[1].ID)
		})
	}
}

// 嵌套形的外层 version 缺失时用内层 version 兜底。
func TestSettingsSchemaUnmarshal_NestedVersionFallback(t *testing.T) {
	var s SettingsSchema
	require.NoError(t, json.Unmarshal([]byte(`{"schema":{"version":2,"groups":[{"id":"a"}]}}`), &s))
	require.Equal(t, 2, s.Version)
	require.Len(t, s.Groups, 1)
}

// SchemaSecretKeys / schemaContributions 拿到的 groups 必须非空（否则掩码与动作归一都会失空）。
func TestSettingsSchema_SecretKeysAndContributions(t *testing.T) {
	var s SettingsSchema
	require.NoError(t, json.Unmarshal([]byte(nestedSettingsJSON), &s))
	meta := Meta{ID: "rsshub", Settings: &s}

	keys := SchemaSecretKeys(meta)
	require.Equal(t, []string{"plugin.rsshub.access_key"}, keys)

	// schemaContributions 从 groups[].actions[] 归一；本 fixture 无 actions，补一组带动作。
	s.Groups = append(s.Groups, SchemaGroup{
		ID:      "instance",
		Actions: []SchemaAction{{ID: "apply", Label: "换到该实例"}},
	})
	contribs := schemaContributions("rsshub", meta)
	require.Len(t, contribs, 1)
	require.Equal(t, "settings.instance.apply", contribs[0].ID)
	require.Equal(t, Surface("settings.section"), contribs[0].Surface)
}
