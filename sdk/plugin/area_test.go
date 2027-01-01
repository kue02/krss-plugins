package plugin_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/plugin"
)

// 统一形状贡献的契约测试（K1 扩展）。
//
// K0 口径：入口必须有且只有一个、组件树要合法；图标不做白名单校验，原样保留。
// K1 只加「补通用 knob」：入口变体、模态框容器、数据源的搜索 / 页脚 / 失败保留旧结果 / 行态、
// 状态的形状与画法、行内动作的 secondary 样式与过渡态 —— 未知取值一律**丢弃这个取值**，不丢贡献。

func boolPtr(value bool) *bool { return &value }

// queryOnly 一条最小合规的数据源贡献（带 body 的模态框另建）。
func queryOnly() plugin.AreaContribution {
	return plugin.AreaContribution{
		ID:                 "demo",
		Area:               plugin.AreaSettingsAppearance,
		Title:              plugin.T("title"),
		RequirePermissions: []string{plugin.PermissionNetwork},
		Query: &plugin.DataSource{
			Action: "search",
			Item:   plugin.ItemSpec{Component: plugin.ComponentListItem},
		},
	}
}

func normalizedOne(t *testing.T, item plugin.AreaContribution) plugin.AreaContribution {
	t.Helper()
	out := plugin.NormalizeAreaContributions("demo", []plugin.AreaContribution{item}, []string{plugin.PermissionNetwork})
	require.Len(t, out, 1, "贡献不该被丢弃：%s", plugin.AreaContributionProblem(item))
	return out[0]
}

// TestAreaContribution_入口规则 入口必须有一个；modal 可以与 query 共存当外壳。
func TestAreaContribution_入口规则(t *testing.T) {
	withBody := plugin.ModalSpec{
		Title: plugin.T("modal.title"),
		Body:  []plugin.ComponentNode{{Type: plugin.ComponentAlert, Props: map[string]any{"tone": "info", "title": "提示"}}},
	}
	shell := plugin.ModalSpec{Title: plugin.T("modal.title"), Container: "radix"}

	cases := []struct {
		name   string
		item   plugin.AreaContribution
		kept   bool
		reason string
	}{
		{name: "只有 action", item: func() plugin.AreaContribution {
			item := queryOnly()
			item.Query = nil
			item.Action = "open"
			return item
		}(), kept: true},
		{name: "只有 modal（有 body）", item: func() plugin.AreaContribution {
			item := queryOnly()
			item.Query = nil
			item.Modal = &withBody
			return item
		}(), kept: true},
		{name: "只有 query", item: queryOnly(), kept: true},
		{name: "modal 外壳 + query", item: func() plugin.AreaContribution {
			item := queryOnly()
			item.Modal = &shell
			return item
		}(), kept: true},
		{name: "modal（有 body）+ query", item: func() plugin.AreaContribution {
			item := queryOnly()
			item.Modal = &withBody
			return item
		}(), kept: true},
		{name: "modal 没有 body 也没有 query", item: func() plugin.AreaContribution {
			item := queryOnly()
			item.Query = nil
			item.Modal = &shell
			return item
		}(), reason: "modal without body"},
		{name: "action + modal", item: func() plugin.AreaContribution {
			item := queryOnly()
			item.Query = nil
			item.Action = "open"
			item.Modal = &withBody
			return item
		}(), reason: "action cannot be combined"},
		{name: "action + query", item: func() plugin.AreaContribution {
			item := queryOnly()
			item.Action = "open"
			return item
		}(), reason: "action cannot be combined"},
		{name: "一个入口都没有", item: func() plugin.AreaContribution {
			item := queryOnly()
			item.Query = nil
			return item
		}(), reason: "needs one of action / modal / query"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			problem := plugin.AreaContributionProblem(tc.item)
			if tc.kept {
				require.Empty(t, problem)
				require.Len(t, plugin.NormalizeAreaContributions("demo", []plugin.AreaContribution{tc.item}, nil), 1)
				return
			}
			require.Contains(t, problem, tc.reason)
			require.Empty(t, plugin.NormalizeAreaContributions("demo", []plugin.AreaContribution{tc.item}, nil))
		})
	}
}

