package r18guard

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/kue02/krss/sdk/model"
	"github.com/kue02/krss/sdk/plugin"
	"github.com/stretchr/testify/require"
)

type fakeHost struct {
	feeds   []plugin.HostFeed
	folders []plugin.HostFolder
}

func (h *fakeHost) HostFeeds(_ context.Context) ([]plugin.HostFeed, error) {
	return h.feeds, nil
}

func (h *fakeHost) HostFolders(_ context.Context) ([]plugin.HostFolder, error) {
	return h.folders, nil
}

type fakeStore struct {
	mu     sync.Mutex
	values map[string]string
}

func (s *fakeStore) Get(_ context.Context, collection, key string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.values[collection+"/"+key]
	return v, ok, nil
}

func (s *fakeStore) Put(_ context.Context, collection, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.values == nil {
		s.values = map[string]string{}
	}
	s.values[collection+"/"+key] = value
	return nil
}

type fakeSettings struct {
	mu     sync.Mutex
	values map[string]string
}

func (f *fakeSettings) Get(_ context.Context, key string) (*model.Setting, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.values[key]
	if !ok {
		return nil, nil
	}
	return &model.Setting{Key: key, Value: v}, nil
}

func (f *fakeSettings) Set(_ context.Context, key, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.values == nil {
		f.values = map[string]string{}
	}
	f.values[key] = value
	return nil
}

func (f *fakeSettings) Delete(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.values, key)
	return nil
}

func newPlugin(feeds []plugin.HostFeed, marked string) (*Plugin, *fakeStore, *fakeSettings) {
	return newPluginWithFolders(feeds, nil, marked)
}

func newPluginWithFolders(feeds []plugin.HostFeed, folders []plugin.HostFolder, marked string) (*Plugin, *fakeStore, *fakeSettings) {
	store := &fakeStore{values: map[string]string{}}
	if marked != "" {
		store.values[collection+"/"+markedKey] = marked
	}
	settings := &fakeSettings{values: map[string]string{}}
	p := New(&fakeHost{feeds: feeds, folders: folders}, store)
	p.ConfigureSettings(settings)
	return p, store, settings
}

func ptrInt64(v int64) *int64 { return &v }

func markedSet(t *testing.T, store *fakeStore) map[string]bool {
	t.Helper()
	raw, ok, err := store.Get(context.Background(), collection, markedKey)
	require.NoError(t, err)
	if !ok || raw == "" {
		return map[string]bool{}
	}
	var ids []string
	require.NoError(t, json.Unmarshal([]byte(raw), &ids))
	out := map[string]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out
}

func findAction(t *testing.T, p *Plugin, id string) plugin.Invoker {
	t.Helper()
	for _, act := range p.Actions() {
		if act.ID() == id {
			return act.(plugin.Invoker)
		}
	}
	require.Failf(t, "找不到动作 %s", id)
	return nil
}

func TestDecorate_默认保护开启命中模糊(t *testing.T) {
	p, _, _ := newPlugin(nil, `["3","12"]`)

	resp, err := p.Decorate(context.Background(), plugin.EntryCardDecorateRequest{Entries: []plugin.EntryCardTarget{
		{ID: 101, FeedID: 3},
		{ID: 102, FeedID: 5},
	}})
	require.NoError(t, err)
	require.Len(t, resp.Decorations, 1)
	require.Equal(t, plugin.EntryCardDecorationBlur, resp.Decorations["101"].Kind)
	_, ok := resp.Decorations["102"]
	require.False(t, ok)
}

func TestDecorate_关闭开关返回空(t *testing.T) {
	p, _, settings := newPlugin(nil, `["3","12"]`)
	settings.values["plugin.r18guard.protection"] = "false"

	resp, err := p.Decorate(context.Background(), plugin.EntryCardDecorateRequest{Entries: []plugin.EntryCardTarget{
		{ID: 101, FeedID: 3},
	}})
	require.NoError(t, err)
	require.Empty(t, resp.Decorations)

	settings.values["plugin.r18guard.protection"] = "0"
	resp, err = p.Decorate(context.Background(), plugin.EntryCardDecorateRequest{Entries: []plugin.EntryCardTarget{
		{ID: 101, FeedID: 3},
	}})
	require.NoError(t, err)
	require.Empty(t, resp.Decorations)
}

func TestDecorate_损坏JSON按空集不崩(t *testing.T) {
	p, _, _ := newPlugin(nil, `{bad`)

	resp, err := p.Decorate(context.Background(), plugin.EntryCardDecorateRequest{Entries: []plugin.EntryCardTarget{
		{ID: 101, FeedID: 3},
	}})
	require.NoError(t, err)
	require.Empty(t, resp.Decorations)
}

