package bilicomments_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss-plugins/plugins/bilicomments/internal/bilicomments"
	"github.com/kue02/krss/sdk/plugin"
)

func TestMeta(t *testing.T) {
	p := bilicomments.New(nil, nil)
	m := p.Meta()
	require.Equal(t, "bilicomments", m.ID)
	require.Equal(t, "0.0.3", m.Version)
	require.False(t, m.Builtin)
	require.Equal(t, plugin.TransportHTTP, m.Transport)
	require.Nil(t, m.DefaultEnabled, "默认启用 = DefaultEnabled 留 nil")

	require.Contains(t, m.Permissions, plugin.PermissionNetwork)
	require.Contains(t, m.Permissions, plugin.PermissionCommentsProvider)
	require.Contains(t, m.Permissions, plugin.PermissionSettings)
	require.Contains(t, m.Permissions, plugin.PermissionCredentials)
	require.NotContains(t, m.Permissions, plugin.PermissionUICustom, "自绘界面权限已移除")
}

func TestImplementsCommentProvider(t *testing.T) {
	p := bilicomments.New(nil, nil)
	var _ plugin.CommentProvider = p

	infos := p.CommentProviders()
	require.Len(t, infos, 1)
	info := infos[0]
	require.Equal(t, "bilicomments", info.ID)
	require.Equal(t, "B 站评论", info.Label)
	require.Equal(t, []string{"bilibili.com", "b23.tv"}, info.Hosts)
	require.Equal(t, []string{plugin.CommentSortHot, plugin.CommentSortNew}, info.Sorts)
}

func TestActions(t *testing.T) {
	p := bilicomments.New(nil, nil)
	actions := p.Actions()
	require.Len(t, actions, 3)
	ids := []string{}
	for _, a := range actions {
		ids = append(ids, a.ID())
	}
	require.Contains(t, ids, "login.start")
	require.Contains(t, ids, "login.poll")
	require.Contains(t, ids, "cookie.clear")
}