// TestAreaContribution_变体与容器 入口变体与模态框容器：合法值原样下发，未知值清空（不丢贡献）。
func TestAreaContribution_变体与容器(t *testing.T) {
	item := queryOnly()
	item.Variant = "entry"
	item.Modal = &plugin.ModalSpec{Title: plugin.T("modal.title"), Size: "lg", Container: "radix"}
	item.Query.Container = "heroui"

	got := normalizedOne(t, item)
	require.Equal(t, "entry", got.Variant)
	require.Equal(t, "radix", got.Modal.Container)
	require.Equal(t, "heroui", got.Query.Container)
	require.Empty(t, got.Modal.Body, "modal 与 query 共存时 body 可以为空")

	item.Variant = "card-thing"
	item.Modal.Container = "bootstrap"
	item.Query.Container = "bootstrap"
	got = normalizedOne(t, item)
	require.Empty(t, got.Variant, "未知变体清空")
	require.Empty(t, got.Modal.Container, "未知容器清空")
	require.Empty(t, got.Query.Container, "未知容器清空")
}

// TestDataSource_新增字段归一 数据源的新 knob 原样下发；状态与行内动作的未知取值只清自己。
func TestDataSource_新增字段归一(t *testing.T) {
	item := queryOnly()
	item.Query.Search = &plugin.SearchSpec{Button: plugin.T("search.button"), SubmitOnEnter: boolPtr(true)}
	item.Query.Footer = &plugin.DataFooter{Note: plugin.T("footer.note"), Close: plugin.T("footer.close")}
	item.Query.KeepResultsOnError = boolPtr(true)
	item.Query.RowState = &plugin.RowState{Effect: "host.effect", KeyProp: "key"}
	item.Query.Item.Props = map[string]any{"variant": "card", "avatarText": true}
	item.Query.Actions = []plugin.RowAction{{
		ID:                 "run",
		Label:              plugin.T("row.run"),
		Icon:               "download",
		Style:              "secondary",
		RequirePermissions: []string{plugin.PermissionNetwork},
		States: &plugin.RowActionStates{
			Pending: &plugin.RowActionState{Label: plugin.T("row.pending"), Icon: "loader2"},
			Done:    &plugin.RowActionState{Label: plugin.T("row.done"), Icon: "check", Disabled: boolPtr(true)},
		},
	}}
	item.Query.States = plugin.DataStates{
		Idle:    &plugin.StateSpec{Title: plugin.T("state.idle"), Icon: "search", Variant: "dashed"},
		Loading: &plugin.StateSpec{Rows: 3, Shape: "row-card"},
		Empty:   &plugin.StateSpec{Title: plugin.T("state.empty"), Icon: "store"},
		Error:   &plugin.StateSpec{Title: plugin.T("state.error"), Icon: "triangle-alert", Variant: "inline"},
	}

	got := normalizedOne(t, item)
	require.Equal(t, plugin.T("search.button"), got.Query.Search.Button)
	require.True(t, *got.Query.Search.SubmitOnEnter)
	require.Equal(t, plugin.T("footer.note"), got.Query.Footer.Note)
	require.Equal(t, plugin.T("footer.close"), got.Query.Footer.Close)
	require.True(t, *got.Query.KeepResultsOnError)
	require.Equal(t, "host.effect", got.Query.RowState.Effect)
	require.Equal(t, "key", got.Query.RowState.KeyProp)
	require.Equal(t, "card", got.Query.Item.Props["variant"])
	require.Equal(t, true, got.Query.Item.Props["avatarText"])
	require.Equal(t, "secondary", got.Query.Actions[0].Style)
	require.Equal(t, "loader2", got.Query.Actions[0].States.Pending.Icon)
	require.Equal(t, "check", got.Query.Actions[0].States.Done.Icon)
	require.True(t, *got.Query.Actions[0].States.Done.Disabled)
	require.Equal(t, "dashed", got.Query.States.Idle.Variant)
	require.Equal(t, "row-card", got.Query.States.Loading.Shape)
	require.Equal(t, "inline", got.Query.States.Error.Variant)

	// 未知取值：清掉自己，贡献仍在。
	item.Query.States.Idle.Variant = "solid"
	item.Query.States.Loading.Shape = "table"
	item.Query.Actions[0].States.Pending.Icon = "not-an-icon"
	item.Query.Item.Props["variant"] = "table"
	item.Query.Item.Props["avatarText"] = "yes"
	got = normalizedOne(t, item)
	require.Empty(t, got.Query.States.Idle.Variant)
	require.Empty(t, got.Query.States.Loading.Shape)
	require.Equal(t, "not-an-icon", got.Query.Actions[0].States.Pending.Icon, "图标不做白名单校验，原样保留")
	require.NotContains(t, got.Query.Item.Props, "variant", "结果行默认 props 的非法变体丢键")
	require.NotContains(t, got.Query.Item.Props, "avatarText", "结果行默认 props 的非布尔 avatarText 丢键")
	require.Equal(t, "check", got.Query.Actions[0].States.Done.Icon, "别的过渡态不受影响")
}