func TestDecorate_空输入返回空(t *testing.T) {
	p, _, _ := newPlugin(nil, `["3"]`)
	resp, err := p.Decorate(context.Background(), plugin.EntryCardDecorateRequest{})
	require.NoError(t, err)
	require.Empty(t, resp.Decorations)
}

func TestMarkFeed_标记与取消(t *testing.T) {
	p, store, _ := newPlugin(nil, "")
	invoke := findAction(t, p, "markFeed")

	res, err := invoke.Invoke(context.Background(), plugin.InvokeRequest{
		Selection: plugin.Selection{FeedIDs: []int64{3, 12}},
	})
	require.NoError(t, err)
	require.Equal(t, plugin.ResultKindToast, res.Kind)
	require.Contains(t, res.Refresh, "decorations")
	marked := markedSet(t, store)
	require.True(t, marked["3"])
	require.True(t, marked["12"])

	unmark := findAction(t, p, "unmarkFeed")
	_, err = unmark.Invoke(context.Background(), plugin.InvokeRequest{
		Selection: plugin.Selection{FeedIDs: []int64{3}},
	})
	require.NoError(t, err)
	marked = markedSet(t, store)
	require.False(t, marked["3"])
	require.True(t, marked["12"])
}

func TestMarkFolder_包含子文件夹订阅(t *testing.T) {
	feeds := []plugin.HostFeed{
		{ID: "1", Title: "A", FolderID: "1"},
		{ID: "2", Title: "B", FolderID: "2"},
		{ID: "3", Title: "C", FolderID: "3"},
		{ID: "4", Title: "D", FolderID: "4"},
	}
	folders := []plugin.HostFolder{
		{ID: "1", Name: "根"},
		{ID: "2", Name: "子", ParentID: "1"},
		{ID: "3", Name: "孙", ParentID: "2"},
		{ID: "4", Name: "别的根"},
	}
	p, store, _ := newPluginWithFolders(feeds, folders, "")
	invoke := findAction(t, p, "markFolder")

	res, err := invoke.Invoke(context.Background(), plugin.InvokeRequest{
		Selection: plugin.Selection{FolderID: ptrInt64(1)},
	})
	require.NoError(t, err)
	require.Contains(t, res.Refresh, "decorations")
	marked := markedSet(t, store)
	require.True(t, marked["1"])
	require.True(t, marked["2"])
	require.True(t, marked["3"], "子文件夹里的订阅也要标记")
	require.False(t, marked["4"])

	unmark := findAction(t, p, "unmarkFolder")
	_, err = unmark.Invoke(context.Background(), plugin.InvokeRequest{
		Selection: plugin.Selection{FolderID: ptrInt64(1)},
	})
	require.NoError(t, err)
	marked = markedSet(t, store)
	require.False(t, marked["1"])
	require.False(t, marked["2"])
	require.False(t, marked["3"])
	require.False(t, marked["4"])
}

func TestFolderDescendantIDs_文件夹成环不死循环(t *testing.T) {
	feeds := []plugin.HostFeed{
		{ID: "1", Title: "A", FolderID: "1"},
		{ID: "2", Title: "B", FolderID: "2"},
	}
	folders := []plugin.HostFolder{
		{ID: "1", Name: "A", ParentID: "2"},
		{ID: "2", Name: "B", ParentID: "1"},
	}
	p, store, _ := newPluginWithFolders(feeds, folders, "")
	invoke := findAction(t, p, "markFolder")

	res, err := invoke.Invoke(context.Background(), plugin.InvokeRequest{
		Selection: plugin.Selection{FolderID: ptrInt64(1)},
	})
	require.NoError(t, err)
	require.Contains(t, res.Refresh, "decorations")
	marked := markedSet(t, store)
	require.True(t, marked["1"])
	require.True(t, marked["2"])
}

func TestFolderAction_空文件夹返回提示(t *testing.T) {
	feeds := []plugin.HostFeed{{ID: "3", Title: "C", FolderID: "2"}}
	p, _, _ := newPlugin(feeds, "")
	invoke := findAction(t, p, "markFolder")

	res, err := invoke.Invoke(context.Background(), plugin.InvokeRequest{
		Selection: plugin.Selection{FolderID: ptrInt64(1)},
	})
	require.NoError(t, err)
	require.Equal(t, plugin.ResultKindToast, res.Kind)
	require.Contains(t, res.Message, "没有订阅")
	require.Empty(t, res.Refresh)
}

func TestFeedAction_空选择报错(t *testing.T) {
	p, _, _ := newPlugin(nil, "")
	invoke := findAction(t, p, "markFeed")

	_, err := invoke.Invoke(context.Background(), plugin.InvokeRequest{})
	require.Error(t, err)
}

