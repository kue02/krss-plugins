package tailscale

import "github.com/kue02/krss/sdk/plugin"

// settingsSchema 与 plugin.json 的 settings.schema 同源：外部轨以磁盘 manifest 为准，
// 这里随 Meta 下发只是内置轨 parity，两边改字段要同步。
func settingsSchema() *plugin.SettingsSchema {
	return &plugin.SettingsSchema{
		Version: 1,
		Groups: []plugin.SchemaGroup{{
			ID:          "tailscale",
			Title:       "Tailscale 远程访问",
			Description: "通过 Tailscale 把本机 Krss 开放到 Tailnet 或公网 Funnel。",
			Layout:      "stack",
			Fields: []plugin.SchemaField{
				{
					Type:    "select",
					Key:     "mode",
					Label:   "访问模式",
					Default: ModeTailnet,
					Help:    "「公网访问（Funnel）」会把 Krss 暴露到公网，仅在已启用登录鉴权、内容受信任时使用；需在管理后台为节点开通 Funnel。",
					Options: []plugin.Option{
						{Value: ModeTailnet, Label: "仅 Tailnet 内访问"},
						{Value: ModeFunnel, Label: "公网访问（Funnel）"},
					},
				},
				{
					Type:        "password",
					Key:         "authKey",
					Label:       "Auth Key（可选）",
					Secret:      true,
					Placeholder: "首次登录用，已有节点状态可留空",
					Help:        "在 Tailscale 管理后台 → Keys 创建；已有本机节点状态时可留空，走浏览器登录链接。",
				},
				{
					Type:        "text",
					Key:         "hostname",
					Label:       "机器名",
					Default:     defaultHostname,
					Placeholder: defaultHostname,
				},
			},
		}},
	}
}
