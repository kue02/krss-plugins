package githubavatar_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss-plugins/plugins/githubavatar/internal/githubavatar"
	"github.com/kue02/krss/sdk/model"
	"github.com/kue02/krss/sdk/plugin"
)

func strPtr(v string) *string { return &v }

// fakeHost 可控的宿主代抓：按 URL 返回预置响应并记录调用次数。
type fakeHost struct {
	mu       sync.Mutex
	usable   bool
	status   map[string]int
	bodies   map[string]string
	calls    []string
	failWith error
}

func (f *fakeHost) Usable() bool { return f.usable }

func (f *fakeHost) Net(_ context.Context, req plugin.NetRequest) (plugin.NetResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, req.URL)
	if f.failWith != nil {
		return plugin.NetResponse{}, f.failWith
	}
	status := f.status[req.URL]
	if status == 0 {
		status = 404
	}
	return plugin.NetResponse{Status: status, Body: f.bodies[req.URL], ContentType: "application/json"}, nil
}

func (f *fakeHost) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

type memorySettings struct{ values map[string]string }

func (m *memorySettings) Get(_ context.Context, key string) (*model.Setting, error) {
	v, ok := m.values[key]
	if !ok {
		return nil, nil
	}
	return &model.Setting{Key: key, Value: v}, nil
}
func (m *memorySettings) Set(_ context.Context, key, value string) error {
	m.values[key] = value
	return nil
}
func (m *memorySettings) Delete(_ context.Context, key string) error {
	delete(m.values, key)
	return nil
}

func readmeBody(md string) string {
	raw, _ := json.Marshal(map[string]string{
		"encoding": "base64",
		"content":  base64.StdEncoding.EncodeToString([]byte(md)),
	})
	return string(raw)
}

