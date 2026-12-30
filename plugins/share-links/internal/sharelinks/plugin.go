package sharelinks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kue02/krss/sdk/plugin"
)

// Plugin 只读分享插件本体。依赖通过 New 注入，测试可替换 fake Host / Store 与时钟。
type Plugin struct {
	host  Host
	store Store
	now   func() time.Time
}

var (
	_ plugin.Plugin                = (*Plugin)(nil)
	_ plugin.ContributionsProvider = (*Plugin)(nil)
	_ plugin.PublicHTTPProvider    = (*Plugin)(nil)
)

// Meta 插件元信息（磁盘 manifest 为外部插件信任边界，这里与 plugin.json 保持一致）。
func (p *Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:             pluginID,
		Name:           "只读分享链接",
		Description:    "把视图、文件夹或订阅组合成匿名只读网页、JSON 与 Atom 链接。",
		Version:        pluginVersion,
		Icon:           "icon.svg",
		SDKVersion:     sdkVersion,
		MinHostVersion: minHostVersion,
		Transport:      plugin.TransportHTTP,
		Permissions: []string{
			plugin.PermissionData,
			plugin.PermissionEntriesFull,
			plugin.PermissionFeedsRead,
			plugin.PermissionFiltersRead,
			plugin.PermissionPublicHTTP,
		},
		PublicRoutes: []plugin.PublicRoute{{Prefix: "/share"}},
	}
}

// Actions 返回可被界面桥与右键菜单直调的动作（每个动作实现 plugin.Invoker）。
func (p *Plugin) Actions() []plugin.Action {
	return []plugin.Action{
		&action{p: p, id: "settingsPanel", label: "只读分享设置面板"},
		&action{p: p, id: "listTargets", label: "列出分享目标"},
		&action{p: p, id: "listLinks", label: "列出分享链接"},
		&action{p: p, id: "createLink", label: "创建分享链接"},
		&action{p: p, id: "revokeLink", label: "撤销分享链接"},
		&action{p: p, id: "shareFolder", label: "分享文件夹"},
		&action{p: p, id: "shareFilter", label: "分享智能文件夹"},
	}
}

// Contributions 与 plugin.json 的贡献声明一致：
//   - settings.section 的宿主渲染声明式面板（panel=true，action=settingsPanel）承载完整管理界面；
//   - 若干隐藏的 settings.section 动作贡献让宿主面板/表单能按 actionId 命中并 invoke；
//   - folder.contextmenu / filter.contextmenu 提供右键「分享」配置表单。
func (p *Plugin) Contributions() []plugin.Contribution {
	return []plugin.Contribution{
		{
			ID:        "panel",
			Surface:   plugin.SurfaceSettingsSection,
			Action:    "settingsPanel",
			Panel:     true,
			Label:     "",
			Icon:      "link",
			Selection: plugin.SelectionNone,
		},
		{ID: "act-list-targets", Surface: plugin.SurfaceSettingsSection, Action: "listTargets", Label: "列出分享目标", Selection: plugin.SelectionNone},
		{ID: "act-list-links", Surface: plugin.SurfaceSettingsSection, Action: "listLinks", Label: "列出分享链接", Selection: plugin.SelectionNone},
		{ID: "act-create-link", Surface: plugin.SurfaceSettingsSection, Action: "createLink", Label: "创建分享链接", Selection: plugin.SelectionNone},
		{ID: "act-revoke-link", Surface: plugin.SurfaceSettingsSection, Action: "revokeLink", Label: "撤销分享链接", Selection: plugin.SelectionNone},
		{
			ID:        "share-folder",
			Surface:   plugin.SurfaceFolderContextMenu,
			Action:    "shareFolder",
			Label:     "分享",
			Icon:      "share2",
			Selection: plugin.SelectionNone,
		},
		{
			ID:        "share-filter",
			Surface:   plugin.SurfaceFilterContextMenu,
			Action:    "shareFilter",
			Label:     "分享",
			Icon:      "share2",
			Selection: plugin.SelectionNone,
		},
	}
}

// SettingsSections 无（设置页内容由 settings.section 的宿主声明式面板渲染）。
func (p *Plugin) SettingsSections() []plugin.SettingsSection { return nil }

