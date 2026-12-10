package rsshub

// settings.schema 的三个动作：instance.preview / instance.review / instance.apply。
//
// 数据流（设计 §4.3）：设置页 action 声明 feeds:read 后，宿主把全量 Feeds 注入 InvokeRequest；
// preview / review 只读，返回结构化载荷给界面渲染；apply 声明 feeds:write，返回 hostOps
// 由宿主的 feed 服务真正执行（插件进程不直接写库）。decisions 由宿主从 review 的提交带回 Params。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/kue02/krss/sdk/model"
	"github.com/kue02/krss/sdk/plugin"
)

// 编译期确认三个动作都实现 Action + Invoker（宿主按 /actions/<id>/invoke 找到它们）。
var (
	_ plugin.Action  = previewAction{}
	_ plugin.Invoker = previewAction{}
	_ plugin.Action  = reviewAction{}
	_ plugin.Invoker = reviewAction{}
	_ plugin.Action  = applyAction{}
	_ plugin.Invoker = applyAction{}
)

const settingsActionHint = "该动作仅用于设置页（settings.schema）直调，不能配进自动化规则"

// ---- InvokeResult 载荷（Kind = preview / review / hostOps）----

type previewRow struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
	Status string `json:"status,omitempty"` // add | del | conflict | same
}

type previewPayload struct {
	Title string       `json:"title"`
	Rows  []previewRow `json:"rows"`
}

type reviewRowAction struct {
	ID    string `json:"id"` // merge | skip
	Label string `json:"label"`
}

type reviewRow struct {
	ID      string            `json:"id"`
	Label   string            `json:"label"`
	Detail  string            `json:"detail,omitempty"`
	Actions []reviewRowAction `json:"actions"`
}

type reviewPayload struct {
	Title        string      `json:"title"`
	Rows         []reviewRow `json:"rows"`
	SubmitAction string      `json:"submitAction"`
}

// hostOp 宿主执行的一条 feed 写操作（§4.2：feed.updateUrl / feed.merge）。
type hostOp struct {
	Op           string `json:"op"`
	FeedID       int64  `json:"feedId,omitempty"`
	URL          string `json:"url,omitempty"`
	SourceFeedID int64  `json:"sourceFeedId,omitempty"`
	TargetFeedID int64  `json:"targetFeedId,omitempty"`
}

type hostOpsPayload struct {
	Ops []hostOp `json:"ops"`
}

// instanceSettings 读本插件设置里的实例地址与 ACCESS_KEY（裸键，存储层已加 plugin.rsshub. 前缀）。
func instanceSettings(ctx context.Context) (base, accessKey string) {
	settings := Plugin{}.settings()
	return settings.Get(ctx, "base_url"), settings.Get(ctx, "access_key")
}

// pendingItem 一条会变化的改写项。
type pendingItem struct {
	Feed   model.Feed
	Target string // 改写后的 URL
}

// pendingRewrites 计算所有「会变化」的改写项（与 TS 的 pending 一致：改写结果非空且 != 原 URL）。
func pendingRewrites(feeds []model.Feed, base, accessKey string) []pendingItem {
	items := make([]pendingItem, 0)
	for _, feed := range feeds {
		next := rewriteRssHubURL(feed.URL, base, accessKey, nil)
		if next == "" || next == feed.URL {
			continue
		}
		items = append(items, pendingItem{Feed: feed, Target: next})
	}
	return items
}

// findConflict 找「其它已存在 feed」里 URL 恰好等于目标改写 URL 的那条（冲突目标）。
func findConflict(feeds []model.Feed, sourceID int64, targetURL string) (model.Feed, bool) {
	for _, feed := range feeds {
		if feed.ID == sourceID {
			continue
		}
		if feed.URL == targetURL {
			return feed, true
		}
	}
	return model.Feed{}, false
}

// ---- instance.preview ----

type previewAction struct{}

func (previewAction) ID() string             { return "instance.preview" }
func (previewAction) Label() string          { return "预览改写" }
func (previewAction) Fields() []plugin.Field { return nil }

func (previewAction) Execute(context.Context, plugin.ActionRequest) error {
	return errors.New(settingsActionHint)
}

func (previewAction) Invoke(ctx context.Context, req plugin.InvokeRequest) (plugin.InvokeResult, error) {
	base, accessKey := instanceSettings(ctx)
	if strings.TrimSpace(base) == "" {
		return plugin.InvokeResult{}, errors.New("请先填写 RSSHub 实例地址")
	}
	rows := make([]previewRow, 0)
	for _, item := range pendingRewrites(req.Feeds, base, accessKey) {
		rows = append(rows, previewRow{
			ID:     strconv.FormatInt(item.Feed.ID, 10),
			Label:  item.Feed.Title,
			Detail: item.Feed.URL + " → " + item.Target,
			Status: "add",
		})
	}
	payload, err := json.Marshal(previewPayload{Title: "预览改写", Rows: rows})
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	return plugin.InvokeResult{Kind: "preview", Payload: payload}, nil
}

