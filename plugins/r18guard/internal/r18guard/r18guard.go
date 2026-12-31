// Package r18guard 官方外部插件：R18 保护（entry.card.decorate 能力 + 订阅/文件夹编辑与右键标记动作）。
//
// 标为 R18 的订阅在列表里整卡模糊（含标题、来源、缩略图）；标记保存在插件自己的 KV 数据里，
// 判定与标记全部归插件，宿主只负责把 blur 装饰渲染出来。
package r18guard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

const (
	pluginID       = "r18guard"
	pluginVersion  = "0.0.1"
	sdkVersion     = "0.1.8"
	minHostVersion = "1.4.9-dev.55"

	collection = "feeds"
	markedKey  = "marked"
)

// Host 是插件对宿主只读数据 API 的最小依赖面（*sdk.Host 天然满足）。
type Host interface {
	HostFeeds(ctx context.Context) ([]plugin.HostFeed, error)
	HostFolders(ctx context.Context) ([]plugin.HostFolder, error)
}

// Store 是插件对自身 KV 存储的最小依赖面（*sdk.Data 天然满足）。
type Store interface {
	Get(ctx context.Context, collection, key string) (string, bool, error)
	Put(ctx context.Context, collection, key, value string) error
}

// Plugin R18 保护插件本体；依赖经 New 注入，测试可替换 fake Host / Store。
type Plugin struct {
	host     Host
	store    Store
	settings plugin.SettingsStore
}

var (
	_ plugin.Plugin                = (*Plugin)(nil)
	_ plugin.ContributionsProvider = (*Plugin)(nil)
	_ plugin.CapabilityProvider    = (*Plugin)(nil)
	_ plugin.SettingsReceiver      = (*Plugin)(nil)
)

// New 构造插件实例；host / store 由 main 注入 sdk.NewHost() / sdk.NewData()。
func New(host Host, store Store) *Plugin {
	return &Plugin{host: host, store: store}
}

// ConfigureSettings 满足 plugin.SettingsReceiver：SDK 把 settings.json 存储注入进来。
func (p *Plugin) ConfigureSettings(store plugin.SettingsStore) {
	if p != nil {
		p.settings = store
	}
}

// Meta 插件元信息（磁盘 manifest 为外部插件信任边界，这里与 plugin.json 保持一致）。
func (p *Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:             pluginID,
		Name:           "R18 保护",
		Description:    "标为 R18 的订阅在列表里整卡模糊；可在订阅、文件夹编辑弹窗的「来自插件」里设置，或右键快捷标记。",
		Version:        pluginVersion,
		SDKVersion:     sdkVersion,
		MinHostVersion: minHostVersion,
		Builtin:        false,
		Transport:      plugin.TransportHTTP,
		Permissions: []string{
			plugin.PermissionData,
			plugin.PermissionFeedsRead,
			plugin.PermissionEntryCardDecorate,
		},
	}
}

// Providers 无翻译等 Provider。
func (p *Plugin) Providers() []plugin.ProviderDescriptor { return nil }

// SettingsSections 无（设置内容由 manifest settings.schema 声明式渲染）。
func (p *Plugin) SettingsSections() []plugin.SettingsSection { return nil }

// EntryProcessors 无。
func (p *Plugin) EntryProcessors() []plugin.EntryProcessor { return nil }

