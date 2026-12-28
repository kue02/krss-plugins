package plugin

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/model"
)

func testWriteJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func testWriteError(w http.ResponseWriter, status int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func testLastSegment(p string) string {
	p = strings.TrimSuffix(p, "/")
	i := strings.LastIndex(p, "/")
	return p[i+1:]
}

// 外部 HTTP 插件端到端（P4-3 / P4-5）：起一个假插件 HTTP 服务（Unix socket），
// 经 remote_extensions.go 适配器真正发 RPC，验证任务处理器与流水线阶段生效、回写 entry/feed、
// 错误与超时被隔离到本次调用。

type extPluginEnv struct {
	client *RemoteClient
	p      *remotePlugin
	srv    *http.Server
}

// startExtPlugin 按给定 mux 起一个假插件进程；返回适配器与客户端。
// mux 由用例自定义 /meta、/tasks/*、/capabilities/* 行为。
func startExtPlugin(t *testing.T, mux http.Handler) *extPluginEnv {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "krss-sock")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "p.sock")
	ln, err := net.Listen("unix", socket)
	require.NoError(t, err)

	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	client := newRemoteClient(socket, "tok", 300*time.Millisecond, 5*time.Minute)
	plug, err := client.Plugin(context.Background())
	require.NoError(t, err)
	return &extPluginEnv{client: client, p: plug.(*remotePlugin), srv: srv}
}

// metaMux 一个最通用的假插件 mux：按 handler 名 / 阶段名分支。
// taskHandlers: echo / fail / slow；pipeline stages: enrich / fail / slow。
func metaMux(t *testing.T) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("/meta", func(w http.ResponseWriter, _ *http.Request) {
		testWriteJSON(w, metaResponse{
			ID: "fake-external",
			TaskHandlers: []TaskHandlerMeta{
				{ID: "echo"}, {ID: "fail"}, {ID: "slow"},
			},
			PipelineStages: []remoteStage{
				{Name: StageEntryEnrich}, {Name: StageEntryClassify}, {Name: StageRank},
			},
		})
	})

	mux.HandleFunc(RouteTasks, func(w http.ResponseWriter, r *http.Request) {
		handler := testLastSegment(r.URL.Path)
		var req TaskRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch handler {
		case "echo":
			testWriteJSON(w, TaskResult{Output: json.RawMessage(`{"echo":"back"}`), Progress: 100})
		case "fail":
			testWriteJSON(w, map[string]string{"error": "task boom"})
		case "slow":
			time.Sleep(500 * time.Millisecond)
			testWriteJSON(w, TaskResult{Output: json.RawMessage(`{"slow":true}`)})
		default:
			testWriteError(w, http.StatusNotFound, ErrTaskHandlerNotFound)
		}
	})

	mux.HandleFunc(RouteCapabilities, func(w http.ResponseWriter, r *http.Request) {
		key := testLastSegment(r.URL.Path)
		switch key {
		case "pipeline." + StageEntryEnrich:
			var req PipelineContext
			_ = json.NewDecoder(r.Body).Decode(&req)
			title := "enriched"
			req.Entry.Title = &title
			req.Feed.Title = "enriched-feed"
			payload, _ := json.Marshal(map[string]any{"entry": req.Entry, "feed": req.Feed})
			testWriteJSON(w, CapabilityResult{Payload: payload})
		case "pipeline." + StageEntryClassify:
			testWriteJSON(w, map[string]string{"error": "stage boom"})
		case "pipeline." + StageRank:
			time.Sleep(500 * time.Millisecond)
			testWriteJSON(w, CapabilityResult{Payload: json.RawMessage(`{}`)})
		default:
			testWriteError(w, http.StatusNotFound, ErrCapabilityUnknown)
		}
	})
	return mux
}

