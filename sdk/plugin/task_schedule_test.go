package plugin_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/plugin"
)

type sdkTaskHandler struct {
	id       string
	schedule *plugin.TaskSchedule
}

func (h *sdkTaskHandler) HandlerID() string { return h.id }

func (h *sdkTaskHandler) TaskSchedule() *plugin.TaskSchedule { return h.schedule }

func (h *sdkTaskHandler) Run(_ context.Context, _ plugin.TaskRequest) (plugin.TaskResult, error) {
	return plugin.TaskResult{}, nil
}

type sdkPlainTaskHandler struct{ id string }

func (h *sdkPlainTaskHandler) HandlerID() string { return h.id }

func (h *sdkPlainTaskHandler) Run(_ context.Context, _ plugin.TaskRequest) (plugin.TaskResult, error) {
	return plugin.TaskResult{}, nil
}

type sdkTaskPlugin struct {
	meta     plugin.Meta
	handlers []plugin.TaskHandler
}

func (p *sdkTaskPlugin) Meta() plugin.Meta                          { return p.meta }
func (p *sdkTaskPlugin) Actions() []plugin.Action                   { return nil }
func (p *sdkTaskPlugin) SettingsSections() []plugin.SettingsSection { return nil }
func (p *sdkTaskPlugin) EntryProcessors() []plugin.EntryProcessor   { return nil }
func (p *sdkTaskPlugin) FetchClassifiers() []plugin.FetchClassifier { return nil }
func (p *sdkTaskPlugin) TaskHandlers() []plugin.TaskHandler         { return p.handlers }

func TestTaskSchedule_ValidThreshold(t *testing.T) {
	var nilSched *plugin.TaskSchedule
	require.False(t, nilSched.Valid())
	require.False(t, (&plugin.TaskSchedule{IntervalSeconds: 0}).Valid())
	require.False(t, (&plugin.TaskSchedule{IntervalSeconds: plugin.MinTaskIntervalSeconds - 1}).Valid())
	require.True(t, (&plugin.TaskSchedule{IntervalSeconds: plugin.MinTaskIntervalSeconds}).Valid())
	require.True(t, (&plugin.TaskSchedule{IntervalSeconds: 3600}).Valid())
}

func TestRegistry_TaskDescriptorsCarrySchedule(t *testing.T) {
	reg := plugin.NewRegistry()
	require.NoError(t, reg.Register(&sdkTaskPlugin{
		meta: plugin.Meta{ID: "p1", Name: "P1", Version: "1.0.0"},
		handlers: []plugin.TaskHandler{
			&sdkTaskHandler{id: "cron", schedule: &plugin.TaskSchedule{IntervalSeconds: 300, RunOnStart: true}},
			&sdkPlainTaskHandler{id: "manual"},
		},
	}))

	descs := reg.TaskDescriptors()
	require.Len(t, descs, 2)
	byID := map[string]plugin.TaskDescriptor{}
	for _, d := range descs {
		byID[d.ID] = d
	}

	cron := byID["cron"]
	require.NotNil(t, cron.Schedule)
	require.Equal(t, 300, cron.Schedule.IntervalSeconds)
	require.True(t, cron.Schedule.RunOnStart)

	require.Nil(t, byID["manual"].Schedule)
}

func TestRegistry_TaskDescriptorsSkipsInvalidSchedule(t *testing.T) {
	reg := plugin.NewRegistry()
	require.NoError(t, reg.Register(&sdkTaskPlugin{
		meta: plugin.Meta{ID: "p1", Name: "P1", Version: "1.0.0"},
		handlers: []plugin.TaskHandler{
			&sdkTaskHandler{id: "too-fast", schedule: &plugin.TaskSchedule{IntervalSeconds: 30}},
		},
	}))

	descs := reg.TaskDescriptors()
	require.Len(t, descs, 1)
	// 描述清单仍列出处理器，但 schedule 不合法；宿主调度器据此跳过。
	require.NotNil(t, descs[0].Schedule)
	require.False(t, descs[0].Schedule.Valid())
}