// FetchClassifiers 无。
func (p *Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// Actions 返回右键动作与编辑弹窗声明式面板动作：订阅/文件夹的标记、取消与面板读取。
func (p *Plugin) Actions() []plugin.Action {
	return []plugin.Action{
		&action{p: p, id: "markFeed", label: "标记为 R18"},
		&action{p: p, id: "unmarkFeed", label: "取消 R18 标记"},
		&action{p: p, id: "markFolder", label: "将文件夹标为 R18"},
		&action{p: p, id: "unmarkFolder", label: "取消文件夹 R18 标记"},
		&action{p: p, id: "feedPanel", label: "读取订阅 R18 设置"},
		&action{p: p, id: "folderPanel", label: "读取文件夹 R18 设置"},
	}
}

// Contributions 与 plugin.json 一致：右键快捷项 + 编辑弹窗「来自插件」声明式面板。
// 面板动作自身复用同一 action：带 marked 参数时执行写入并返回 toast，无参数时返回 PanelSpec。
func (p *Plugin) Contributions() []plugin.Contribution {
	return []plugin.Contribution{
		{ID: "mark-feed", Surface: plugin.SurfaceFeedContextMenu, Action: "markFeed", Label: "标记为 R18", Selection: plugin.SelectionSingle},
		{ID: "unmark-feed", Surface: plugin.SurfaceFeedContextMenu, Action: "unmarkFeed", Label: "取消 R18 标记", Selection: plugin.SelectionSingle},
		{ID: "mark-folder", Surface: plugin.SurfaceFolderContextMenu, Action: "markFolder", Label: "将文件夹标为 R18", Selection: plugin.SelectionNone},
		{ID: "unmark-folder", Surface: plugin.SurfaceFolderContextMenu, Action: "unmarkFolder", Label: "取消文件夹 R18 标记", Selection: plugin.SelectionNone},
		{ID: "feed-panel", Surface: plugin.SurfaceFeedEdit, Action: "feedPanel", Label: "标为 R18", Panel: true, Selection: plugin.SelectionSingle},
		{ID: "folder-panel", Surface: plugin.SurfaceFolderEdit, Action: "folderPanel", Label: "文件夹 R18 保护", Panel: true, Selection: plugin.SelectionNone},
	}
}

// RegisterCapabilities 注册 entry.card.decorate 能力。
func (p *Plugin) RegisterCapabilities(_ context.Context, r *plugin.CapabilityRegistrar) error {
	return r.Register(plugin.PermissionEntryCardDecorate, p.handleDecorate)
}

func (p *Plugin) handleDecorate(ctx context.Context, req plugin.CapabilityRequest) (plugin.CapabilityResult, error) {
	var in plugin.EntryCardDecorateRequest
	if len(req.Payload) > 0 {
		if err := json.Unmarshal(req.Payload, &in); err != nil {
			return plugin.CapabilityResult{}, fmt.Errorf("解析装饰请求失败：%w", err)
		}
	}
	out, err := p.Decorate(ctx, in)
	if err != nil {
		return plugin.CapabilityResult{}, err
	}
	payload, err := json.Marshal(out)
	if err != nil {
		return plugin.CapabilityResult{}, fmt.Errorf("编码装饰结果失败：%w", err)
	}
	return plugin.CapabilityResult{Payload: payload}, nil
}

// Decorate 对命中 R18 标记的订阅返回整卡模糊装饰；保护关闭或未命中返回空。
func (p *Plugin) Decorate(ctx context.Context, req plugin.EntryCardDecorateRequest) (plugin.EntryCardDecorateResponse, error) {
	resp := plugin.EntryCardDecorateResponse{Decorations: map[string]plugin.EntryCardDecoration{}}
	if !p.protectionEnabled(ctx) {
		return resp, nil
	}
	if len(req.Entries) == 0 {
		return resp, nil
	}
	marked, err := p.loadMarked(ctx)
	if err != nil {
		return resp, err
	}
	for _, entry := range req.Entries {
		if marked[strconv.FormatInt(entry.FeedID, 10)] {
			resp.Decorations[strconv.FormatInt(entry.ID, 10)] = plugin.EntryCardDecoration{
				Kind: plugin.EntryCardDecorationBlur,
			}
		}
	}
	return resp, nil
}

// protectionEnabled 读取保护开关：键缺省 / 空视为开启；"false" / "0" 视为关闭。
func (p *Plugin) protectionEnabled(ctx context.Context) bool {
	if p.settings == nil {
		return true
	}
	value := strings.ToLower(strings.TrimSpace(
		plugin.Settings{PluginID: pluginID, Store: p.settings}.Get(ctx, "protection"),
	))
	if value == "" {
		return true
	}
	return value != "false" && value != "0"
}

// loadMarked 读取已标记订阅集合（feed id 十进制字符串 → true）；损坏数据按空集处理并记日志。
func (p *Plugin) loadMarked(ctx context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	if p.store == nil {
		return out, nil
	}
	raw, ok, err := p.store.Get(ctx, collection, markedKey)
	if err != nil {
		return out, err
	}
	if !ok || strings.TrimSpace(raw) == "" {
		return out, nil
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		log.Printf("r18guard: marked 数据损坏，按空集处理: %v", err)
		return out, nil
	}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" {
			out[id] = true
		}
	}
	return out, nil
}

