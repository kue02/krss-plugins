// Package youtubecomments 把 YouTube 视频评论作为 Krss 宿主内置评论区的数据源（comments.provider）。
//
// 形态：插件只提供评论数据，评论区由宿主内置组件渲染（排序 / 分页 / 楼中楼 / 作者链接）；
// 不再自带自绘 iframe 面板与界面资源。
//
// 取数：无官方 API key，走无鉴权的 InnerTube 内部接口（WEB client），出网一律由宿主代抓
// （host.Net），域名白名单见 plugin.json 的 network.hosts。
//
// 业务逻辑自旧版 UI 侧 app.js 忠实移植：videoId 解析、clientContext、next 请求、
// continuation 游标、排序 tokens、legacy/modern 评论节点、回复 continuation、作者主页、
// 楼中楼回填等，结构随 YouTube 版本会变，全部防御式解析。
package youtubecomments

import (
	"context"

	"github.com/kue02/krss/sdk/plugin"
)

const (
	pluginID     = "youtubecomments"
	pluginLabel  = "YouTube 评论"
	pluginVer    = "0.0.2"
	sdkVersion   = "0.1.7"
	minHostVer   = "1.4.9-dev.54"
	clientName   = "WEB"
	clientVer    = "2.20240726.00.00"
	innertubeURL = "https://www.youtube.com/youtubei/v1/next?prettyPrint=false"
)

// Host 是插件对宿主网络通道的最小依赖面（*sdk.Host 天然满足）。
type Host interface {
	Net(ctx context.Context, req plugin.NetRequest) (plugin.NetResponse, error)
}

// Plugin YouTube 评论插件本体。
type Plugin struct {
	host Host
}

// 编译期确认扩展点都在。
var (
	_ plugin.Plugin          = (*Plugin)(nil)
	_ plugin.CommentProvider = (*Plugin)(nil)
)

// New 造插件实例（兼容旧测试：无注入宿主通道，真实运行由 main.go 注入 sdk.NewHost()）。
func New() plugin.Plugin { return NewPlugin(nil) }

// NewPlugin 注入宿主依赖构造插件实例；host 为 nil 时仅可用于单元测试（不会真发起请求）。
func NewPlugin(host Host) *Plugin {
	return &Plugin{host: host}
}

// Meta 插件元信息（磁盘 manifest 为外部插件信任边界，这里与 plugin.json 保持一致）。
func (p *Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:             pluginID,
		Name:           pluginLabel,
		Description:    "在视频详情页显示 YouTube 视频评论。",
		Version:        pluginVer,
		SDKVersion:     sdkVersion,
		MinHostVersion: minHostVer,
		Builtin:        false,
		Transport:      plugin.TransportHTTP,
		Icon:           "icon.svg",
		Permissions: []string{
			plugin.PermissionNetwork,
			plugin.PermissionCommentsProvider,
		},
	}
}

// Actions 无。
func (p *Plugin) Actions() []plugin.Action { return nil }

// SettingsSections 无。
func (p *Plugin) SettingsSections() []plugin.SettingsSection { return nil }

// EntryProcessors 无。
func (p *Plugin) EntryProcessors() []plugin.EntryProcessor { return nil }

// FetchClassifiers 无。
func (p *Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// CommentProviders 声明本插件提供的评论来源。
func (p *Plugin) CommentProviders() []plugin.CommentProviderInfo {
	return []plugin.CommentProviderInfo{{
		ID:    pluginID,
		Label: pluginLabel,
		Hosts: []string{"youtube.com", "youtu.be"},
		Sorts: []string{plugin.CommentSortHot, plugin.CommentSortNew},
	}}
}