// ---- instance.review ----

type reviewAction struct{}

func (reviewAction) ID() string             { return "instance.review" }
func (reviewAction) Label() string          { return "冲突合并" }
func (reviewAction) Fields() []plugin.Field { return nil }

func (reviewAction) Execute(context.Context, plugin.ActionRequest) error {
	return errors.New(settingsActionHint)
}

// Invoke 返回冲突项（改写后的 URL 已被另一条既有订阅占用）。每行带「合并 / 跳过」两个动作，
// 提交目标动作是 instance.apply（宿主把选中的决定拼成 params.decisions 再调用它）。
func (reviewAction) Invoke(ctx context.Context, req plugin.InvokeRequest) (plugin.InvokeResult, error) {
	base, accessKey := instanceSettings(ctx)
	if strings.TrimSpace(base) == "" {
		return plugin.InvokeResult{}, errors.New("请先填写 RSSHub 实例地址")
	}
	rows := make([]reviewRow, 0)
	for _, item := range pendingRewrites(req.Feeds, base, accessKey) {
		target, ok := findConflict(req.Feeds, item.Feed.ID, item.Target)
		if !ok {
			continue // 非冲突项：由 apply 自动 updateUrl，不必在对话框里让用户选
		}
		rows = append(rows, reviewRow{
			ID:     strconv.FormatInt(item.Feed.ID, 10),
			Label:  item.Feed.Title,
			Detail: item.Feed.URL + " → " + item.Target + "（与「" + target.Title + "」冲突）",
			Actions: []reviewRowAction{
				{ID: "merge", Label: "合并"},
				{ID: "skip", Label: "跳过"},
			},
		})
	}
	payload, err := json.Marshal(reviewPayload{
		Title:        "冲突合并",
		Rows:         rows,
		SubmitAction: "instance.apply",
	})
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	return plugin.InvokeResult{Kind: "review", Payload: payload}, nil
}

// ---- instance.apply ----

type applyAction struct{}

func (applyAction) ID() string             { return "instance.apply" }
func (applyAction) Label() string          { return "应用改写" }
func (applyAction) Fields() []plugin.Field { return nil }

func (applyAction) Execute(context.Context, plugin.ActionRequest) error {
	return errors.New(settingsActionHint)
}

// Invoke 生成 hostOps：非冲突项 → feed.updateUrl；冲突项按 decisions[id] 决定：
// merge → feed.merge（target 从当前 Feeds 里按改写后 URL 找到），其余（skip / 未决策）→ 跳过。
func (applyAction) Invoke(ctx context.Context, req plugin.InvokeRequest) (plugin.InvokeResult, error) {
	base, accessKey := instanceSettings(ctx)
	if strings.TrimSpace(base) == "" {
		return plugin.InvokeResult{}, errors.New("请先填写 RSSHub 实例地址")
	}
	decisions := parseDecisions(req.Params)
	ops := make([]hostOp, 0)
	skipped := 0
	for _, item := range pendingRewrites(req.Feeds, base, accessKey) {
		target, conflict := findConflict(req.Feeds, item.Feed.ID, item.Target)
		if conflict {
			switch decisions[strconv.FormatInt(item.Feed.ID, 10)] {
			case "merge":
				ops = append(ops, hostOp{
					Op:           "feed.merge",
					SourceFeedID: item.Feed.ID,
					TargetFeedID: target.ID,
				})
			default:
				skipped++
			}
			continue
		}
		ops = append(ops, hostOp{Op: "feed.updateUrl", FeedID: item.Feed.ID, URL: item.Target})
	}
	payload, err := json.Marshal(hostOpsPayload{Ops: ops})
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	result := plugin.InvokeResult{Kind: "hostOps", Payload: payload}
	if skipped > 0 {
		result.Message = fmt.Sprintf("已跳过 %d 条冲突项", skipped)
	}
	return result, nil
}

// parseDecisions 从 Params.decisions 解析 {id, action} 数组为 id→action 映射。
// id 优先按字符串取（19 位 Snowflake id 走 JSON number 会丢精度）；action 取 merge / skip。
func parseDecisions(params map[string]any) map[string]string {
	out := make(map[string]string)
	if params == nil {
		return out
	}
	raw, ok := params["decisions"]
	if !ok {
		return out
	}
	list, ok := raw.([]any)
	if !ok {
		return out
	}
	for _, entry := range list {
		item, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		id := paramString(item["id"])
		if id == "" {
			continue
		}
		action, _ := item["action"].(string)
		out[id] = strings.TrimSpace(action)
	}
	return out
}

// paramString 把 Params 里的 id（可能是字符串或 JSON number）转成字符串。
func paramString(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case float64:
		return strconv.FormatInt(int64(typed), 10)
	case int64:
		return strconv.FormatInt(typed, 10)
	case json.Number:
		return typed.String()
	default:
		return ""
	}
}