// TestDataSource_查询筛选排序分页 声明式 filters / sortOptions / 分页游标 / 按需详情：归一不丢字段，未知取值只清自己。
func TestDataSource_查询筛选排序分页(t *testing.T) {
	item := queryOnly()
	item.Query.Filters = []plugin.QueryFilter{
		{
			Key:     "status",
			Label:   plugin.T("filter.status"),
			Type:    "radio",
			Default: "active",
			Options: []plugin.FilterOption{
				{Value: "active", Label: plugin.Plain("进行中")},
				{Value: "done", Label: plugin.Plain("已完成")},
			},
		},
		{Key: "bad-type", Type: "slider"},
	}
	item.Query.SortOptions = []plugin.SortOption{
		{Key: "updated", Label: plugin.T("sort.updated"), Direction: "desc", Default: true},
		{Key: "views", Direction: "sideways"},
	}
	item.Query.PageSize = 50
	item.Query.Detail = &plugin.QueryDetail{Action: "detail", Label: plugin.T("detail.label")}

	got := normalizedOne(t, item)
	require.Len(t, got.Query.Filters, 2, "类型非法的筛选字段只清自己，不丢整条")
	require.Equal(t, "status", got.Query.Filters[0].Key)
	require.Equal(t, "radio", got.Query.Filters[0].Type)
	require.Equal(t, "active", got.Query.Filters[0].Default)
	require.Len(t, got.Query.Filters[0].Options, 2)
	require.Empty(t, got.Query.Filters[1].Type, "未知控件形态清空")
	require.Equal(t, "desc", got.Query.SortOptions[0].Direction)
	require.True(t, got.Query.SortOptions[0].Default)
	require.Empty(t, got.Query.SortOptions[1].Direction, "未知方向清空，缺省方向由宿主按 asc 处理")
	require.Equal(t, 50, got.Query.PageSize)
	require.Equal(t, "detail", got.Query.Detail.Action)

	// 分页载荷：游标 / 还有更多原样下发。
	payload := plugin.DataPayload{
		Items:      []plugin.DataItem{{Key: "a"}},
		Total:     9,
		NextCursor: "eyJpIjo3fQ",
		HasMore:   true,
	}
	raw, err := json.Marshal(payload)
	require.NoError(t, err)
	require.JSONEq(t, `{"items":[{"key":"a"}],"total":9,"nextCursor":"eyJpIjo3fQ","hasMore":true}`, string(raw))
}

// TestDataSource_筛选排序校验 缺 key / 重复键 / 选项缺值 / 详情缺动作 / pageSize 越界：整条贡献被拒。
func TestDataSource_筛选排序校验(t *testing.T) {
	mustReject := func(mutate func(*plugin.DataSource), want string) {
		item := queryOnly()
		mutate(item.Query)
		require.Contains(t, plugin.AreaContributionProblem(item), want)
	}
	mustReject(func(q *plugin.DataSource) { q.Filters = []plugin.QueryFilter{{Key: ""}} }, "filter without key")
	mustReject(func(q *plugin.DataSource) {
		q.Filters = []plugin.QueryFilter{{Key: "k"}, {Key: "k"}}
	}, "duplicate query filter")
	mustReject(func(q *plugin.DataSource) {
		q.Filters = []plugin.QueryFilter{{Key: "k", Options: []plugin.FilterOption{{Value: ""}}}}
	}, "option without value")
	mustReject(func(q *plugin.DataSource) { q.SortOptions = []plugin.SortOption{{Key: ""}} }, "sort option without key")
	mustReject(func(q *plugin.DataSource) {
		q.SortOptions = []plugin.SortOption{{Key: "k"}, {Key: "k"}}
	}, "duplicate query sort option")
	mustReject(func(q *plugin.DataSource) { q.Detail = &plugin.QueryDetail{Action: "  "} }, "detail without action")
	mustReject(func(q *plugin.DataSource) { q.PageSize = 200 }, "pageSize out of range")

	// 详情动作计入贡献引用的动作集合。
	item := queryOnly()
	item.Query.Detail = &plugin.QueryDetail{Action: "detail"}
	require.Contains(t, plugin.AreaContributionActions(item), "detail")
}

