package plugin

import (
	"context"
	"encoding/json"

	"github.com/kue02/krss/sdk/model"
)

// 处理流水线（P4-5）：把「抓取 → 入库 → 阅读」链路上的处理点拆成有序阶段，
// 插件按阶段注册处理器；宿主按固定顺序调度，逐阶段超时、panic 恢复、错误隔离，
// 单个阶段 / 单个插件失败只记日志并跳过，绝不影响主流程。

// 流水线阶段（按生命周期顺序排列）。
const (
	// StageFetchRequest 发请求前：改请求头 / URL / 跳过这次抓取。
	StageFetchRequest = "fetch.request"
	// StageFetchResponse 拿到响应后：看状态码 / 响应体，决定是否认这次抓取。
	StageFetchResponse = "fetch.response"
	// StageExtract 正文抽取后：清洗 / 抽取正文 HTML。
	StageExtract = "extract"
	// StageEntryEnrich 条目入库前：补全条目字段（标题 / 摘要 / 缩略图 / 作者）。
	StageEntryEnrich = "entry.enrich"
	// StageEntryClassify 条目入库前：分类 / 打标 / 判定是否保留。
	StageEntryClassify = "entry.classify"
	// StageRank 排序 / 排序权重调整（阅读列表排序前）。
	StageRank = "rank"
)

// PipelineStages 全部阶段的固定顺序（宿主调度与前端展示都用这份）。
var PipelineStages = []string{
	StageFetchRequest,
	StageFetchResponse,
	StageExtract,
	StageEntryEnrich,
	StageEntryClassify,
	StageRank,
}

// ValidPipelineStage 阶段名是不是已知阶段。
func ValidPipelineStage(stage string) bool {
	for _, s := range PipelineStages {
		if s == stage {
			return true
		}
	}
	return false
}

// PipelineContext 一次流水线执行的上下文，在阶段间就地传递。
type PipelineContext struct {
	// Stage 当前阶段（宿主注入；处理器不必填）。
	Stage string `json:"stage"`
	Feed  model.Feed `json:"feed"`
	Entry model.Entry `json:"entry"`
	// Payload 阶段间透传的不透明载荷（key → JSON）；宿主不解释。
	Payload map[string]json.RawMessage `json:"payload,omitempty"`
}

// PipelineStage 一个流水线阶段处理器。
//
// 纪律与 EntryProcessor 一致：出错由宿主隔离（记日志、跳过该阶段），不写库、不抛 panic；
// ctx 带超时与取消，阻塞操作必须尊重 ctx.Done()。
type PipelineStage interface {
	// StageName 所属阶段（必须是 PipelineStages 之一）。
	StageName() string
	// Process 处理上下文；返回处理后的上下文。
	Process(ctx context.Context, req PipelineContext) (PipelineContext, error)
}

// PipelineProvider 可选接口：插件注册一组流水线阶段处理器。
type PipelineProvider interface {
	PipelineStages() []PipelineStage
}
