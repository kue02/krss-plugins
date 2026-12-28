package sdk

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/plugin"
)

type serveTaskHandler struct {
	id       string
	schedule *plugin.TaskSchedule
}

func (h *serveTaskHandler) HandlerID() string { return h.id }

func (h *serveTaskHandler) TaskSchedule() *plugin.TaskSchedule { return h.schedule }

func (h *serveTaskHandler) Run(_ context.Context, _ plugin.TaskRequest) (plugin.TaskResult, error) {
	return plugin.TaskResult{}, nil
}

type serveTaskPlugin struct {
	plainTestPlugin
	handlers []plugin.TaskHandler
}

func (p *serveTaskPlugin) TaskHandlers() []plugin.TaskHandler { return p.handlers }

func TestServeMeta_TaskHandlersReportSchedule(t *testing.T) {
	p := &serveTaskPlugin{
		handlers: []plugin.TaskHandler{
			&serveTaskHandler{id: "cron", schedule: &plugin.TaskSchedule{IntervalSeconds: 300, RunOnStart: true}},
		},
	}
	h := newCapHandler(t, p)

	req := httptest.NewRequest(http.MethodGet, "/meta", nil)
	req.Header.Set("X-Krss-Plugin-Token", capTestToken)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var out metaResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	require.Len(t, out.TaskHandlers, 1)
	require.Equal(t, "cron", out.TaskHandlers[0].ID)
	require.NotNil(t, out.TaskHandlers[0].Schedule)
	require.Equal(t, 300, out.TaskHandlers[0].Schedule.IntervalSeconds)
	require.True(t, out.TaskHandlers[0].Schedule.RunOnStart)
}

func TestServeMeta_LegacyTaskHandlerIDOnlyParses(t *testing.T) {
	// 老插件 /meta 只发 {"id":"..."}：Schedule 缺省 nil，宿主按无周期处理。
	p := &serveTaskPlugin{
		handlers: []plugin.TaskHandler{&serveTaskHandler{id: "manual"}},
	}
	h := newCapHandler(t, p)

	req := httptest.NewRequest(http.MethodGet, "/meta", nil)
	req.Header.Set("X-Krss-Plugin-Token", capTestToken)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var raw map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &raw))
	require.NotNil(t, raw["taskHandlers"])
}
