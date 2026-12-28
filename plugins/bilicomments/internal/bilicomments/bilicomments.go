// Package bilicomments 内置插件：在视频详情页底部抓取并显示 B 站视频评论。
//
// 形态：一个 entry.detail.footer 的富面板（Page 声明 + ui:custom 权限），前端把页面塞进
// 沙箱 iframe 渲染；页面用 SDK 的 krss.net 走宿主代理出网（沙箱自身 connect-src 'none'）。
//
// 取数：无登录态下走老接口即可，无需 wbi 签名（实测 2026-11）：
//   - https://api.bilibili.com/x/web-interface/view?bvid=BVxxxx  → data.aid
//   - https://api.bilibili.com/x/v2/reply?type=1&oid=<aid>&sort=2&ps=20&pn=1 → data.replies + data.page.count
//
// 拿不到（风控 / 网络不通 / 该条目无评论）时，页面退化为「暂时取不到评论」+ 去原站链接。
package bilicomments

import (
	"embed"
	"io/fs"

	"github.com/kue02/krss/sdk/plugin"
)

const pluginID = "bilicomments"

//go:embed all:ui
var uiFS embed.FS

// New 造插件实例（init() 自注册也走这里）。
func New() plugin.Plugin { return Plugin{} }

// Plugin B 站评论插件。
type Plugin struct{}

// 编译期确认扩展点都在。
var (
	_ plugin.Plugin                = Plugin{}
	_ plugin.ContributionsProvider = Plugin{}
	_ plugin.UIAssets              = Plugin{}
)

// Meta 插件元信息。
func (Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:          pluginID,
		Name:        "B 站评论",
		Description: "在视频详情页显示 B 站视频评论。",
		Version:     "0.0.2",
		Builtin:     false,
		Transport:   plugin.TransportHTTP,
		// DefaultEnabled 留 nil = 默认启用。
		// "credentials"：使用宿主凭证库（读取已保存账号的登录态）；新 SDK 常量尚未发版，先用词表字符串。
		Permissions: []string{plugin.PermissionNetwork, plugin.PermissionUICustom, plugin.PermissionSettings, "credentials"},
	}
}

// Actions 设置页的扫码登录 / 轮询 / 清除 Cookie 三个动作。
func (Plugin) Actions() []plugin.Action {
	return []plugin.Action{loginStartAction{}, loginPollAction{}, cookieClearAction{}}
}

// SettingsSections 无。
func (Plugin) SettingsSections() []plugin.SettingsSection { return nil }

// EntryProcessors 无。
func (Plugin) EntryProcessors() []plugin.EntryProcessor { return nil }

// FetchClassifiers 无。
func (Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// Contributions 一条 entry.detail.footer 富面板，命中 bilibili.com 的视频条目。
func (Plugin) Contributions() []plugin.Contribution {
	return []plugin.Contribution{{
		ID:        "comments",
		Surface:   plugin.SurfaceEntryDetailFooter,
		Page:      "index.html",
		Match:     "bilibili.com,b23.tv",
		Label:     "评论",
		Icon:      "message-circle",
		Selection: plugin.SelectionNone,
	}}
}

// UIAssets 返回根目录含 index.html 的插件页面 FS（去掉了 ui/ 前缀）。
func (Plugin) UIAssets() fs.FS {
	sub, err := fs.Sub(uiFS, "ui")
	if err != nil {
		// ui 目录是编译期 embed 的固定结构，Sub 失败只可能是代码写错，直接 panic 早暴露。
		panic("bilicomments: fs.Sub(ui): " + err.Error())
	}
	return sub
}
