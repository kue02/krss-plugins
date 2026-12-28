package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/kue02/krss/sdk/model"
)

// 外部插件适配器的 P4-3 / P4-4 / P4-5 扩展点实现：与内置轨同一组可选接口，
// 方法体走 Unix socket RPC。宿主注册表分不清对面是内置还是外部。

// Providers 实现 ProviderProvider：清单来自 /meta.providers。
func (p *remotePlugin) Providers() []ProviderDescriptor {
	return NormalizeProviderDescriptors(p.meta.ID, p.meta.Providers)
}

// TaskHandlers 实现 TaskProvider：处理器清单来自 /meta.taskHandlers，本体是 RPC 包装。
func (p *remotePlugin) TaskHandlers() []TaskHandler {
	out := make([]TaskHandler, 0, len(p.meta.TaskHandlers))
	for _, t := range p.meta.TaskHandlers {
		if t.ID != "" {
			out = append(out, &remoteTaskHandler{client: p.client, id: t.ID, schedule: t.Schedule})
		}
	}
	return out
}

// PipelineStages 实现 PipelineProvider：阶段清单来自 /meta.pipelineStages，本体是 RPC 包装。
func (p *remotePlugin) PipelineStages() []PipelineStage {
	out := make([]PipelineStage, 0, len(p.meta.PipelineStages))
	for _, st := range p.meta.PipelineStages {
		if ValidPipelineStage(st.Name) {
			out = append(out, &remotePipelineStage{client: p.client, stage: st.Name})
		}
	}
	return out
}

// remoteTaskHandler 把一个外部插件任务处理器包成进程内 TaskHandler。
type remoteTaskHandler struct {
	client   *RemoteClient
	id       string
	schedule *TaskSchedule
}

func (h *remoteTaskHandler) HandlerID() string { return h.id }

// TaskSchedule 实现 ScheduledTaskHandler：周期声明来自 /meta.taskHandlers 条目。
func (h *remoteTaskHandler) TaskSchedule() *TaskSchedule { return h.schedule }

func (h *remoteTaskHandler) Run(ctx context.Context, req TaskRequest) (TaskResult, error) {
	return h.client.runTask(ctx, h.id, req)
}

// runTask 把一次任务执行 POST 给插件进程的 /tasks/<handler>。
func (c *RemoteClient) runTask(ctx context.Context, handlerID string, req TaskRequest) (TaskResult, error) {
	var out struct {
		Output   json.RawMessage `json:"output"`
		Progress int             `json:"progress"`
		Error    string          `json:"error"`
	}
	if err := c.do(ctx, http.MethodPost, TaskPath(handlerID), req, &out); err != nil {
		return TaskResult{}, err
	}
	if out.Error != "" {
		return TaskResult{}, errors.New(out.Error)
	}
	return TaskResult{Output: out.Output, Progress: out.Progress}, nil
}

// remotePipelineStage 把一个外部插件流水线阶段包成进程内 PipelineStage。
// 走通用能力派发入口 /capabilities/pipeline.<stage>；请求载荷是 PipelineContext，
// 响应 payload 回写 entry / feed。
type remotePipelineStage struct {
	client *RemoteClient
	stage  string
}

func (s *remotePipelineStage) StageName() string { return s.stage }

func (s *remotePipelineStage) Process(ctx context.Context, req PipelineContext) (PipelineContext, error) {
	raw, err := json.Marshal(req)
	if err != nil {
		return req, err
	}
	res, err := s.client.capability(ctx, "pipeline."+s.stage, CapabilityRequest{Payload: raw})
	if err != nil {
		return req, err
	}
	var back struct {
		Entry *model.Entry `json:"entry"`
		Feed  *model.Feed  `json:"feed"`
	}
	if len(res.Payload) > 0 {
		if err := json.Unmarshal(res.Payload, &back); err != nil {
			return req, err
		}
	}
	if back.Entry != nil {
		req.Entry = *back.Entry
	}
	if back.Feed != nil {
		req.Feed = *back.Feed
	}
	return req, nil
}
