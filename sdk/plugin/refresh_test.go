package plugin_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/plugin"
)

func TestRefreshTargets(t *testing.T) {
	require.Equal(t,
		[]string{"entries", "feeds", "filters", "views", "decorations"},
		plugin.RefreshTargets)

	for _, target := range plugin.RefreshTargets {
		require.True(t, plugin.ValidRefreshTarget(target))
	}
	require.False(t, plugin.ValidRefreshTarget(""))
	require.False(t, plugin.ValidRefreshTarget("entry"))
	require.False(t, plugin.ValidRefreshTarget("entries "))
	require.False(t, plugin.ValidRefreshTarget("comments"))
}