// saveMarked 写入标记集合：去重、按数值升序序列化；空集写 "[]"。
func (p *Plugin) saveMarked(ctx context.Context, set map[string]bool) error {
	if p.store == nil {
		return errors.New("插件数据通道不可用，请重启插件后重试")
	}
	ids := make([]string, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	sortNumericAsc(ids)
	value := "[]"
	if len(ids) > 0 {
		raw, err := json.Marshal(ids)
		if err != nil {
			return fmt.Errorf("序列化 R18 标记失败：%w", err)
		}
		value = string(raw)
	}
	return p.store.Put(ctx, collection, markedKey, value)
}

// sortNumericAsc 按十进制数值升序排序；解析不出的按字符串兜底。
func sortNumericAsc(ids []string) {
	sort.SliceStable(ids, func(a, b int) bool {
		na, errA := strconv.ParseInt(ids[a], 10, 64)
		nb, errB := strconv.ParseInt(ids[b], 10, 64)
		if errA == nil && errB == nil {
			return na < nb
		}
		return ids[a] < ids[b]
	})
}

// action 一个右键动作，同时满足 plugin.Action 与 plugin.Invoker。
type action struct {
	p     *Plugin
	id    string
	label string
}

var (
	_ plugin.Action  = (*action)(nil)
	_ plugin.Invoker = (*action)(nil)
)

func (a *action) ID() string             { return a.id }
func (a *action) Label() string          { return a.label }
func (a *action) Fields() []plugin.Field { return nil }

// Execute 自动化规则不使用这些动作（返回明确错误，避免规则命中静默成功）。
func (a *action) Execute(context.Context, plugin.ActionRequest) error {
	return errors.New("R18 保护动作请在订阅或文件夹编辑弹窗或右键菜单使用")
}

func (a *action) Invoke(ctx context.Context, req plugin.InvokeRequest) (plugin.InvokeResult, error) {
	switch a.id {
	case "markFeed", "unmarkFeed":
		return a.invokeFeed(ctx, req, a.id == "markFeed")
	case "markFolder", "unmarkFolder":
		return a.invokeFolder(ctx, req, a.id == "markFolder")
	case "feedPanel":
		return a.invokeFeedPanel(ctx, req)
	case "folderPanel":
		return a.invokeFolderPanel(ctx, req)
	default:
		return plugin.InvokeResult{}, fmt.Errorf("未知动作：%s", a.id)
	}
}

// invokeFeed 标记 / 取消标记右键选中的订阅。
func (a *action) invokeFeed(ctx context.Context, req plugin.InvokeRequest, mark bool) (plugin.InvokeResult, error) {
	feedIDs := req.Selection.FeedIDs
	if len(feedIDs) == 0 {
		return plugin.InvokeResult{}, errors.New("请先选择订阅")
	}
	marked, err := a.p.loadMarked(ctx)
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	count := 0
	for _, feedID := range feedIDs {
		key := strconv.FormatInt(feedID, 10)
		if mark {
			if !marked[key] {
				count++
			}
			marked[key] = true
		} else {
			if marked[key] {
				count++
			}
			delete(marked, key)
		}
	}
	if err := a.p.saveMarked(ctx, marked); err != nil {
		return plugin.InvokeResult{}, err
	}
	var message string
	if mark {
		message = fmt.Sprintf("已标记 %d 个订阅为 R18", count)
	} else {
		message = fmt.Sprintf("已取消 %d 个订阅的 R18 标记", count)
	}
	return plugin.InvokeResult{
		Kind:    plugin.ResultKindToast,
		Message: message,
		Level:   "success",
		Refresh: []string{"decorations"},
	}, nil
}

// folderDescendantIDs 返回目标文件夹及其全部子孙文件夹 ID；带 visited 防环。
func (p *Plugin) folderDescendantIDs(ctx context.Context, rootID string) (map[string]bool, error) {
	ids := map[string]bool{rootID: true}
	if p.host == nil {
		return ids, nil
	}
	folders, err := p.host.HostFolders(ctx)
	if err != nil {
		return nil, err
	}
	children := make(map[string][]string, len(folders))
	for _, folder := range folders {
		if folder.ParentID != "" {
			children[folder.ParentID] = append(children[folder.ParentID], folder.ID)
		}
	}
	queue := []string{rootID}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, child := range children[current] {
			if ids[child] {
				continue
			}
			ids[child] = true
			queue = append(queue, child)
		}
	}
	return ids, nil
}

// invokeFolder 把文件夹（含全部子文件夹）下的订阅批量标记 / 取消标记。
// folderFeeds 返回文件夹及全部子孙文件夹下的订阅。
func (p *Plugin) folderFeeds(ctx context.Context, folderID string) ([]plugin.HostFeed, error) {
	if p.host == nil {
		return nil, errors.New("宿主通道不可用，请重启插件后重试")
	}
	folderIDs, err := p.folderDescendantIDs(ctx, folderID)
	if err != nil {
		return nil, err
	}
	feeds, err := p.host.HostFeeds(ctx)
	if err != nil {
		return nil, err
	}
	var out []plugin.HostFeed
	for _, feed := range feeds {
		if folderIDs[feed.FolderID] {
			out = append(out, feed)
		}
	}
	return out, nil
}