// EntryProcessors 无。
func (p *Plugin) EntryProcessors() []plugin.EntryProcessor { return nil }

// FetchClassifiers 无。
func (p *Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// action 一个动作同时满足插件自动化 Action 接口与界面 Invoker 接口。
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
	return errors.New("只读分享动作请在「设置 → 插件」面板或文件夹/智能文件夹右键菜单使用")
}

func jsonPayload(v any) (json.RawMessage, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

func (a *action) Invoke(ctx context.Context, req plugin.InvokeRequest) (plugin.InvokeResult, error) {
	switch a.id {
	case "settingsPanel":
		panel, err := a.p.buildSettingsPanel(ctx, req.BaseURL, req.Lang)
		if err != nil {
			return plugin.InvokeResult{}, err
		}
		raw, err := jsonPayload(panel)
		if err != nil {
			return plugin.InvokeResult{}, err
		}
		return plugin.InvokeResult{Kind: plugin.ResultKindPanel, Payload: raw}, nil
	case "listTargets":
		payload, err := a.p.listTargets(ctx)
		if err != nil {
			return plugin.InvokeResult{}, err
		}
		raw, err := jsonPayload(payload)
		if err != nil {
			return plugin.InvokeResult{}, err
		}
		return plugin.InvokeResult{Kind: plugin.ResultKindData, Payload: raw}, nil
	case "listLinks":
		links, err := a.p.listLinks(ctx, req.BaseURL)
		if err != nil {
			return plugin.InvokeResult{}, err
		}
		raw, err := jsonPayload(map[string]any{"links": links})
		if err != nil {
			return plugin.InvokeResult{}, err
		}
		return plugin.InvokeResult{Kind: plugin.ResultKindData, Payload: raw}, nil
	case "createLink":
		input, err := a.p.createInputFromParams(req.Params)
		if err != nil {
			return plugin.InvokeResult{}, err
		}
		view, err := a.p.createLink(ctx, input, req.BaseURL)
		if err != nil {
			return plugin.InvokeResult{}, err
		}
		raw, err := jsonPayload(buildShareResultSpec(req.Lang, view))
		if err != nil {
			return plugin.InvokeResult{}, err
		}
		return plugin.InvokeResult{
			Kind:    plugin.ResultKindLinkResult,
			Payload: raw,
			Message: pick(req.Lang, "已生成分享链接", "Share link created"),
		}, nil
	case "revokeLink":
		if err := a.p.revokeLink(ctx, paramString(req.Params, "id")); err != nil {
			return plugin.InvokeResult{}, err
		}
		raw, _ := jsonPayload(map[string]any{"ok": true})
		return plugin.InvokeResult{
			Kind:    plugin.ResultKindData,
			Payload: raw,
			Message: pick(req.Lang, "已撤销分享链接", "Share link revoked"),
		}, nil
	case "shareFolder":
		return a.p.openShareModal(ctx, req, targetFolder)
	case "shareFilter":
		return a.p.openShareModal(ctx, req, targetSmartFolder)
	default:
		return plugin.InvokeResult{}, fmt.Errorf("未知动作：%s", a.id)
	}
}

// createInputFromParams 把声明式表单字段与旧版隐藏参数统一解析成 createInput。
//   - 面板表单：fields 是 target（view:/folder:/smart_folder:）或 feeds（string[]）、expiryDays、webEnabled；
//   - 右键表单：隐藏 targetType/targetId + expiryDays/webEnabled；
//   - 兼容旧调用：targetType/targetKey/targetId/feedIds/expiresAt 直接透传。
func (p *Plugin) createInputFromParams(params map[string]any) (createInput, error) {
	input := createInput{
		TargetType: paramString(params, "targetType"),
		TargetKey:  paramString(params, "targetKey"),
		TargetID:   paramString(params, "targetId"),
		FeedIDs:    paramStringSlice(params, "feedIds"),
		WebEnabled: true,
		ExpiresAt:  paramString(params, "expiresAt"),
	}
	if v, ok := paramBool(params, "webEnabled"); ok {
		input.WebEnabled = v
	}
	if target := paramString(params, "target"); target != "" {
		parts := strings.SplitN(target, ":", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[1]) == "" {
			return createInput{}, fmt.Errorf("无效的分享目标：%s", target)
		}
		if len(strings.TrimSpace(strings.Join(paramStringSlice(params, "feeds"), ""))) > 0 {
			return createInput{}, errors.New("分享目标与订阅不能同时选择")
		}
		switch parts[0] {
		case targetView:
			input.TargetType, input.TargetKey, input.TargetID, input.FeedIDs = targetView, parts[1], "", nil
		case targetFolder:
			input.TargetType, input.TargetKey, input.TargetID, input.FeedIDs = targetFolder, "", parts[1], nil
		case targetSmartFolder:
			input.TargetType, input.TargetKey, input.TargetID, input.FeedIDs = targetSmartFolder, "", parts[1], nil
		default:
			return createInput{}, fmt.Errorf("无效的分享目标：%s", target)
		}
	} else if feeds := paramStringSlice(params, "feeds"); len(feeds) > 0 {
		if input.TargetType == "" && input.TargetKey == "" && input.TargetID == "" && len(input.FeedIDs) == 0 {
			input.TargetType = targetFeeds
			input.FeedIDs = feeds
		}
	}
	if input.TargetType == "" && input.TargetKey == "" && input.TargetID == "" && len(input.FeedIDs) == 0 {
		return createInput{}, errors.New("请选择分享目标或至少一个订阅")
	}
	if input.ExpiresAt == "" {
		if raw := paramString(params, "expiryDays"); raw != "" {
			days, err := strconv.Atoi(raw)
			if err != nil || days < 0 || days > 3650 {
				return createInput{}, fmt.Errorf("无效的有效期：%s", raw)
			}
			if days > 0 {
				input.ExpiresAt = p.nowTime().UTC().Add(time.Duration(days) * 24 * time.Hour).Format(time.RFC3339)
			}
		}
	}
	return input, nil
}

// openShareModal 右键「分享」：校验选中目标、经宿主读出目标名，再返回宿主动态表单（formModal）。
// 这里不创建链接；链接由宿主表单提交 createLink 生成。目标不存在时直接返回错误，不落任何记录。
func (p *Plugin) openShareModal(ctx context.Context, req plugin.InvokeRequest, targetType string) (plugin.InvokeResult, error) {
	var (
		idStr string
		name  string
		err   error
	)
	switch targetType {
	case targetFolder:
		idStr, err = selectionFolderID(req)
		if err != nil {
			return plugin.InvokeResult{}, err
		}
		name, err = p.resolveFolderName(ctx, idStr)
		if err != nil {
			return plugin.InvokeResult{}, err
		}
	case targetSmartFolder:
		idStr, err = selectionFilterID(req)
		if err != nil {
			return plugin.InvokeResult{}, err
		}
		name, err = p.resolveFilterName(ctx, idStr)
		if err != nil {
			return plugin.InvokeResult{}, err
		}
	default:
		return plugin.InvokeResult{}, fmt.Errorf("不支持的分享目标：%s", targetType)
	}

	spec := buildShareFormSpec(req.Lang, targetType, idStr, name)
	raw, err := jsonPayload(spec)
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	return plugin.InvokeResult{Kind: plugin.ResultKindFormModal, Payload: raw}, nil
}

// selectionFolderID 取文件夹 ID：优先 Selection.FolderID，兼容 params.folderId（float64 / json.Number / string）。
func selectionFolderID(req plugin.InvokeRequest) (string, error) {
	if req.Selection.FolderID != nil && *req.Selection.FolderID > 0 {
		return strconv.FormatInt(*req.Selection.FolderID, 10), nil
	}
	raw := paramString(req.Params, "folderId")
	if raw == "" {
		return "", errors.New("请先选择文件夹")
	}
	return normalizePositiveID(raw)
}

// selectionFilterID 取智能文件夹 ID：优先 Selection.FilterID，其次 req.Filter，最后 params.filterId。
func selectionFilterID(req plugin.InvokeRequest) (string, error) {
	if req.Selection.FilterID != nil && *req.Selection.FilterID > 0 {
		return strconv.FormatInt(*req.Selection.FilterID, 10), nil
	}
	if req.Filter != nil && req.Filter.ID > 0 {
		return strconv.FormatInt(req.Filter.ID, 10), nil
	}
	raw := paramString(req.Params, "filterId")
	if raw == "" {
		return "", errors.New("请先选择智能文件夹")
	}
	return normalizePositiveID(raw)
}

// resolveFolderName 经宿主读取文件夹名；目标不存在时返回明确错误（不创建链接）。
func (p *Plugin) resolveFolderName(ctx context.Context, id string) (string, error) {
	folders, err := p.host.HostFolders(ctx)
	if err != nil {
		return "", p.hostFailure(err)
	}
	for _, f := range folders {
		if f.ID == id {
			return f.Name, nil
		}
	}
	return "", fmt.Errorf("文件夹不存在：%s", id)
}

// resolveFilterName 经宿主读取智能文件夹名；非 view 规则或已删除时按不存在处理。
func (p *Plugin) resolveFilterName(ctx context.Context, id string) (string, error) {
	filters, err := p.host.HostFilters(ctx)
	if err != nil {
		return "", p.hostFailure(err)
	}
	for _, f := range filters {
		if f.ID == id && strings.EqualFold(f.Kind, "view") {
			return f.Name, nil
		}
	}
	return "", fmt.Errorf("智能文件夹不存在：%s", id)
}

type viewOption struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

type folderOption struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ParentID string `json:"parentId,omitempty"`
}

