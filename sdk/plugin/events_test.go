package plugin_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/kue02/krss/sdk/plugin"
	"github.com/stretchr/testify/require"
)

// 事件订阅注册表与事件名校验。

type eventFixture struct {
	id       string
	events   []string
	received []plugin.Event
}

func (f *eventFixture) Meta() plugin.Meta {
	return plugin.Meta{ID: f.id, Name: "事件夹具", Builtin: true}
}
func (f *eventFixture) Actions() []plugin.Action                   { return nil }
func (f *eventFixture) SettingsSections() []plugin.SettingsSection { return nil }
func (f *eventFixture) EntryProcessors() []plugin.EntryProcessor   { return nil }
func (f *eventFixture) FetchClassifiers() []plugin.FetchClassifier { return nil }

func (f *eventFixture) SubscribedEvents() []string { return f.events }

func (f *eventFixture) HandleEvent(_ context.Context, ev plugin.Event) error {
	f.received = append(f.received, ev)
	return nil
}

func TestRegistry_EventSubscriptions(t *testing.T) {
	sub := &eventFixture{id: "sub", events: []string{plugin.EventEntryCreated, plugin.EventFilterMatched}}
	other := &eventFixture{id: "other", events: []string{plugin.EventRefreshDone}}

	r := plugin.NewRegistry()
	require.NoError(t, r.Register(sub))
	require.NoError(t, r.Register(other))

	require.Equal(t, []string{"sub"}, r.SubscribedPlugins(plugin.EventEntryCreated))
	require.Equal(t, []string{"sub"}, r.SubscribedPlugins(plugin.EventFilterMatched))
	require.Equal(t, []string{"other"}, r.SubscribedPlugins(plugin.EventRefreshDone))

	// 未订阅的事件不出现。
	require.Empty(t, r.SubscribedPlugins(plugin.EventRefreshDone+"x"))

	h, ok := r.LookupEventHandler("sub")
	require.True(t, ok)
	require.NoError(t, h.HandleEvent(context.Background(), plugin.Event{Name: plugin.EventEntryCreated}))
	require.Len(t, sub.received, 1)
}

func TestValidEvent(t *testing.T) {
	require.True(t, plugin.ValidEvent(plugin.EventEntryCreated))
	require.True(t, plugin.ValidEvent(plugin.EventRefreshDone))
	require.True(t, plugin.ValidEvent(plugin.EventFilterMatched))
	require.True(t, plugin.ValidEvent(plugin.EventEntriesBulkChanged))
	require.False(t, plugin.ValidEvent("entry.deleted"))
}

func TestEventEntriesBulkChangedPayload(t *testing.T) {
	raw, err := json.Marshal(plugin.EventEntriesBulkChangedPayload{
		Op:     "opml_import",
		Count:  12,
		Source: "opml",
	})
	require.NoError(t, err)
	require.JSONEq(t, `{"op":"opml_import","count":12,"source":"opml"}`, string(raw))

	// Source 省略时不带出字段。
	raw, err = json.Marshal(plugin.EventEntriesBulkChangedPayload{Op: "backup_restore", Count: 3})
	require.NoError(t, err)
	require.JSONEq(t, `{"op":"backup_restore","count":3}`, string(raw))
}
