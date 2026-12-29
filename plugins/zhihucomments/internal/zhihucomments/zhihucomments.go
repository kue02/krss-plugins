// Package zhihucomments 内置插件：在文章/详情页底部抓取并显示知乎评论。
//
// 形态：entry.detail.footer 富面板（Page 声明 + ui:custom 权限），前端塞进沙箱 iframe 渲染；
// 页面通过 SDK 的 krss.net 走宿主代理出网（沙箱自身 connect-src 'none'）。
//
// 取数：知乎评论接口需要登录态（Cookie z_c0 + d_c0），且请求要带 x-zse-93/x-zse-96 签名头。
// 匿名请求会被拒（实测 40353 需登录 / 40362 风控）。因此插件在设置里保存用户粘贴的 Cookie，
// 并对每个请求本地计算 x-zse-96。登录支持扫码（见 ui/app.js 的登录流程）。
//
// 拿不到（未登录 / 风控 / 无评论）时，页面退化为「去知乎看评论」链接。
package zhihucomments

import (
	"embed"
	"io/fs"

	"github.com/kue02/krss/sdk/plugin"
)

const pluginID = "zhihucomments"

//go:embed all:ui
var uiFS embed.FS

// New 造插件实例（init() 自注册也走这里）。
func New() plugin.Plugin { return Plugin{} }

// Plugin 知乎评论插件。
type Plugin struct{}

var (
	_ plugin.Plugin                = Plugin{}
	_ plugin.ContributionsProvider = Plugin{}
	_ plugin.UIAssets              = Plugin{}
)

// Meta 插件元信息。
func (Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:          pluginID,
		Name:        "知乎评论",
		Description: "在文章详情页显示知乎文章 / 回答的评论（需登录）。",
		Version:     "0.0.2",
		Builtin:     false,
		Transport:   plugin.TransportHTTP,
		// DefaultEnabled 留 nil = 默认启用。
		// "credentials"：使用宿主凭证库（读取已保存账号的登录态）；新 SDK 常量尚未发版，先用词表字符串。
		Permissions: []string{plugin.PermissionNetwork, plugin.PermissionUICustom, plugin.PermissionSettings, "credentials"},
	}
}

// Actions 设置页的扫码登录 / 轮询 / 清除 Cookie，以及宿主内嵌安全验证代理 / 续扫两个内部动作。
func (Plugin) Actions() []plugin.Action {
	return []plugin.Action{loginStartAction{}, loginPollAction{}, cookieClearAction{}, loginVerifyAction{}, loginResumeAction{}}
}

// SettingsSections 无。
func (Plugin) SettingsSections() []plugin.SettingsSection { return nil }

// EntryProcessors 无。
func (Plugin) EntryProcessors() []plugin.EntryProcessor { return nil }

// FetchClassifiers 无。
func (Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// Contributions 一条 entry.detail.footer 富面板，命中 zhihu.com 的文章/回答条目。
func (Plugin) Contributions() []plugin.Contribution {
	return []plugin.Contribution{{
		ID:        "comments",
		Surface:   plugin.SurfaceEntryDetailFooter,
		Page:      "index.html",
		Match:     "zhihu.com",
		Label:     "知乎评论",
		Icon:      "message-circle",
		Selection: plugin.SelectionNone,
	}}
}

// UIAssets 返回根目录含 index.html 的插件页面 FS（去掉了 ui/ 前缀）。
func (Plugin) UIAssets() fs.FS {
	sub, err := fs.Sub(uiFS, "ui")
	if err != nil {
		panic("zhihucomments: fs.Sub(ui): " + err.Error())
	}
	return sub
}