func TestRemoteTaskHandler_RoundTrip(t *testing.T) {
	env := startExtPlugin(t, metaMux(t))
	handlers := env.p.TaskHandlers()
	require.Len(t, handlers, 3)

	byID := map[string]TaskHandler{}
	for _, h := range handlers {
		byID[h.HandlerID()] = h
	}

	// 成功：RPC 往返，结果回传。
	res, err := byID["echo"].Run(context.Background(), TaskRequest{Handler: "echo", Input: json.RawMessage(`{"in":1}`)})
	require.NoError(t, err)
	require.Equal(t, 100, res.Progress)
	require.JSONEq(t, `{"echo":"back"}`, string(res.Output))

	// 失败：插件回 error，适配器翻成 error，不 panic。
	_, err = byID["fail"].Run(context.Background(), TaskRequest{Handler: "fail"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "task boom")
}

func TestRemoteTaskHandler_TimeoutIsolation(t *testing.T) {
	env := startExtPlugin(t, metaMux(t))
	var slow TaskHandler
	for _, h := range env.p.TaskHandlers() {
		if h.HandlerID() == "slow" {
			slow = h
		}
	}
	require.NotNil(t, slow)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := slow.Run(ctx, TaskRequest{Handler: "slow"})
	require.Error(t, err)
	require.Less(t, time.Since(start), 400*time.Millisecond, "超时应在 ctx 到期后快速返回，不等满 500ms")
}

func TestRemoteTaskHandler_ScheduleRoundTrip(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/meta", func(w http.ResponseWriter, _ *http.Request) {
		testWriteJSON(w, metaResponse{
			ID: "fake-sched",
			TaskHandlers: []TaskHandlerMeta{
				{ID: "cron", Schedule: &TaskSchedule{IntervalSeconds: 300, RunOnStart: true}},
				{ID: "manual"},
			},
		})
	})
	env := startExtPlugin(t, mux)

	byID := map[string]TaskHandler{}
	for _, h := range env.p.TaskHandlers() {
		byID[h.HandlerID()] = h
	}

	scheduled, ok := byID["cron"].(ScheduledTaskHandler)
	require.True(t, ok)
	require.NotNil(t, scheduled.TaskSchedule())
	require.Equal(t, 300, scheduled.TaskSchedule().IntervalSeconds)
	require.True(t, scheduled.TaskSchedule().RunOnStart)

	manual, ok := byID["manual"].(ScheduledTaskHandler)
	require.True(t, ok)
	require.Nil(t, manual.TaskSchedule())
}

func TestRemotePipelineStage_RoundTripWritesBack(t *testing.T) {
	env := startExtPlugin(t, metaMux(t))
	stages := env.p.PipelineStages()
	require.NotEmpty(t, stages)

	var enrich PipelineStage
	for _, s := range stages {
		if s.StageName() == StageEntryEnrich {
			enrich = s
		}
	}
	require.NotNil(t, enrich)

	in := PipelineContext{
		Stage: StageEntryEnrich,
		Feed:  model.Feed{Title: "orig-feed"},
		Entry: model.Entry{Title: strPtr("orig")},
	}
	out, err := enrich.Process(context.Background(), in)
	require.NoError(t, err)
	require.NotNil(t, out.Entry.Title)
	require.Equal(t, "enriched", *out.Entry.Title)
	require.Equal(t, "enriched-feed", out.Feed.Title)
}

func TestRemotePipelineStage_ErrorAndTimeoutIsolated(t *testing.T) {
	env := startExtPlugin(t, metaMux(t))
	stages := map[string]PipelineStage{}
	for _, s := range env.p.PipelineStages() {
		stages[s.StageName()] = s
	}

	// 失败：插件回 error，阶段处理器返回 error，不抛 panic。
	_, err := stages[StageEntryClassify].Process(context.Background(), PipelineContext{Stage: StageEntryClassify})
	require.Error(t, err)
	require.Contains(t, err.Error(), "stage boom")

	// 超时：慢阶段 + 短 ctx，快速返回 error。
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = stages[StageRank].Process(ctx, PipelineContext{Stage: StageRank})
	require.Error(t, err)
	require.Less(t, time.Since(start), 400*time.Millisecond)
}

func strPtr(s string) *string { return &s }
