package youtubecomments_test

import (
	"io/fs"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/plugin"
	"github.com/kue02/krss-plugins/plugins/youtubecomments/internal/youtubecomments"
)

func TestMeta(t *testing.T) {
	m := youtubecomments.New().Meta()
	require.Equal(t, "youtubecomments", m.ID)
	require.Equal(t, "0.0.1", m.Version)
	require.False(t, m.Builtin)
	require.Equal(t, plugin.TransportHTTP, m.Transport)
	require.Nil(t, m.DefaultEnabled, "默认启用 = DefaultEnabled 留 nil")
	require.Contains(t, m.Permissions, plugin.PermissionNetwork)
	require.Contains(t, m.Permissions, plugin.PermissionUICustom)
}

func TestContributions(t *testing.T) {
	cp, ok := youtubecomments.New().(plugin.ContributionsProvider)
	require.True(t, ok, "必须实现 ContributionsProvider")

	cons := cp.Contributions()
	require.NotEmpty(t, cons)

	var hit bool
	for _, c := range cons {
		if c.Surface == plugin.SurfaceEntryDetailFooter {
			require.Equal(t, "index.html", c.Page)
			require.Equal(t, "youtube.com,youtu.be", c.Match)
			require.NotEmpty(t, c.ID)
			hit = true
		}
	}
	require.True(t, hit, "要有一条 surface=entry.detail.footer 的富面板贡献")
}

func TestUIAssets(t *testing.T) {
	ua, ok := youtubecomments.New().(plugin.UIAssets)
	require.True(t, ok, "必须实现 UIAssets")

	fsys := ua.UIAssets()
	require.NotNil(t, fsys)

	data, err := fs.ReadFile(fsys, "index.html")
	require.NoError(t, err, "FS 根目录要有 index.html")
	require.NotEmpty(t, data)
}
