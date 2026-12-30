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

// buildSettingsPanel 构造设置卡片面板：先 info 连接信息（每个协议标题右侧带启用开关，
// 关闭时折叠该组内容），再 form 编辑已启用协议的用户名与密码。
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
		Title: plugin.Plain("Google Reader API"),
		Description: textOf(lang,
			"适用于 Reeder、NetNewsWire、ReadYou、FeedMe 等客户端。",
			"For Reeder, NetNewsWire, ReadYou, FeedMe and similar clients."),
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
			{
				Key:      "greader-username",
				Label:    textOf(lang, "用户名", "Username"),
				Value:    cfg.GReaderUsername,
				Mono:     true,
				Copyable: true,
			},
			{
				Key:      "greader-password",
				Label:    textOf(lang, "专用密码", "Dedicated password"),
				Value:    cfg.GReaderPassword,
				Mono:     true,
				Copyable: true,
			},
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
		Title: plugin.Plain("Fever API"),
		Description: textOf(lang,
			"适用于 Fluent Reader、Fiery Feeds、Unread 等 Fever 客户端。",
			"For Fluent Reader, Fiery Feeds, Unread and other Fever clients."),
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
				Key:      "fever-username",
				Label:    textOf(lang, "用户名", "Username"),
				Value:    cfg.FeverUsername,
				Mono:     true,
				Copyable: true,
			},
			{
				Key:      "fever-password",
				Label:    textOf(lang, "专用密码", "Dedicated password"),
				Value:    cfg.FeverPassword,
				Mono:     true,
				Copyable: true,
			},
			{
				Key:      "fever-key",
				Label:    plugin.Plain("API Key"),
				Value:    configAPIKey(cfg),
				Hint:     textOf(lang, "Fever 客户端需要的 API Key 为 MD5(Fever 用户名:Fever 密码)；客户端自动计算时直接填写上面的 Fever 用户名与专用密码", "Fever clients expect MD5(Fever username:Fever password) as the API key; if the client computes it itself, enter the Fever username and dedicated password above"),
				Mono:     true,
				Copyable: true,
			},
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

	infoSection := plugin.PanelSection{
		Type:  "info",
		Title: textOf(lang, "客户端接入", "Client Access"),
		Description: textOf(lang,
			"在支持 Google Reader API 或 Fever API 的阅读器里选择自建服务，填入对应协议的服务地址与凭据。两种协议的用户名和密码各自独立，也与 Krss 登录密码相互独立。",
			"Choose a self-hosted service in a reader that supports the Google Reader API or Fever API, then fill in that protocol's server address and credentials. Each protocol has its own username and password, separate from your Krss login."),
		Groups: []plugin.InfoGroupSpec{greaderGroup, feverGroup},
	}

	var fields []plugin.FormField
	if cfg.GReaderEnabled {
		fields = append(fields,
			plugin.FormField{
				Key:      "greaderUsername",
				Type:     "text",
				Label:    textOf(lang, "Google Reader API 用户名", "Google Reader API username"),
				Help:     textOf(lang, "仅用于 Google Reader API 登录，默认 krss", "Used only for Google Reader API sign-in; defaults to krss"),
				Required: true,
				Default:  cfg.GReaderUsername,
			},
			plugin.FormField{
				Key:      "greaderPassword",
				Type:     "text",
				Label:    textOf(lang, "Google Reader API 密码", "Google Reader API password"),
				Help:     textOf(lang, "可自定义；修改后原有 Google Reader 客户端需更新密码", "Customizable; after changing it, existing Google Reader clients must update their password"),
				Required: true,
				Default:  cfg.GReaderPassword,
			},
		)
	}
	if cfg.FeverEnabled {
		fields = append(fields,
			plugin.FormField{
				Key:      "feverUsername",
				Type:     "text",
				Label:    textOf(lang, "Fever API 用户名", "Fever API username"),
				Help:     textOf(lang, "仅用于 Fever API 登录，默认 krss；API Key = MD5(用户名:密码)", "Used only for Fever API sign-in; defaults to krss; API key = MD5(username:password)"),
				Required: true,
				Default:  cfg.FeverUsername,
			},
			plugin.FormField{
				Key:      "feverPassword",
				Type:     "text",
				Label:    textOf(lang, "Fever API 密码", "Fever API password"),
				Help:     textOf(lang, "可自定义；修改后原有 Fever 客户端需更新密码/API Key", "Customizable; after changing it, existing Fever clients must update their password/API key"),
				Required: true,
				Default:  cfg.FeverPassword,
			},
		)
	}

	sections := []plugin.PanelSection{infoSection}
	if len(fields) > 0 {
		sections = append(sections, plugin.PanelSection{
			Type:  "form",
			Title: textOf(lang, "访问设置", "Access Settings"),
			Description: textOf(lang,
				"修改已启用协议的用户名与密码，保存后立即生效。启用开关在各协议标题右侧，关闭后该协议的信息与字段会折叠隐藏。",
				"Edit the username and password for each enabled protocol; changes take effect immediately. Use the switch on the right of each protocol heading to enable it; disabled protocols are collapsed and hidden."),
			Fields: fields,
			Submit: &plugin.ActionSpec{
				Action:  "saveSettings",
				Label:   textOf(lang, "保存设置", "Save settings"),
				Style:   "primary",
				Surface: plugin.SurfaceSettingsSection,
			},
		})
	}

	return plugin.PanelSpec{
		Sections: sections,
		Refresh: &plugin.ActionSpec{
			Action:  "settingsPanel",
			Label:   textOf(lang, "刷新", "Refresh"),
			Icon:    "refresh-cw",
			Surface: plugin.SurfaceSettingsSection,
		},
	}
}
