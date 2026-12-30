package plugin

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDataDirEnv(t *testing.T) {
	t.Setenv(DataDirEnv, "  /var/lib/krss/plugin-data/demo  ")
	require.Equal(t, "/var/lib/krss/plugin-data/demo", DataDir())

	t.Setenv(DataDirEnv, "   ")
	require.Equal(t, "", DataDir())
}