func (a *action) invokeFolder(ctx context.Context, req plugin.InvokeRequest, mark bool) (plugin.InvokeResult, error) {
	if req.Selection.FolderID == nil {
		return plugin.InvokeResult{}, errors.New("请先选择文件夹")
	}
	folderID := strconv.FormatInt(*req.Selection.FolderID, 10)
	folderFeeds, err := a.p.folderFeeds(ctx, folderID)
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	if len(folderFeeds) == 0 {
		return plugin.InvokeResult{
			Kind:    plugin.ResultKindToast,
			Message: "该文件夹及子文件夹下没有订阅，未做改动",
			Level:   "warning",
		}, nil
	}
	marked, err := a.p.loadMarked(ctx)
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	count := 0
	for _, feed := range folderFeeds {
		if mark {
			if !marked[feed.ID] {
				count++
			}
			marked[feed.ID] = true
		} else {
			if marked[feed.ID] {
				count++
			}
			delete(marked, feed.ID)
		}
	}
	if err := a.p.saveMarked(ctx, marked); err != nil {
		return plugin.InvokeResult{}, err
	}
	var message string
	if mark {
		message = fmt.Sprintf("已将文件夹（含子文件夹）下 %d 个订阅标记为 R18", count)
	} else {
		message = fmt.Sprintf("已取消文件夹（含子文件夹）下 %d 个订阅的 R18 标记", count)
	}
	return plugin.InvokeResult{
		Kind:    plugin.ResultKindToast,
		Message: message,
		Level:   "success",
		Refresh: []string{"decorations"},
	}, nil
}

// markedParam 读取声明式面板开关/动作传入的目标状态；未提供或不是布尔值视为读取面板。
func markedParam(params map[string]any) (bool, bool) {
	if params == nil {
		return false, false
	}
	raw, ok := params["marked"]
	if !ok {
		return false, false
	}
	value, ok := raw.(bool)
	return value, ok
}

func panelResult(spec plugin.PanelSpec) (plugin.InvokeResult, error) {
	payload, err := json.Marshal(spec)
	if err != nil {
		return plugin.InvokeResult{}, fmt.Errorf("编码 R18 设置面板失败：%w", err)
	}
	return plugin.InvokeResult{Kind: plugin.ResultKindPanel, Payload: payload}, nil
}

func feedPanelSpec(marked bool) plugin.PanelSpec {
	return plugin.PanelSpec{
		Sections: []plugin.PanelSection{{
			Type:        "info",
			Description: plugin.Plain("开启后该订阅的条目在列表里整卡模糊（含标题、缩略图），点开详情才显示清楚。"),
			Groups: []plugin.InfoGroupSpec{{
				Key:   "r18-feed",
				Title: plugin.Plain("标为 R18"),
				Toggle: &plugin.PanelToggleSpec{
					Key:     "marked",
					Label:   plugin.Plain("R18 保护"),
					Checked: marked,
					Action:  plugin.ActionSpec{Action: "feedPanel"},
				},
			}},
		}},
	}
}

func (a *action) invokeFeedPanel(ctx context.Context, req plugin.InvokeRequest) (plugin.InvokeResult, error) {
	if len(req.Selection.FeedIDs) == 0 {
		return plugin.InvokeResult{}, errors.New("请先选择订阅")
	}
	key := strconv.FormatInt(req.Selection.FeedIDs[0], 10)
	marked, err := a.p.loadMarked(ctx)
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	if next, ok := markedParam(req.Params); ok {
		changed := false
		if next {
			if !marked[key] {
				marked[key] = true
				changed = true
			}
		} else if marked[key] {
			delete(marked, key)
			changed = true
		}
		if changed {
			if err := a.p.saveMarked(ctx, marked); err != nil {
				return plugin.InvokeResult{}, err
			}
		}
		message := "已取消该订阅的 R18 标记"
		if next {
			message = "已将该订阅标记为 R18"
		}
		return plugin.InvokeResult{
			Kind:    plugin.ResultKindToast,
			Message: message,
			Level:   "success",
			Refresh: []string{"decorations"},
		}, nil
	}
	return panelResult(feedPanelSpec(marked[key]))
}

