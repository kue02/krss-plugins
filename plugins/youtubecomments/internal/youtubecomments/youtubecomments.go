// Package youtubecomments 内置插件：在视频详情页底部抓取并显示 YouTube 视频评论。
//
// 形态与 bilicomments 一致：一个 entry.detail.footer 富面板（Page + ui:custom），前端塞进
// 沙箱 iframe，页面用 krss.net 走宿主代理出网。
//
// 取数：无官方 API key，走无鉴权的 InnerTube 内部接口（WEB client）：
//   - POST https://www.youtube.com/youtubei/v1/next?key=<innerTubeKey>
//     body: {context:{client:{clientName:"WEB",clientVersion:...}}, videoId}  → 拿评论 continuation + 首批评论
//   - 再带 continuation POST 同一 next 接口拉第一页评论
//
// 注意：当前开发环境把 www.youtube.com 解析到错误 IP（连接超时），无法实测；
// 页面按实际 JSON 结构防御式解析，任何一步失败都退化为「暂时取不到评论」+ 去原站链接。
package youtubecomments

import (
	"embed"
	"io/fs"

	"github.com/kue02/krss/sdk/plugin"
)

const pluginID = "youtubecomments"

//go:embed all:ui
var uiFS embed.FS

// New 造插件实例（init() 自注册也走这里）。
func New() plugin.Plugin { return Plugin{} }

// Plugin YouTube 评论插件。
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
		Name:        "YouTube 评论",
		Description: "在视频详情页显示 YouTube 视频评论。",
		Version:     "1.0.0",
		Builtin:     false,
		Transport:   plugin.TransportHTTP,
		// DefaultEnabled 留 nil = 默认启用。
		Permissions: []string{plugin.PermissionNetwork, plugin.PermissionUICustom},
	}
}

// Actions 无。
func (Plugin) Actions() []plugin.Action { return nil }

// SettingsSections 无。
func (Plugin) SettingsSections() []plugin.SettingsSection { return nil }

// EntryProcessors 无。
func (Plugin) EntryProcessors() []plugin.EntryProcessor { return nil }

// FetchClassifiers 无。
func (Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// Contributions 一条 entry.detail.footer 富面板，命中 youtube.com 的视频条目。
func (Plugin) Contributions() []plugin.Contribution {
	return []plugin.Contribution{{
		ID:        "comments",
		Surface:   plugin.SurfaceEntryDetailFooter,
		Page:      "index.html",
		Match:     "youtube.com,youtu.be",
		Label:     "评论",
		Icon:      "message-circle",
		Selection: plugin.SelectionNone,
	}}
}

// UIAssets 返回根目录含 index.html 的插件页面 FS（去掉了 ui/ 前缀）。
func (Plugin) UIAssets() fs.FS {
	sub, err := fs.Sub(uiFS, "ui")
	if err != nil {
		panic("youtubecomments: fs.Sub(ui): " + err.Error())
	}
	return sub
}
