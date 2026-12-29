package sharelinks

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/kue02/krss/sdk/plugin"
)

// 声明式宿主 UI 构建器：所有界面都交纯 JSON 规格（FormSpec / LinkResultSpec / PanelSpec），
// 由宿主用 HeroUI 控件画；插件不再提供 HTML/CSS/JS，也不依赖 iframe。

func langIsEN(lang string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "en")
}

func pick(lang, zh, en string) string {
	if langIsEN(lang) {
		return en
	}
	return zh
}

func textOf(lang, zh, en string) plugin.Text {
	return plugin.Plain(pick(lang, zh, en))
}

func targetTypeName(lang, targetType string) string {
	switch targetType {
	case targetSmartFolder:
		return pick(lang, "智能文件夹", "smart folder")
	case targetFolder:
		return pick(lang, "文件夹", "folder")
	case targetFeeds:
		return pick(lang, "订阅组合", "feeds")
	default:
		return pick(lang, "内容视图", "view")
	}
}

func expiryOptions(lang string) []plugin.DeclarativeOption {
	return []plugin.DeclarativeOption{
		{Value: "1", Label: textOf(lang, "1 天", "1 day")},
		{Value: "7", Label: textOf(lang, "7 天", "7 days")},
		{Value: "30", Label: textOf(lang, "30 天", "30 days")},
		{Value: "0", Label: textOf(lang, "永久", "Never")},
	}
}

func shareExpiryField(lang string) plugin.FormField {
	return plugin.FormField{
		Key:      "expiryDays",
		Type:     "select",
		Label:    textOf(lang, "有效期", "Expires"),
		Default:  "30",
		Options:  expiryOptions(lang),
		Required: true,
	}
}

func shareWebField(lang string) plugin.FormField {
	return plugin.FormField{
		Key:     "webEnabled",
		Type:    "switch",
		Label:   textOf(lang, "开放网页版", "Enable web page"),
		Help:    textOf(lang, "关闭后只开放 JSON 与 Atom 只读接口", "When off, only the JSON and Atom endpoints are available"),
		Default: true,
	}
}

// buildShareFormSpec 右键「分享」的配置表单：目标已由右键上下文确定，只让用户选有效期与是否开放网页版。
func buildShareFormSpec(lang, targetType, targetID, targetName string) plugin.FormSpec {
	name := strings.TrimSpace(targetName)
	kind := targetTypeName(lang, targetType)
	var title string
	if name == "" {
		title = pick(lang, "分享"+map[string]string{targetFolder: "文件夹", targetSmartFolder: "智能文件夹"}[targetType], "Share "+map[string]string{targetFolder: "folder", targetSmartFolder: "smart folder"}[targetType])
	} else if langIsEN(lang) {
		title = fmt.Sprintf("Share %s: %s", kind, name)
	} else {
		title = fmt.Sprintf("分享%s「%s」", kind, name)
	}
	if title == "分享" || title == "Share " {
		title = pick(lang, "分享", "Share")
	}
	return plugin.FormSpec{
		Title:       plugin.Plain(title),
		Description: textOf(lang, "生成匿名只读分享链接，可设置有效期与是否开放网页版。", "Create an anonymous read-only link with expiry and web-page options."),
		Icon:        "share2",
		Size:        "md",
		Fields: []plugin.FormField{
			shareExpiryField(lang),
			shareWebField(lang),
		},
		Submit: plugin.ActionSpec{
			Action:  "createLink",
			Label:   textOf(lang, "生成链接", "Create link"),
			Icon:    "link",
			Style:   "primary",
			Surface: plugin.SurfaceSettingsSection,
			Params: map[string]any{
				"targetType": targetType,
				"targetId":   targetID,
			},
		},
		CancelLabel: textOf(lang, "取消", "Cancel"),
	}
}

// buildShareResultSpec createLink 成功后宿主渲染的链接结果模态框。
func buildShareResultSpec(lang string, view LinkView) plugin.LinkResultSpec {
	name := strings.TrimSpace(view.TargetName)
	if name == "" {
		name = pick(lang, "分享目标", "shared target")
	}
	description := pick(lang, fmt.Sprintf("已为「%s」生成只读分享链接。", name), fmt.Sprintf("Read-only share links for “%s”.", name))
	items := make([]plugin.LinkItemSpec, 0, 3)
	if view.WebEnabled {
		items = append(items, plugin.LinkItemSpec{
			Label: textOf(lang, "网页", "Web page"),
			URL:   view.WebURL,
			Open:  true,
		})
	}
	items = append(items,
		plugin.LinkItemSpec{Label: plugin.Plain("JSON"), URL: view.JSONURL},
		plugin.LinkItemSpec{Label: plugin.Plain("Atom"), URL: view.AtomURL},
	)
	return plugin.LinkResultSpec{
		Title:       textOf(lang, "分享链接已生成", "Share link created"),
		Description: plugin.Plain(description),
		Icon:        "link",
		Size:        "md",
		Items:       items,
		Note:        textOf(lang, "可在「设置 → 插件 → 只读分享链接」中查看或撤销这些链接。", "Review or revoke these links in Settings → Plugins → Read-only share links."),
		DoneLabel:   textOf(lang, "完成", "Done"),
	}
}