// TestRowAction_样式 行内动作样式：secondary 合法；未知样式仍丢弃整条贡献（K0 口径不变）。
func TestRowAction_样式(t *testing.T) {
	for _, style := range []string{"", "default", "primary", "danger", "secondary"} {
		item := queryOnly()
		item.Query.Actions = []plugin.RowAction{{ID: "run", Label: plugin.Plain("跑"), Style: style}}
		require.Empty(t, plugin.AreaContributionProblem(item), "样式 %q 应该合法", style)
	}
	item := queryOnly()
	item.Query.Actions = []plugin.RowAction{{ID: "run", Label: plugin.Plain("跑"), Style: "ghost"}}
	require.Contains(t, plugin.AreaContributionProblem(item), "unknown row action style")
}

// TestListItem_新增props 组件树里的 list-item：description / avatarText / variant。
func TestListItem_新增props(t *testing.T) {
	ok := []plugin.ComponentNode{{Type: plugin.ComponentListItem, Props: map[string]any{
		"title":       "标题",
		"subtitle":    "副标题",
		"description": "第三行说明",
		"avatarText":  true,
		"variant":     "card",
		"badge":       "3.6M 次安装",
	}}}
	require.NoError(t, plugin.ValidateComponentTree(ok))

	bad := []plugin.ComponentNode{{Type: plugin.ComponentListItem, Props: map[string]any{
		"title":   "标题",
		"variant": "table",
	}}}
	require.ErrorContains(t, plugin.ValidateComponentTree(bad), "list-item.variant")

	bad = []plugin.ComponentNode{{Type: plugin.ComponentListItem, Props: map[string]any{
		"title":      "标题",
		"avatarText": "yes",
	}}}
	require.ErrorContains(t, plugin.ValidateComponentTree(bad), "list-item.avatarText")
}

// TestAreaContribution_manifest形状 从 manifest 的 JSON 形状解出来再归一，新字段一个都不丢。
func TestAreaContribution_manifest形状(t *testing.T) {
	raw := `[
	  {
	    "id": "demo",
	    "area": "settings.appearance",
	    "variant": "entry",
	    "title": { "$t": "entry.title" },
	    "description": { "$t": "entry.hint" },
	    "icon": "store",
	    "order": 900,
	    "requirePermissions": ["network"],
	    "modal": { "title": { "$t": "modal.title" }, "description": { "$t": "modal.desc" }, "icon": "store", "size": "lg", "container": "radix" },
	    "query": {
	      "action": "search",
	      "auto": false,
	      "search": { "button": { "$t": "search.button" }, "submitOnEnter": true },
	      "placeholder": { "$t": "search.placeholder" },
	      "item": { "component": "list-item", "props": { "variant": "card", "avatarText": true } },
	      "rowState": { "effect": "host.effect", "keyProp": "key" },
	      "actions": [
	        { "id": "run", "label": { "$t": "row.run" }, "icon": "download", "style": "secondary",
	          "requirePermissions": ["network"],
	          "states": { "pending": { "label": { "$t": "row.pending" }, "icon": "loader2" },
	                      "done": { "label": { "$t": "row.done" }, "icon": "check", "disabled": true } } }
	      ],
	      "states": {
	        "idle": { "title": { "$t": "state.idle" }, "icon": "search", "variant": "dashed" },
	        "loading": { "rows": 3, "shape": "row-card" },
	        "empty": { "title": { "$t": "state.empty" }, "icon": "store" },
	        "error": { "title": { "$t": "state.error" }, "icon": "triangle-alert" }
	      },
	      "footer": { "note": { "$t": "footer.note" }, "close": { "$t": "footer.close" } },
	      "keepResultsOnError": true
	    }
	  }
	]`
	var items []plugin.AreaContribution
	require.NoError(t, json.Unmarshal([]byte(raw), &items))
	require.Len(t, items, 1)
	require.Empty(t, plugin.AreaContributionProblem(items[0]))

	out := plugin.NormalizeAreaContributions("demo", items, []string{plugin.PermissionNetwork})
	require.Len(t, out, 1)
	got := out[0]
	require.Equal(t, "demo:demo", got.ID)
	require.Equal(t, "plugin:demo", got.Source)
	require.Equal(t, "entry", got.Variant)
	require.Equal(t, 900, got.Order)
	require.False(t, *got.Query.Auto, "auto: false 要保留")
	require.Equal(t, "radix", got.Modal.Container)
	require.Equal(t, "row-card", got.Query.States.Loading.Shape)
	require.True(t, *got.Query.KeepResultsOnError)

	// 归一后的形状再序列化，新字段都在（宿主下发靠它）。
	encoded, err := json.Marshal(got)
	require.NoError(t, err)
	var back map[string]any
	require.NoError(t, json.Unmarshal(encoded, &back))
	query := back["query"].(map[string]any)
	require.Contains(t, query, "search")
	require.Contains(t, query, "footer")
	require.Contains(t, query, "rowState")
	require.Contains(t, query, "keepResultsOnError")
	require.Equal(t, "secondary", query["actions"].([]any)[0].(map[string]any)["style"])
}

