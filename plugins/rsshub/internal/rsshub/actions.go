package rsshub

// settings.schema 的动作：instance.preview / instance.apply（apply 首轮无冲突时直接 hostOps，
// 有冲突时返回 review 对话框，用户确认后再带 decisions 调一次 apply）。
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

// 编译期确认动作都实现 Action + Invoker（宿主按 /actions/<id>/invoke 找到它们）。
var (
	_ plugin.Action  = previewAction{}
	_ plugin.Invoker = previewAction{}
	_ plugin.Action  = applyAction{}
	_ plugin.Invoker = applyAction{}
	_ plugin.Action  = urlRewriteAction{}
	_ plugin.Invoker = urlRewriteAction{}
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

// urlRewritePayload 地址改写 hook 的回包（kind=urlRewrite）：
// url 为改写后的地址；未配置实例 / 不匹配 / 无效 URL / 换了等于没换时 url 为空、changed=false。
type urlRewritePayload struct {
	URL     string `json:"url"`
	Changed bool   `json:"changed"`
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
func (previewAction) Label() string          { return "预览可改写的订阅" }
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

// ---- 冲突对话框（无 decisions 且存在冲突时由 instance.apply 返回）----

// statOf 取某订阅的条目/星标统计；FeedStats 缺失或没有该 id 时返回零值，不 panic。
func statOf(stats map[string]plugin.FeedStat, id int64) plugin.FeedStat {
	if stats == nil {
		return plugin.FeedStat{}
	}
	return stats[strconv.FormatInt(id, 10)]
}

// mergeDetail 复刻 settings.rsshub_merge_line 的语义：
// 「source（N 条 / M 星标）→ 并入 target（N 条 / M 星标）」。
// 条数/星标取自宿主注入的 InvokeRequest.FeedStats（键 = feed id 字符串），取不到按 0。
func mergeDetail(stats map[string]plugin.FeedStat, source, target model.Feed) string {
	s := statOf(stats, source.ID)
	t := statOf(stats, target.ID)
	return fmt.Sprintf("%s（%d 条 / %d 星标）→ 并入 %s（%d 条 / %d 星标）",
		source.Title, s.Entries, s.Starred, target.Title, t.Entries, t.Starred)
}

// conflictReviewRows 生成冲突提示行（每行 merge / skip 两个选项）。非冲突项不进对话框，
// 由 apply 直接 updateUrl。
func conflictReviewRows(stats map[string]plugin.FeedStat, feeds []model.Feed, items []pendingItem) []reviewRow {
	rows := make([]reviewRow, 0)
	for _, item := range items {
		target, ok := findConflict(feeds, item.Feed.ID, item.Target)
		if !ok {
			continue
		}
		rows = append(rows, reviewRow{
			ID:     strconv.FormatInt(item.Feed.ID, 10),
			Label:  item.Feed.Title,
			Detail: mergeDetail(stats, item.Feed, target),
			Actions: []reviewRowAction{
				{ID: "merge", Label: "合并"},
				{ID: "skip", Label: "跳过"},
			},
		})
	}
	return rows
}

// ---- instance.apply ----

type applyAction struct{}

func (applyAction) ID() string             { return "instance.apply" }
func (applyAction) Label() string          { return "换到该实例" }
func (applyAction) Fields() []plugin.Field { return nil }

func (applyAction) Execute(context.Context, plugin.ActionRequest) error {
	return errors.New(settingsActionHint)
}

// Invoke 兼两种入参（对齐旧 RssHubSettingsSection 的「换到该实例」按钮）：
//   - 无 Params.decisions（首轮点按钮）：先探测冲突。有冲突 → 返回 {kind:"review", ...,
//     submitAction:"instance.apply"} 让宿主弹「换链接后与已有订阅重复」对话框；无冲突 → 直接
//     返回 {kind:"hostOps"}（非冲突项全部 feed.updateUrl）。
//   - 有 Params.decisions（用户在冲突对话框确认后回传）：按决策出 hostOps——非冲突项 updateUrl，
//     冲突项 merge → feed.merge（target 从当前 Feeds 按改写后 URL 找到），skip/未决策 → 跳过。
func (applyAction) Invoke(ctx context.Context, req plugin.InvokeRequest) (plugin.InvokeResult, error) {
	base, accessKey := instanceSettings(ctx)
	if strings.TrimSpace(base) == "" {
		return plugin.InvokeResult{}, errors.New("请先填写 RSSHub 实例地址")
	}
	items := pendingRewrites(req.Feeds, base, accessKey)
	decisions := parseDecisions(req.Params)

	if len(decisions) == 0 {
		if rows := conflictReviewRows(req.FeedStats, req.Feeds, items); len(rows) > 0 {
			payload, err := json.Marshal(reviewPayload{
				Title:        "换链接后与已有订阅重复",
				Rows:         rows,
				SubmitAction: "instance.apply",
			})
			if err != nil {
				return plugin.InvokeResult{}, err
			}
			return plugin.InvokeResult{Kind: "review", Payload: payload}, nil
		}
		ops := make([]hostOp, 0, len(items))
		for _, item := range items {
			ops = append(ops, hostOp{Op: "feed.updateUrl", FeedID: item.Feed.ID, URL: item.Target})
		}
		return buildHostOpsResult(ops, 0)
	}

	ops := make([]hostOp, 0)
	skipped := 0
	for _, item := range items {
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
	return buildHostOpsResult(ops, skipped)
}

func buildHostOpsResult(ops []hostOp, skipped int) (plugin.InvokeResult, error) {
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

// ---- url.rewrite（添加订阅等链路的地址改写 hook，宿主后台直调，不进设置页按钮）----

// urlRewriteAction 把传入的订阅地址换到自有实例。与 instance.preview/apply 不同：
// 它不读 Feeds、不要求动作级权限，只收宿主传入的 url 并读本插件设置；未配置实例 / 不匹配 /
// 无效地址 / 换了等于没换都回 changed=false，由宿主回落原地址，不报错。
type urlRewriteAction struct{}

func (urlRewriteAction) ID() string             { return "url.rewrite" }
func (urlRewriteAction) Label() string          { return "地址改写" }
func (urlRewriteAction) Fields() []plugin.Field { return nil }

func (urlRewriteAction) Execute(context.Context, plugin.ActionRequest) error {
	return errors.New(settingsActionHint)
}

func (urlRewriteAction) Invoke(ctx context.Context, req plugin.InvokeRequest) (plugin.InvokeResult, error) {
	raw := paramString(req.Params["url"])
	base, accessKey := instanceSettings(ctx)
	next := rewriteRssHubURL(raw, strings.TrimSpace(base), accessKey, nil)
	changed := next != "" && next != raw
	if !changed {
		next = ""
	}
	payload, err := json.Marshal(urlRewritePayload{URL: next, Changed: changed})
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	return plugin.InvokeResult{Kind: "urlRewrite", Payload: payload}, nil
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