func TestPlugin_FeedIcon(t *testing.T) {
	p := githubavatar.New(nil)

	cases := []struct {
		name    string
		feedURL string
		siteURL *string
		want    string
	}{
		{"用户 atom", "https://github.com/alice.atom", nil, "https://avatars.githubusercontent.com/alice?s=120"},
		{"repo releases（无宿主导抓回退作者）", "https://github.com/alice/repo/releases.atom", nil, "https://avatars.githubusercontent.com/alice?s=120"},
		{"commits 分支", "https://github.com/alice/repo/commits/main.atom", nil, "https://avatars.githubusercontent.com/alice?s=120"},
		{"tags", "https://github.com/alice/repo/tags.atom", nil, "https://avatars.githubusercontent.com/alice?s=120"},
		{"discussions", "https://github.com/alice/repo/discussions.atom", nil, "https://avatars.githubusercontent.com/alice?s=120"},
		{"带 query", "https://github.com/alice.atom?foo=bar&x=1", nil, "https://avatars.githubusercontent.com/alice?s=120"},
		{"带 fragment", "https://github.com/alice.atom#frag", nil, "https://avatars.githubusercontent.com/alice?s=120"},
		{"host 大小写", "https://GitHub.com/alice.atom", nil, "https://avatars.githubusercontent.com/alice?s=120"},
		{"www host", "https://www.github.com/alice.atom", nil, "https://avatars.githubusercontent.com/alice?s=120"},
		{"带尾斜杠", "https://github.com/alice.atom/", nil, "https://avatars.githubusercontent.com/alice?s=120"},
		{"非 github 域名", "https://example.com/alice.atom", nil, ""},
		{"保留名", "https://github.com/topics.atom", nil, ""},
		{"保留名 repo 形态", "https://github.com/features/repo/releases.atom", nil, ""},
		{"无 .atom", "https://github.com/alice", nil, ""},
		{"无 .atom 带斜杠", "https://github.com/alice/repo/", nil, ""},
		{"账号名非法", "https://github.com/invalid_user.atom", nil, ""},
		{"空串", "", nil, ""},
		{"siteURL 兜底", "https://example.com/not-github", strPtr("https://github.com/bob.atom"), "https://avatars.githubusercontent.com/bob?s=120"},
		{"feed URL 优先", "https://github.com/alice.atom", strPtr("https://github.com/bob.atom"), "https://avatars.githubusercontent.com/alice?s=120"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			feed := model.Feed{URL: tc.feedURL, SiteURL: tc.siteURL}
			got, err := p.FeedIcon(context.Background(), feed)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestPlugin_FeedIconWithBadge_PersonalRepoProjectAvatarAndSettings(t *testing.T) {
	repoURL := "https://api.github.com/repos/alice/demo"
	readmeURL := "https://api.github.com/repos/alice/demo/readme"
	host := &fakeHost{
		usable: true,
		status: map[string]int{repoURL: 200, readmeURL: 200},
		bodies: map[string]string{
			repoURL:   `{"owner":{"type":"User"},"default_branch":"main","homepage":"https://demo.example.com"}`,
			readmeURL: readmeBody("# Demo\n\n[![Build](https://img.shields.io/badge/build-passing-green.svg)](x)\n\n<img src=\"./assets/logo.svg\" alt=\"Demo Logo\" width=\"96\" />\n"),
		},
	}
	p := githubavatar.New(host)
	settings := &memorySettings{values: map[string]string{}}
	p.ConfigureSettings(settings)
	feed := model.Feed{ID: 7, URL: "https://github.com/alice/demo/releases.atom"}

	// 默认 primary=project：项目头像为主，作者头像为小徽标。
	res, err := p.FeedIconWithBadge(context.Background(), feed)
	require.NoError(t, err)
	require.Equal(t, "https://raw.githubusercontent.com/alice/demo/main/assets/logo.svg", res.Icon)
	require.Equal(t, "https://avatars.githubusercontent.com/alice?s=120", res.BadgeIcon)

	// 切到 primary=author：作者头像为主，项目头像为小徽标；且命中缓存不重复打 API。
	settings.values["plugin.githubavatar.primary"] = "author"
	res, err = p.FeedIconWithBadge(context.Background(), feed)
	require.NoError(t, err)
	require.Equal(t, "https://avatars.githubusercontent.com/alice?s=120", res.Icon)
	require.Equal(t, "https://raw.githubusercontent.com/alice/demo/main/assets/logo.svg", res.BadgeIcon)
	require.Equal(t, 2, host.callCount(), "同仓库第二次查询应走内存缓存")
}

func TestPlugin_FeedIconWithBadge_OrganizationRepoHasNoBadge(t *testing.T) {
	repoURL := "https://api.github.com/repos/acme/tool"
	host := &fakeHost{
		usable: true,
		status: map[string]int{repoURL: 200},
		bodies: map[string]string{repoURL: `{"owner":{"type":"Organization"},"default_branch":"main"}`},
	}
	p := githubavatar.New(host)
	res, err := p.FeedIconWithBadge(context.Background(), model.Feed{URL: "https://github.com/acme/tool/releases.atom"})
	require.NoError(t, err)
	require.Equal(t, "https://avatars.githubusercontent.com/acme?s=120", res.Icon)
	require.Empty(t, res.BadgeIcon, "组织 avatar 本身就是项目 logo，不重复显示徽标")
}

func TestPlugin_FeedIconWithBadge_HomepageFaviconFallback(t *testing.T) {
	repoURL := "https://api.github.com/repos/alice/site"
	readmeURL := "https://api.github.com/repos/alice/site/readme"
	host := &fakeHost{
		usable: true,
		status: map[string]int{repoURL: 200, readmeURL: 200},
		bodies: map[string]string{
			repoURL:   `{"owner":{"type":"User"},"default_branch":"main","homepage":"demo.example.com/app"}`,
			readmeURL: readmeBody("# Site\n![screenshot](docs/screenshot.png)\n"),
		},
	}
	p := githubavatar.New(host)
	res, err := p.FeedIconWithBadge(context.Background(), model.Feed{URL: "https://github.com/alice/site/commits/main.atom"})
	require.NoError(t, err)
	require.Equal(t, "https://www.google.com/s2/favicons?domain=demo.example.com&sz=128", res.Icon)
	require.Equal(t, "https://avatars.githubusercontent.com/alice?s=120", res.BadgeIcon)
}

func TestPlugin_FeedIconWithBadge_UserFeedHasNoProject(t *testing.T) {
	host := &fakeHost{usable: true}
	p := githubavatar.New(host)
	res, err := p.FeedIconWithBadge(context.Background(), model.Feed{URL: "https://github.com/alice.atom"})
	require.NoError(t, err)
	require.Equal(t, "https://avatars.githubusercontent.com/alice?s=120", res.Icon)
	require.Empty(t, res.BadgeIcon)
	require.Zero(t, host.callCount(), "用户级 Atom 不调用 GitHub API")
}

func TestPlugin_FeedIconWithBadge_HostUnavailableFallsBackToAuthor(t *testing.T) {
	host := &fakeHost{usable: false}
	p := githubavatar.New(host)
	res, err := p.FeedIconWithBadge(context.Background(), model.Feed{URL: "https://github.com/alice/demo/releases.atom"})
	require.NoError(t, err)
	require.Equal(t, "https://avatars.githubusercontent.com/alice?s=120", res.Icon)
	require.Empty(t, res.BadgeIcon)
	require.Zero(t, host.callCount())
}

func TestPlugin_FeedIconWithBadge_APIErrorFallsBackAndRetriesLater(t *testing.T) {
	host := &fakeHost{usable: true, failWith: errFakeNet}
	p := githubavatar.New(host)
	feed := model.Feed{URL: "https://github.com/alice/demo/releases.atom"}
	for i := 0; i < 2; i++ {
		res, err := p.FeedIconWithBadge(context.Background(), feed)
		require.NoError(t, err)
		require.Equal(t, "https://avatars.githubusercontent.com/alice?s=120", res.Icon)
		require.Empty(t, res.BadgeIcon)
	}
	require.Equal(t, 2, host.callCount(), "网络错误不缓存失败，下次（如授权后刷新）可重试")
	require.True(t, strings.HasPrefix(host.calls[0], "https://api.github.com/repos/"))
}

var errFakeNet = &fakeNetError{}

type fakeNetError struct{}

func (*fakeNetError) Error() string { return "host net denied" }

func TestPlugin_Meta(t *testing.T) {
	p := githubavatar.New(nil)
	meta := p.Meta()
	require.Equal(t, "githubavatar", meta.ID)
	require.Equal(t, "githubavatar", p.ID())
	require.Equal(t, "0.1.0", meta.Version)
	require.False(t, meta.Builtin)
	require.Nil(t, meta.DefaultEnabled, "默认启用")
}