func folderPanelSpec(total, markedCount int) plugin.PanelSpec {
	allMarked := total > 0 && markedCount == total
	badgeTone := "neutral"
	switch {
	case allMarked:
		badgeTone = "success"
	case markedCount > 0:
		badgeTone = "warning"
	}
	group := plugin.InfoGroupSpec{
		Key:   "r18-folder",
		Title: plugin.Plain("标为 R18"),
	}
	section := plugin.PanelSection{Type: "info"}
	if total == 0 {
		// 空文件夹：没有开关（不会折叠），只在分组里常显一条说明。
		group.Description = plugin.Plain("该文件夹及子文件夹下没有订阅。")
	} else {
		var description string
		switch {
		case allMarked:
			description = fmt.Sprintf("此文件夹（含子文件夹）下共 %d 个订阅，已全部标记为 R18；关闭开关将全部取消标记。", total)
		case markedCount == 0:
			description = fmt.Sprintf("此文件夹（含子文件夹）下共 %d 个订阅；开启后全部标记为 R18，列表整卡模糊（含标题、缩略图）。", total)
		default:
			description = fmt.Sprintf("此文件夹（含子文件夹）下共 %d 个订阅，其中 %d 个已标记为 R18；开启开关或点「全部标为 R18」标记其余订阅，点「全部取消 R18 标记」清空。", total, markedCount)
		}
		section.Description = plugin.Plain(description)
		group.Badges = []plugin.PanelBadge{{
			Label: plugin.Plain(fmt.Sprintf("已标记 %d / %d", markedCount, total)),
			Tone:  badgeTone,
		}}
		group.Toggle = &plugin.PanelToggleSpec{
			Key:     "marked",
			Label:   plugin.Plain("R18 保护"),
			Checked: allMarked,
			Action:  plugin.ActionSpec{Action: "folderPanel"},
		}
		if markedCount > 0 && !allMarked {
			// 部分标记：分组开关关闭时组内内容会折叠，所以动作放段级，始终可见。
			section.Actions = []plugin.ActionSpec{
				{
					ID:     "mark-all",
					Action: "folderPanel",
					Label:  plugin.Plain("全部标为 R18"),
					Style:  "secondary",
					Params: map[string]any{"marked": true},
				},
				{
					ID:     "unmark-all",
					Action: "folderPanel",
					Label:  plugin.Plain("全部取消 R18 标记"),
					Style:  "ghost",
					Params: map[string]any{"marked": false},
				},
			}
		}
	}
	section.Groups = []plugin.InfoGroupSpec{group}
	return plugin.PanelSpec{
		Sections: []plugin.PanelSection{section},
	}
}

func (a *action) invokeFolderPanel(ctx context.Context, req plugin.InvokeRequest) (plugin.InvokeResult, error) {
	if req.Selection.FolderID == nil {
		return plugin.InvokeResult{}, errors.New("请先选择文件夹")
	}
	folderID := strconv.FormatInt(*req.Selection.FolderID, 10)
	folderFeeds, err := a.p.folderFeeds(ctx, folderID)
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	marked, err := a.p.loadMarked(ctx)
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	if next, ok := markedParam(req.Params); ok {
		if len(folderFeeds) == 0 {
			return plugin.InvokeResult{
				Kind:    plugin.ResultKindToast,
				Message: "该文件夹及子文件夹下没有订阅，未做改动",
				Level:   "warning",
			}, nil
		}
		count := 0
		for _, feed := range folderFeeds {
			if next {
				if !marked[feed.ID] {
					count++
				}
				marked[feed.ID] = true
			} else {
				if marked[feed.ID] {
					count++
				}
				delete(marked, feed.ID)
			}
		}
		if err := a.p.saveMarked(ctx, marked); err != nil {
			return plugin.InvokeResult{}, err
		}
		message := fmt.Sprintf("已取消文件夹（含子文件夹）下 %d 个订阅的 R18 标记", count)
		if next {
			message = fmt.Sprintf("已将文件夹（含子文件夹）下 %d 个订阅标记为 R18", count)
		}
		return plugin.InvokeResult{
			Kind:    plugin.ResultKindToast,
			Message: message,
			Level:   "success",
			Refresh: []string{"decorations"},
		}, nil
	}
	markedCount := 0
	for _, feed := range folderFeeds {
		if marked[feed.ID] {
			markedCount++
		}
	}
	return panelResult(folderPanelSpec(len(folderFeeds), markedCount))
}