func TestFolderAction_未选文件夹报错(t *testing.T) {
	p, _, _ := newPlugin(nil, "")
	invoke := findAction(t, p, "markFolder")

	_, err := invoke.Invoke(context.Background(), plugin.InvokeRequest{})
	require.Error(t, err)
	require.Contains(t, err.Error(), "文件夹")
}

func TestAction_Execute返回不支持错误(t *testing.T) {
	p, _, _ := newPlugin(nil, "")
	for _, act := range p.Actions() {
		require.Error(t, act.Execute(context.Background(), plugin.ActionRequest{}))
	}
}

func TestSortNumericAsc(t *testing.T) {
	ids := []string{"12", "3", "10", "2"}
	sortNumericAsc(ids)
	require.Equal(t, []string{"2", "3", "10", "12"}, ids)
}

func TestMeta_与Manifest一致(t *testing.T) {
	p := New(nil, nil)
	m := p.Meta()
	require.Equal(t, "r18guard", m.ID)
	require.Equal(t, "0.0.1", m.Version)
	require.Equal(t, "0.1.8", m.SDKVersion)
	require.Equal(t, "1.4.9-dev.55", m.MinHostVersion)
	require.Equal(t, plugin.TransportHTTP, m.Transport)
	require.Contains(t, m.Permissions, plugin.PermissionData)
	require.Contains(t, m.Permissions, plugin.PermissionFeedsRead)
	require.Contains(t, m.Permissions, plugin.PermissionEntryCardDecorate)

	contrib := p.Contributions()
	require.Len(t, contrib, 6)
	byAction := map[string]plugin.Contribution{}
	for _, c := range contrib {
		byAction[c.Action] = c
	}
	require.Equal(t, plugin.SurfaceFeedContextMenu, byAction["markFeed"].Surface)
	require.Equal(t, plugin.SelectionSingle, byAction["markFeed"].Selection)
	require.Equal(t, plugin.SurfaceFolderContextMenu, byAction["markFolder"].Surface)
	require.Equal(t, plugin.SelectionNone, byAction["markFolder"].Selection)
	require.Equal(t, plugin.SurfaceFeedEdit, byAction["feedPanel"].Surface)
	require.True(t, byAction["feedPanel"].Panel)
	require.Equal(t, plugin.SelectionSingle, byAction["feedPanel"].Selection)
	require.Equal(t, plugin.SurfaceFolderEdit, byAction["folderPanel"].Surface)
	require.True(t, byAction["folderPanel"].Panel)
	require.Equal(t, plugin.SelectionNone, byAction["folderPanel"].Selection)
}

func decodePanel(t *testing.T, res plugin.InvokeResult) plugin.PanelSpec {
	t.Helper()
	require.Equal(t, plugin.ResultKindPanel, res.Kind)
	var spec plugin.PanelSpec
	require.NoError(t, json.Unmarshal(res.Payload, &spec))
	require.Len(t, spec.Sections, 1)
	require.Equal(t, "info", spec.Sections[0].Type)
	require.Len(t, spec.Sections[0].Groups, 1)
	return spec
}

func TestFeedPanel_读取与切换(t *testing.T) {
	p, store, _ := newPlugin(nil, `["12"]`)
	invoke := findAction(t, p, "feedPanel")

	res, err := invoke.Invoke(context.Background(), plugin.InvokeRequest{
		Selection: plugin.Selection{FeedIDs: []int64{3}},
	})
	require.NoError(t, err)
	spec := decodePanel(t, res)
	group := spec.Sections[0].Groups[0]
	require.Equal(t, "marked", group.Toggle.Key)
	require.False(t, group.Toggle.Checked)
	require.Equal(t, "feedPanel", group.Toggle.Action.Action)

	// 面板开关写入：带 {marked: true} -> 落库 + toast + decorations 刷新
	res, err = invoke.Invoke(context.Background(), plugin.InvokeRequest{
		Selection: plugin.Selection{FeedIDs: []int64{3}},
		Params:    map[string]any{"marked": true},
	})
	require.NoError(t, err)
	require.Equal(t, plugin.ResultKindToast, res.Kind)
	require.Contains(t, res.Message, "已将该订阅标记为 R18")
	require.Contains(t, res.Refresh, "decorations")
	require.True(t, markedSet(t, store)["3"])

	res, err = invoke.Invoke(context.Background(), plugin.InvokeRequest{
		Selection: plugin.Selection{FeedIDs: []int64{3}},
	})
	require.NoError(t, err)
	require.True(t, decodePanel(t, res).Sections[0].Groups[0].Toggle.Checked)

	res, err = invoke.Invoke(context.Background(), plugin.InvokeRequest{
		Selection: plugin.Selection{FeedIDs: []int64{3}},
		Params:    map[string]any{"marked": false},
	})
	require.NoError(t, err)
	require.Contains(t, res.Message, "已取消该订阅的 R18 标记")
	require.False(t, markedSet(t, store)["3"])

	// 未选订阅报错
	_, err = invoke.Invoke(context.Background(), plugin.InvokeRequest{})
	require.Error(t, err)
}

