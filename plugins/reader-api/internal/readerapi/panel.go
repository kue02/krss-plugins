package readerapi

import (
	"crypto/md5"
	"encoding/hex"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

func md5hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

// configAPIKey 是 Fever API 的 API Key：只由 Fever 服务自己的用户名与密码计算。
func configAPIKey(cfg Config) string {
	return md5hex(cfg.FeverUsername + ":" + cfg.FeverPassword)
}

// buildSettingsPanel 构造设置卡片面板： Fever API → Google Reader API 两个切换式标签页。
// 每个标签页内是该协议完整的服务器地址、API Key、可编辑可复制的用户名/密码与访问设置；
// 协议标题右侧保留启用开关，关闭时折叠该标签页内的信息与字段。
func buildSettingsPanel(cfg Config, baseURL, lang string) plugin.PanelSpec {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	greaderURL := base + "/api/greader.php"
	feverURL := base + "/fever/"
	feverAltURL := base + "/api/fever.php"

	toggleAction := func() plugin.ActionSpec {
		return plugin.ActionSpec{Action: "saveSettings", Surface: plugin.SurfaceSettingsSection}
	}
	greaderGroup := plugin.InfoGroupSpec{
		Key:   "greader",
		Title: textOf(lang, "Google Reader API 配置", "Google Reader API settings"),
		Description: textOf(lang,
			"适用于 Reeder、NetNewsWire、ReadYou、FeedMe 等客户端；凭据仅用于 Google Reader API。",
			"For Reeder, NetNewsWire, ReadYou, FeedMe and similar clients; these credentials are for Google Reader API only."),
		Toggle: &plugin.PanelToggleSpec{
			Key:     "greaderEnabled",
			Label:   textOf(lang, "启用 Google Reader API", "Enable Google Reader API"),
			Checked: cfg.GReaderEnabled,
			Action:  toggleAction(),
		},
		Items: []plugin.InfoItemSpec{
			{
				Key:      "greader-url",
				Label:    textOf(lang, "服务器地址", "Server URL"),
				Value:    greaderURL,
				Hint:     textOf(lang, "客户端选择 FreshRSS / Google Reader API 类型时填写完整地址", "Enter the full URL when the client asks for a FreshRSS / Google Reader API server"),
				Mono:     true,
				Copyable: true,
			},
		},
		Fields: []plugin.FormField{
			{
				Key:      "greaderUsername",
				Type:     "text",
				Label:    textOf(lang, "用户名", "Username"),
				Help:     textOf(lang, "仅用于 Google Reader API 登录，默认 krss", "Used only for Google Reader API sign-in; defaults to krss"),
				Required: true,
				Default:  cfg.GReaderUsername,
				Copyable: true,
			},
			{
				Key:      "greaderPassword",
				Type:     "text",
				Label:    textOf(lang, "密码", "Password"),
				Help:     textOf(lang, "可自定义；修改后原有 Google Reader 客户端需更新密码", "Customizable; after changing it, existing Google Reader clients must update their password"),
				Required: true,
				Default:  cfg.GReaderPassword,
				Copyable: true,
			},
		},
		Submit: &plugin.ActionSpec{
			Action:  "saveSettings",
			Label:   textOf(lang, "保存 Google Reader API 设置", "Save Google Reader API settings"),
			Style:   "primary",
			Surface: plugin.SurfaceSettingsSection,
		},
		Actions: []plugin.ActionSpec{
			{
				ID:           "rotateGReaderPassword",
				Action:       "rotateGReaderPassword",
				Label:        textOf(lang, "重新生成密码", "Generate new password"),
				Style:        "secondary",
				Surface:      plugin.SurfaceSettingsSection,
				Confirm:      textOf(lang, "重新生成后旧的 Google Reader API 密码立即失效，所有已连接的 Google Reader 客户端都需要更新密码。", "The old Google Reader API password stops working immediately; every connected Google Reader client must be updated."),
				ConfirmLabel: textOf(lang, "确认重置", "Reset password"),
				CancelLabel:  textOf(lang, "取消", "Cancel"),
			},
		},
	}
	feverGroup := plugin.InfoGroupSpec{
		Key:   "fever",
		Title: textOf(lang, "Fever API 配置", "Fever API settings"),
		Description: textOf(lang,
			"适用于 Fluent Reader、Fiery Feeds、Unread 等 Fever 客户端；凭据仅用于 Fever API。",
			"For Fluent Reader, Fiery Feeds, Unread and other Fever clients; these credentials are for Fever API only."),
		Toggle: &plugin.PanelToggleSpec{
			Key:     "feverEnabled",
			Label:   textOf(lang, "启用 Fever API", "Enable Fever API"),
			Checked: cfg.FeverEnabled,
			Action:  toggleAction(),
		},
		Items: []plugin.InfoItemSpec{
			{
				Key:      "fever-url",
				Label:    textOf(lang, "服务器地址", "Server URL"),
				Value:    feverURL,
				Hint:     textOf(lang, "Fluent Reader 等客户端填写此地址", "Use this URL for Fluent Reader and similar clients"),
				Mono:     true,
				Copyable: true,
			},
			{
				Key:      "fever-url-alt",
				Label:    textOf(lang, "备用服务器地址", "Alternate Server URL"),
				Value:    feverAltURL,
				Hint:     textOf(lang, "同样兼容，可直接复制使用", "Also compatible; copy this exact URL if needed"),
				Mono:     true,
				Copyable: true,
			},
			{
				Key:      "fever-key",
				Label:    plugin.Plain("API Key"),
				Value:    configAPIKey(cfg),
				Hint:     textOf(lang, "MD5(Fever 用户名:Fever 密码)，随用户名或密码保存自动更新", "MD5(Fever username:Fever password); updates automatically when either credential is saved"),
				Mono:     true,
				Copyable: true,
			},
		},
		Fields: []plugin.FormField{
			{
				Key:      "feverUsername",
				Type:     "text",
				Label:    textOf(lang, "用户名", "Username"),
				Help:     textOf(lang, "仅用于 Fever API 登录，默认 krss；API Key = MD5(用户名:密码)", "Used only for Fever API sign-in; defaults to krss; API key = MD5(username:password)"),
				Required: true,
				Default:  cfg.FeverUsername,
				Copyable: true,
			},
			{
				Key:      "feverPassword",
				Type:     "text",
				Label:    textOf(lang, "密码", "Password"),
				Help:     textOf(lang, "可自定义；修改后原有 Fever 客户端需更新密码/API Key", "Customizable; after changing it, existing Fever clients must update their password/API key"),
				Required: true,
				Default:  cfg.FeverPassword,
				Copyable: true,
			},
		},
		Submit: &plugin.ActionSpec{
			Action:  "saveSettings",
			Label:   textOf(lang, "保存 Fever API 设置", "Save Fever API settings"),
			Style:   "primary",
			Surface: plugin.SurfaceSettingsSection,
		},
		Actions: []plugin.ActionSpec{
			{
				ID:           "rotateFeverPassword",
				Action:       "rotateFeverPassword",
				Label:        textOf(lang, "重新生成密码", "Generate new password"),
				Style:        "secondary",
				Surface:      plugin.SurfaceSettingsSection,
				Confirm:      textOf(lang, "重新生成后旧的 Fever API 密码与 API Key 立即失效，所有已连接的 Fever 客户端都需要更新密码。", "The old Fever API password and API key stop working immediately; every connected Fever client must be updated."),
				ConfirmLabel: textOf(lang, "确认重置", "Reset password"),
				CancelLabel:  textOf(lang, "取消", "Cancel"),
			},
		},
	}

	tabsSection := plugin.PanelSection{
		Type: "tabs",
		Tabs: []plugin.PanelTabSpec{
			{
				Key:   "fever",
				Title: plugin.Plain("Fever API"),
				Sections: []plugin.PanelSection{
					{Type: "info", Groups: []plugin.InfoGroupSpec{feverGroup}},
				},
			},
			{
				Key:   "greader",
				Title: plugin.Plain("Google Reader API"),
				Sections: []plugin.PanelSection{
					{Type: "info", Groups: []plugin.InfoGroupSpec{greaderGroup}},
				},
			},
		},
	}

	return plugin.PanelSpec{
		Sections: []plugin.PanelSection{tabsSection},
		Refresh: &plugin.ActionSpec{
			Action:  "settingsPanel",
			Label:   textOf(lang, "刷新", "Refresh"),
			Icon:    "refresh-cw",
			Surface: plugin.SurfaceSettingsSection,
		},
	}
}