func folderDepth(folder folderOption, byID map[string]folderOption) int {
	depth := 0
	seen := map[string]bool{folder.ID: true}
	parent := strings.TrimSpace(folder.ParentID)
	for parent != "" && depth < 8 {
		if seen[parent] {
			break
		}
		parentFolder, ok := byID[parent]
		if !ok {
			break
		}
		seen[parent] = true
		depth++
		parent = strings.TrimSpace(parentFolder.ParentID)
	}
	return depth
}

func feedOptions(lang string, feeds []feedOption) []plugin.DeclarativeOption {
	out := make([]plugin.DeclarativeOption, 0, len(feeds))
	for _, feed := range feeds {
		label := strings.TrimSpace(feed.Title)
		if label == "" {
			label = pick(lang, "未命名订阅", "Untitled feed")
		}
		out = append(out, plugin.DeclarativeOption{Value: feed.ID, Label: plugin.Plain(label)})
	}
	return out
}

func buildTargetSections(lang string, targets targetsPayload) []plugin.DeclarativeOptionGroup {
	sections := make([]plugin.DeclarativeOptionGroup, 0, 3)
	if len(targets.Views) > 0 {
		options := make([]plugin.DeclarativeOption, 0, len(targets.Views))
		for _, view := range targets.Views {
			options = append(options, plugin.DeclarativeOption{
				Value: "view:" + view.Key,
				Label: plugin.Plain(view.Name),
			})
		}
		sections = append(sections, plugin.DeclarativeOptionGroup{
			ID:      "views",
			Label:   textOf(lang, "内容视图", "Content views"),
			Options: options,
		})
	}
	if len(targets.SmartFolders) > 0 {
		options := make([]plugin.DeclarativeOption, 0, len(targets.SmartFolders))
		for _, filter := range targets.SmartFolders {
			options = append(options, plugin.DeclarativeOption{
				Value: "smart_folder:" + filter.ID,
				Label: plugin.Plain(filter.Name),
			})
		}
		sections = append(sections, plugin.DeclarativeOptionGroup{
			ID:      "smart-folders",
			Label:   textOf(lang, "智能文件夹", "Smart folders"),
			Options: options,
		})
	}
	if len(targets.Folders) > 0 {
		byID := make(map[string]folderOption, len(targets.Folders))
		for _, folder := range targets.Folders {
			byID[folder.ID] = folder
		}
		options := make([]plugin.DeclarativeOption, 0, len(targets.Folders))
		for _, folder := range targets.Folders {
			label := strings.TrimSpace(folder.Name)
			if label == "" {
				label = pick(lang, "未命名文件夹", "Untitled folder")
			}
			options = append(options, plugin.DeclarativeOption{
				Value: "folder:" + folder.ID,
				Label: plugin.Plain(label),
				Depth: folderDepth(folder, byID),
			})
		}
		sections = append(sections, plugin.DeclarativeOptionGroup{
			ID:      "folders",
			Label:   textOf(lang, "订阅文件夹", "Feed folders"),
			Options: options,
		})
	}
	return sections
}

func formatPanelTime(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return raw
	}
	return formatLocal(parsed)
}

func buildLinkPanelRow(lang string, view LinkView) plugin.PanelRow {
	name := strings.TrimSpace(view.TargetName)
	if name == "" {
		name = pick(lang, "已删除的目标", "Deleted target")
	}
	statusLabel, statusTone := pick(lang, "有效", "Active"), "success"
	if view.Expired {
		statusLabel, statusTone = pick(lang, "已过期", "Expired"), "danger"
	} else if view.TargetMissing {
		statusLabel, statusTone = pick(lang, "目标缺失", "Target missing"), "warning"
	}
	badges := []plugin.PanelBadge{
		{Label: plugin.Plain(targetTypeName(lang, view.TargetType)), Tone: "neutral"},
		{Label: plugin.Plain(statusLabel), Tone: statusTone},
	}
	meta := make([]plugin.Text, 0, 3)
	if created := formatPanelTime(view.CreatedAt); created != "" {
		meta = append(meta, plugin.Plain(pick(lang, "创建于 "+created, "Created "+created)))
	}
	if strings.TrimSpace(view.ExpiresAt) == "" {
		meta = append(meta, textOf(lang, "永久有效", "Never expires"))
	} else if expires := formatPanelTime(view.ExpiresAt); expires != "" {
		meta = append(meta, plugin.Plain(pick(lang, "有效期至 "+expires, "Expires "+expires)))
	}
	if !view.WebEnabled {
		meta = append(meta, textOf(lang, "网页版已关闭", "Web page off"))
	}
	links := make([]plugin.LinkItemSpec, 0, 3)
	if view.WebEnabled {
		links = append(links, plugin.LinkItemSpec{
			Label: textOf(lang, "网页", "Web page"),
			URL:   view.WebURL,
			Open:  true,
		})
	}
	links = append(links,
		plugin.LinkItemSpec{Label: plugin.Plain("JSON"), URL: view.JSONURL},
		plugin.LinkItemSpec{Label: plugin.Plain("Atom"), URL: view.AtomURL},
	)
	return plugin.PanelRow{
		Key:    view.ID,
		Title:  plugin.Plain(name),
		Badges: badges,
		Meta:   meta,
		Links:  links,
		Actions: []plugin.ActionSpec{
			{
				ID:           "revoke",
				Action:       "revokeLink",
				Label:        textOf(lang, "撤销", "Revoke"),
				Icon:         "trash2",
				Style:        "danger",
				Surface:      plugin.SurfaceSettingsSection,
				Params:       map[string]any{"id": view.ID},
				Confirm:      textOf(lang, "撤销后该公开链接立即失效，且无法恢复。", "The public link will stop working immediately and cannot be restored."),
				ConfirmLabel: textOf(lang, "确认撤销", "Revoke link"),
				CancelLabel:  textOf(lang, "取消", "Cancel"),
			},
		},
	}
}