func TestFolderPanel_部分标记与全部标记取消(t *testing.T) {
	feeds := []plugin.HostFeed{
		{ID: "1", Title: "A", FolderID: "1"},
		{ID: "2", Title: "B", FolderID: "2"},
		{ID: "3", Title: "C", FolderID: "3"},
		{ID: "4", Title: "D", FolderID: "9"},
	}
	folders := []plugin.HostFolder{
		{ID: "1", Name: "根"},
		{ID: "2", Name: "子", ParentID: "1"},
		{ID: "3", Name: "孙", ParentID: "2"},
		{ID: "9", Name: "别的根"},
	}
	p, store, _ := newPluginWithFolders(feeds, folders, `["2"]`)
	invoke := findAction(t, p, "folderPanel")

	res, err := invoke.Invoke(context.Background(), plugin.InvokeRequest{
		Selection: plugin.Selection{FolderID: ptrInt64(1)},
	})
	require.NoError(t, err)
	spec := decodePanel(t, res)
	section := spec.Sections[0]
	group := section.Groups[0]
	require.False(t, group.Toggle.Checked, "只标记 1/3 时开关视为未全部开启")
	require.Contains(t, section.Description.Literal, "共 3 个订阅")
	require.Contains(t, section.Description.Literal, "其中 1 个已标记")
	require.Empty(t, group.Description.Literal, "说明放段级，开关关闭折叠组时也始终可见")
	require.Equal(t, "已标记 1 / 3", group.Badges[0].Label.Literal)
	require.Empty(t, group.Actions)
	require.Len(t, section.Actions, 2)
	require.Equal(t, "mark-all", section.Actions[0].ID)
	require.Equal(t, true, section.Actions[0].Params["marked"])
	require.Equal(t, "unmark-all", section.Actions[1].ID)
	require.Equal(t, false, section.Actions[1].Params["marked"])

	// 开关打开：补标剩余两个，包含子/孙文件夹里的订阅，不碰外部 feed
	res, err = invoke.Invoke(context.Background(), plugin.InvokeRequest{
		Selection: plugin.Selection{FolderID: ptrInt64(1)},
		Params:    map[string]any{"marked": true},
	})
	require.NoError(t, err)
	require.Equal(t, plugin.ResultKindToast, res.Kind)
	require.Contains(t, res.Refresh, "decorations")
	marked := markedSet(t, store)
	require.True(t, marked["1"] && marked["2"] && marked["3"])
	require.False(t, marked["4"])

	res, err = invoke.Invoke(context.Background(), plugin.InvokeRequest{
		Selection: plugin.Selection{FolderID: ptrInt64(1)},
	})
	require.NoError(t, err)
	section = decodePanel(t, res).Sections[0]
	group = section.Groups[0]
	require.True(t, group.Toggle.Checked)
	require.Contains(t, section.Description.Literal, "已全部标记")
	require.Empty(t, section.Actions)

	// 开关关闭：全部取消
	res, err = invoke.Invoke(context.Background(), plugin.InvokeRequest{
		Selection: plugin.Selection{FolderID: ptrInt64(1)},
		Params:    map[string]any{"marked": false},
	})
	require.NoError(t, err)
	require.Contains(t, res.Message, "已取消文件夹（含子文件夹）下 3 个订阅的 R18 标记")
	require.False(t, markedSet(t, store)["1"])

	// 未选文件夹报错
	_, err = invoke.Invoke(context.Background(), plugin.InvokeRequest{})
	require.Error(t, err)
}

func TestFolderPanel_空文件夹(t *testing.T) {
	feeds := []plugin.HostFeed{{ID: "3", Title: "C", FolderID: "2"}}
	p, _, _ := newPlugin(feeds, "")
	invoke := findAction(t, p, "folderPanel")

	res, err := invoke.Invoke(context.Background(), plugin.InvokeRequest{
		Selection: plugin.Selection{FolderID: ptrInt64(1)},
	})
	require.NoError(t, err)
	section := decodePanel(t, res).Sections[0]
	group := section.Groups[0]
	require.Nil(t, group.Toggle, "空文件夹不显示开关")
	require.Empty(t, section.Description.Literal)
	require.Contains(t, group.Description.Literal, "没有订阅")

	res, err = invoke.Invoke(context.Background(), plugin.InvokeRequest{
		Selection: plugin.Selection{FolderID: ptrInt64(1)},
		Params:    map[string]any{"marked": true},
	})
	require.NoError(t, err)
	require.Equal(t, plugin.ResultKindToast, res.Kind)
	require.Contains(t, res.Message, "没有订阅")
}
