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

func configAPIKey(cfg Config) string {
	return md5hex(cfg.Username + ":" + cfg.Password)
}

func enabledBadge(lang string, enabled bool) []plugin.PanelBadge {
	if enabled {
		return []plugin.PanelBadge{{Label: textOf(lang, "已开启", "Enabled"), Tone: "success"}}
	}
	return []plugin.PanelBadge{{Label: textOf(lang, "已关闭", "Disabled"), Tone: "neutral"}}
}

// buildSettingsPanel 构造设置卡片面板：先 info 连接信息，再 form 访问设置。
func buildSettingsPanel(cfg Config, baseURL, lang string) plugin.PanelSpec {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	greaderURL := base + "/api/greader.php"
	feverURL := base + "/fever/"
	feverAltURL := base + "/api/fever.php"

	infoSection := plugin.PanelSection{
		Type:  "info",
		Title: textOf(lang, "客户端接入", "Client Access"),
		Description: textOf(lang,
			"在支持 Google Reader API 或 Fever API 的阅读器里选择自建服务，填入以下地址与专用密码。专用密码与 Krss 登录密码相互独立。",
			"Choose a self-hosted service in a reader that supports the Google Reader API or Fever API, then fill in the address and dedicated password below. The dedicated password is separate from your Krss login password."),
		Groups: []plugin.InfoGroupSpec{
			{
				Key:   "greader",
				Title: plugin.Plain("Google Reader API"),
				Description: textOf(lang,
					"适用于 Reeder、NetNewsWire、ReadYou、FeedMe 等客户端。",
					"For Reeder, NetNewsWire, ReadYou, FeedMe and similar clients."),
				Badges: enabledBadge(lang, cfg.GReaderEnabled),
				Items: []plugin.InfoItemSpec{
					{
						Key:      "greader-url",
						Label:    textOf(lang, "服务器地址", "Server URL"),
						Value:    greaderURL,
						Hint:     textOf(lang, "客户端选择 FreshRSS / Google Reader API 类型时填写完整地址。", "Enter the full URL when the client asks for a FreshRSS / Google Reader API server."),
						Mono:     true,
						Copyable: true,
					},
					{
						Key:      "username",
						Label:    textOf(lang, "用户名", "Username"),
						Value:    cfg.Username,
						Mono:     true,
						Copyable: true,
					},
					{
						Key:      "password",
						Label:    textOf(lang, "专用密码", "Dedicated password"),
						Value:    cfg.Password,
						Mono:     true,
						Copyable: true,
					},
				},
			},
			{
				Key:   "fever",
				Title: plugin.Plain("Fever API"),
				Description: textOf(lang,
					"适用于 Fluent Reader、Fiery Feeds、Unread 等 Fever 客户端。",
					"For Fluent Reader, Fiery Feeds, Unread and other Fever clients."),
				Badges: enabledBadge(lang, cfg.FeverEnabled),
				Items: []plugin.InfoItemSpec{
					{
						Key:      "fever-url",
						Label:    textOf(lang, "服务器地址", "Server URL"),
						Value:    feverURL,
						Hint:     textOf(lang, "也可填写 "+feverAltURL+"。", "You can also use "+feverAltURL+"."),
						Mono:     true,
						Copyable: true,
					},
					{
						Key:      "fever-key",
						Label:    plugin.Plain("API Key"),
						Value:    configAPIKey(cfg),
						Hint:     textOf(lang, "Fever 客户端需要的 API Key 为 MD5(用户名:专用密码)；客户端自动计算时直接填写用户名与专用密码。", "Fever clients expect MD5(username:password) as the API key; if the client computes it itself, enter the username and dedicated password."),
						Mono:     true,
						Copyable: true,
					},
				},
			},
		},
		Actions: []plugin.ActionSpec{
			{
				ID:           "rotatePassword",
				Action:       "rotatePassword",
				Label:        textOf(lang, "重新生成专用密码", "Generate new password"),
				Style:        "secondary",
				Surface:      plugin.SurfaceSettingsSection,
				Confirm:      textOf(lang, "重新生成后旧密码立即失效，所有已连接的客户端都需要更新专用密码。", "The old password stops working immediately; every connected client must be updated."),
				ConfirmLabel: textOf(lang, "确认重置", "Reset password"),
				CancelLabel:  textOf(lang, "取消", "Cancel"),
			},
		},
	}

	formSection := plugin.PanelSection{
		Type:  "form",
		Title: textOf(lang, "访问设置", "Access Settings"),
		Description: textOf(lang,
			"控制两种协议是否开放，并设置第三方阅读器使用的用户名。修改保存后立即生效。",
			"Control which protocols are enabled and the username used by third-party readers. Changes take effect immediately."),
		Fields: []plugin.FormField{
			{
				Key:     "greaderEnabled",
				Type:    "switch",
				Label:   textOf(lang, "启用 Google Reader API", "Enable Google Reader API"),
				Help:    textOf(lang, "兼容 Reeder、NetNewsWire、ReadYou、FeedMe 等客户端", "Works with Reeder, NetNewsWire, ReadYou, FeedMe and similar clients"),
				Default: cfg.GReaderEnabled,
			},
			{
				Key:     "feverEnabled",
				Type:    "switch",
				Label:   textOf(lang, "启用 Fever API", "Enable Fever API"),
				Help:    textOf(lang, "兼容 Fluent Reader、Fiery Feeds、Unread 等客户端", "Works with Fluent Reader, Fiery Feeds, Unread and similar clients"),
				Default: cfg.FeverEnabled,
			},
			{
				Key:      "username",
				Type:     "text",
				Label:    textOf(lang, "用户名", "Username"),
				Help:     textOf(lang, "客户端登录使用的用户名，默认 krss", "Username used by clients to sign in; defaults to krss"),
				Required: true,
				Default:  cfg.Username,
			},
		},
		Submit: &plugin.ActionSpec{
			Action:  "saveSettings",
			Label:   textOf(lang, "保存设置", "Save settings"),
			Style:   "primary",
			Surface: plugin.SurfaceSettingsSection,
		},
	}

	return plugin.PanelSpec{
		Sections: []plugin.PanelSection{infoSection, formSection},
		Refresh: &plugin.ActionSpec{
			Action:  "settingsPanel",
			Label:   textOf(lang, "刷新", "Refresh"),
			Icon:    "refresh-cw",
			Surface: plugin.SurfaceSettingsSection,
		},
	}
}