// buildSettingsPanel 设置卡片宿主面板：新建分享表单 + 已有链接列表（动作后按 Refresh 重拉）。
func (p *Plugin) buildSettingsPanel(ctx context.Context, baseURL, lang string) (plugin.PanelSpec, error) {
	targets, err := p.listTargets(ctx)
	if err != nil {
		return plugin.PanelSpec{}, err
	}
	links, err := p.listLinks(ctx, baseURL)
	if err != nil {
		return plugin.PanelSpec{}, err
	}

	fields := []plugin.FormField{
		{
			Key:            "target",
			Type:           "select",
			Label:          textOf(lang, "分享目标", "Share target"),
			Placeholder:    textOf(lang, "选择视图、文件夹或智能文件夹", "Choose a view, folder, or smart folder"),
			Sections:       buildTargetSections(lang, targets),
			ExclusiveGroup: "target",
		},
	}
	rules := []plugin.FormRule{{
		Type:    "anyOf",
		Keys:    []string{"target"},
		Message: textOf(lang, "请选择分享目标或至少一个订阅", "Choose a share target or at least one feed"),
	}}
	if feedOpts := feedOptions(lang, targets.Feeds); len(feedOpts) > 0 {
		fields = append(fields, plugin.FormField{
			Key:            "feeds",
			Type:           "multiSelect",
			Label:          textOf(lang, "或按订阅分享", "Or share feeds"),
			Help:           textOf(lang, "选择多个订阅；与上方分享目标互斥", "Select one or more feeds; mutually exclusive with the target above"),
			Placeholder:    textOf(lang, "选择订阅…", "Select feeds…"),
			Options:        feedOpts,
			Searchable:     true,
			ExclusiveGroup: "target",
		})
		rules[0].Keys = []string{"target", "feeds"}
	}
	fields = append(fields, shareExpiryField(lang), shareWebField(lang))

	rows := make([]plugin.PanelRow, 0, len(links))
	for _, view := range links {
		rows = append(rows, buildLinkPanelRow(lang, view))
	}
	countText := fmt.Sprintf("%d links", len(links))
	if len(links) == 1 {
		countText = "1 link"
	}
	if !langIsEN(lang) {
		countText = fmt.Sprintf("%d 条", len(links))
	}

	formSection := plugin.PanelSection{
		Type:        "form",
		Title:       textOf(lang, "新建分享", "New share"),
		Description: textOf(lang, "选择内容视图、文件夹、智能文件夹，或按多个订阅组合，生成匿名只读链接。", "Share a view, folder, smart folder, or a set of feeds as anonymous read-only links."),
		Fields:      fields,
		Rules:       rules,
		Submit: &plugin.ActionSpec{
			Action:  "createLink",
			Label:   textOf(lang, "生成分享链接", "Create share link"),
			Icon:    "link",
			Style:   "primary",
			Surface: plugin.SurfaceSettingsSection,
		},
		CancelLabel: textOf(lang, "取消", "Cancel"),
	}
	listSection := plugin.PanelSection{
		Type:             "linkList",
		Title:            textOf(lang, "已有链接", "Existing links"),
		Count:            plugin.Plain(countText),
		Rows:             rows,
		EmptyTitle:       textOf(lang, "还没有分享链接", "No share links yet"),
		EmptyDescription: textOf(lang, "在上方选择目标或订阅，生成第一条只读分享链接。", "Choose a target or feeds above to create your first read-only link."),
	}
	return plugin.PanelSpec{
		Sections: []plugin.PanelSection{formSection, listSection},
		Refresh: &plugin.ActionSpec{
			Action:  "settingsPanel",
			Label:   textOf(lang, "刷新", "Refresh"),
			Icon:    "refresh-cw",
			Surface: plugin.SurfaceSettingsSection,
		},
	}, nil
}