type filterOption struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

type feedOption struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	FolderID string `json:"folderId,omitempty"`
	SiteURL  string `json:"siteUrl,omitempty"`
	Type     string `json:"type,omitempty"`
}

type targetsPayload struct {
	Views        []viewOption   `json:"views"`
	Folders      []folderOption `json:"folders"`
	SmartFolders []filterOption `json:"smartFolders"`
	Feeds        []feedOption   `json:"feeds"`
}

func (p *Plugin) listTargets(ctx context.Context) (targetsPayload, error) {
	var out targetsPayload
	out.Views = make([]viewOption, 0, len(plugin.HostViewKeys))
	for _, key := range plugin.HostViewKeys {
		out.Views = append(out.Views, viewOption{Key: key, Name: viewName(key)})
	}
	folders, err := p.host.HostFolders(ctx)
	if err != nil {
		return out, p.hostFailure(err)
	}
	out.Folders = make([]folderOption, 0, len(folders))
	for _, f := range folders {
		out.Folders = append(out.Folders, folderOption{ID: f.ID, Name: f.Name, ParentID: f.ParentID})
	}
	sort.SliceStable(out.Folders, func(i, j int) bool {
		if out.Folders[i].Name != out.Folders[j].Name {
			return out.Folders[i].Name < out.Folders[j].Name
		}
		return out.Folders[i].ID < out.Folders[j].ID
	})
	filters, err := p.host.HostFilters(ctx)
	if err != nil {
		return out, p.hostFailure(err)
	}
	out.SmartFolders = make([]filterOption, 0)
	for _, f := range filters {
		if !strings.EqualFold(f.Kind, "view") {
			continue
		}
		out.SmartFolders = append(out.SmartFolders, filterOption{ID: f.ID, Name: f.Name, Enabled: f.Enabled})
	}
	sort.SliceStable(out.SmartFolders, func(i, j int) bool {
		if out.SmartFolders[i].Name != out.SmartFolders[j].Name {
			return out.SmartFolders[i].Name < out.SmartFolders[j].Name
		}
		return out.SmartFolders[i].ID < out.SmartFolders[j].ID
	})
	feeds, err := p.host.HostFeeds(ctx)
	if err != nil {
		return out, p.hostFailure(err)
	}
	out.Feeds = make([]feedOption, 0, len(feeds))
	for _, f := range feeds {
		out.Feeds = append(out.Feeds, feedOption{ID: f.ID, Title: f.Title, FolderID: f.FolderID, SiteURL: f.SiteURL, Type: f.Type})
	}
	sort.SliceStable(out.Feeds, func(i, j int) bool {
		if out.Feeds[i].Title != out.Feeds[j].Title {
			return out.Feeds[i].Title < out.Feeds[j].Title
		}
		return out.Feeds[i].ID < out.Feeds[j].ID
	})
	return out, nil
}