// TestAreaList 目录名单自洽：Areas 逐项被 IsSupportedArea 认可；unifiedAreas 是 Areas 的子集；
// 名单外 / 空串一律不认。
func TestAreaList(t *testing.T) {
	for _, area := range plugin.Areas {
		require.True(t, plugin.IsSupportedArea(area), "列在 Areas 里的必须被认可：%s", area)
		if plugin.IsUnifiedArea(area) {
			require.Contains(t, plugin.Areas, area, "unifiedAreas 必须是 Areas 的子集：%s", area)
		}
	}
	require.NotEmpty(t, plugin.Areas)
	require.True(t, plugin.IsSupportedArea(plugin.AreaFeedEdit))
	require.True(t, plugin.IsUnifiedArea(plugin.AreaFeedEdit))
	require.False(t, plugin.IsSupportedArea("feed.whatever"))
	require.False(t, plugin.IsSupportedArea(""))
}

// TestAreaContribution_FeedEditArea feed.edit 是统一形状区域：合规贡献归一后保留，
// 不合法的入口（没有 action/modal/query）按既有口径丢弃。
func TestAreaContribution_FeedEditArea(t *testing.T) {
	item := queryOnly()
	item.Area = plugin.AreaFeedEdit
	out := normalizedOne(t, item)
	require.Equal(t, plugin.AreaFeedEdit, out.Area)

	// 名单外的 area 仍然丢弃。
	unknown := queryOnly()
	unknown.Area = plugin.Area("feed.whatever")
	require.Contains(t, plugin.AreaContributionProblem(unknown), "unsupported area")
	require.Empty(t, plugin.NormalizeAreaContributions("demo", []plugin.AreaContribution{unknown}, nil))
}

// TestNormalizeAreaContributions_不改插件传进来的对象 归一只读插件的输入（拷贝 props / 动作）。
func TestNormalizeAreaContributions_不改插件传进来的对象(t *testing.T) {
	item := queryOnly()
	item.Query.Item.Props = map[string]any{"variant": "table"}
	item.Query.Actions = []plugin.RowAction{{ID: "run", Label: plugin.Plain("跑"), States: &plugin.RowActionStates{
		Pending: &plugin.RowActionState{Icon: "not-an-icon"},
	}}}
	out := plugin.NormalizeAreaContributions("demo", []plugin.AreaContribution{item}, nil)
	require.Len(t, out, 1)
	require.Equal(t, "table", item.Query.Item.Props["variant"], "插件自己的 map 不该被改")
	require.Equal(t, "not-an-icon", item.Query.Actions[0].States.Pending.Icon, "插件自己的动作不该被改")
	require.NotContains(t, out[0].Query.Item.Props, "variant")
	require.Equal(t, "not-an-icon", out[0].Query.Actions[0].States.Pending.Icon, "插件自定义图标原样下发，由渲染层回落默认图标")
}

// TestNormalizeAreaContributions_权限词规范化 注入给前端的权限词必须是规范词
// （裁空白 + 去重 + 丢空串）：前端 bridge 用 new Set(permissions) 精确匹配，带空白的原样词等于不给权限。
func TestNormalizeAreaContributions_权限词规范化(t *testing.T) {
	out := plugin.NormalizeAreaContributions("demo", []plugin.AreaContribution{queryOnly()}, []string{
		" " + plugin.PermissionNetwork + " ",
		plugin.PermissionNetwork,
		"   ",
		"\t" + plugin.PermissionData + " ",
	})
	require.Len(t, out, 1)
	require.Equal(t, []string{plugin.PermissionNetwork, plugin.PermissionData}, out[0].Permissions,
		"裁空白 + 按声明顺序去重 + 丢空串")

	// 裁完全是空串 ⇒ 一个词都不下发（不写进 JSON）。
	blank := plugin.NormalizeAreaContributions("demo", []plugin.AreaContribution{queryOnly()}, []string{"  ", "\t"})
	require.Len(t, blank, 1)
	require.Nil(t, blank[0].Permissions, "全是空串 ⇒ nil")
}
