// Package bilicomments 官方外部插件：作为 Krss 的 B 站评论数据提供方（comments.provider）。
//
// 形态：宿主内置评论区负责渲染（排序 / 分页 / 楼中楼 / 作者链接），本插件只提供数据：
// 解析条目 URL 上的 BV / av 号，经宿主代抓拉取 B 站顶层评论与楼中楼回复，按 SDK 契约
// 归一化成 plugin.CommentItem 返回。出网一律走宿主 Net（域名白名单 + 逐域名授权）；
// 登录态从宿主凭证库读取（可选：匿名也能拉到评论）。
//
// 取数接口（匿名可用，无需 wbi 签名，实测 2026-11）：
//   - https://api.bilibili.com/x/web-interface/view?bvid=BVxxxx  → data.aid
//   - https://api.bilibili.com/x/v2/reply/main?type=1&oid=<aid>&mode=<3|2>&ps=20&next=<cursor> → data.replies + data.cursor
//   - https://api.bilibili.com/x/v2/reply/reply?type=1&oid=<aid>&root=<rpid>&ps=20&pn=<pn>&mode=<3|2> → data.replies + data.page
package bilicomments

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/kue02/krss/sdk/plugin"
)

const (
	pluginID       = "bilicomments"
	pluginVersion  = "0.0.3"
	sdkVersion     = "0.1.7"
	minHostVersion = "1.4.9-dev.54"

	// cookieSite 凭证库里 B 站登录态所属站点。
	cookieSite = "bilibili"
	// cookieSettingKey 旧版插件设置里留存的 Cookie 键（凭证库为空时回退读取）。
	cookieSettingKey = "bili_cookie"
)

// Host 是插件对宿主通道的最小依赖面（*sdk.Host 天然满足）；测试用 fake host 顶替。
type Host interface {
	Net(ctx context.Context, req plugin.NetRequest) (plugin.NetResponse, error)
	Credentials(ctx context.Context, site string) (map[string]string, error)
}

// Plugin B 站评论插件本体。依赖通过 New 注入；测试可替换 fake Host / Store。
type Plugin struct {
	host  Host
	store plugin.SettingsStore

	// aidCache bvid → aid 的内存缓存（并发安全）；同一篇视频重复进评论区不必再打 view 接口。
	aidCache sync.Map

	// httpClient 仅在调试钩子 KRSS_BILICOMMENTS_API_BASE 启用时直连该 base 用；
	// 正常链路走 host.Net，不碰标准库出网。
	httpClient *http.Client
}

// 编译期确认扩展点都在。
var (
	_ plugin.Plugin           = (*Plugin)(nil)
	_ plugin.SettingsReceiver = (*Plugin)(nil)
	_ plugin.CommentProvider  = (*Plugin)(nil)
)

// New 构造插件实例。host / store 由 main 注入 sdk.NewHost() / settings 存储；
// 测试可传 fake host 与 fake store。
func New(host Host, store plugin.SettingsStore) *Plugin {
	return &Plugin{
		host:       host,
		store:      store,
		httpClient: &http.Client{Timeout: 15 * time.Second},
	}
}

// ConfigureSettings 满足 plugin.SettingsReceiver：SDK 把 settings.json 存储注入进来。
func (p *Plugin) ConfigureSettings(store plugin.SettingsStore) {
	if p != nil {
		p.store = store
	}
}

// Meta 插件元信息（磁盘 manifest 为外部插件信任边界，这里与 plugin.json 保持一致）。
func (p *Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:             pluginID,
		Name:           "B 站评论",
		Description:    "作为 Krss 的 B 站评论来源，向宿主内置评论区提供视频评论数据。",
		Version:        pluginVersion,
		SDKVersion:     sdkVersion,
		MinHostVersion: minHostVersion,
		Builtin:        false,
		Transport:      plugin.TransportHTTP,
		Permissions: []string{
			plugin.PermissionNetwork,
			plugin.PermissionCommentsProvider,
			plugin.PermissionSettings,
			plugin.PermissionCredentials,
		},
	}
}

// Actions 设置页的扫码登录 / 轮询 / 清除 Cookie 三个动作。
func (p *Plugin) Actions() []plugin.Action {
	return []plugin.Action{loginStartAction{}, loginPollAction{}, cookieClearAction{}}
}

// SettingsSections 无（设置内容由 manifest settings.schema 声明式渲染）。
func (p *Plugin) SettingsSections() []plugin.SettingsSection { return nil }

// EntryProcessors 无。
func (p *Plugin) EntryProcessors() []plugin.EntryProcessor { return nil }

// FetchClassifiers 无。
func (p *Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// CommentProviders 声明本插件提供的 B 站评论来源。
func (p *Plugin) CommentProviders() []plugin.CommentProviderInfo {
	return []plugin.CommentProviderInfo{{
		ID:    pluginID,
		Label: "B 站评论",
		Hosts: []string{"bilibili.com", "b23.tv"},
		Sorts: []string{plugin.CommentSortHot, plugin.CommentSortNew},
	}}
}

// ListComments 分页拉取顶层评论；cursor 为空 = 第一页。
func (p *Plugin) ListComments(ctx context.Context, req plugin.CommentListRequest) (plugin.CommentPage, error) {
	page, err := p.listComments(ctx, req)
	if err != nil {
		return plugin.CommentPage{}, err
	}
	if page.Items == nil {
		page.Items = []plugin.CommentItem{}
	}
	return page, nil
}

// ListCommentReplies 分页拉取某顶层评论的楼中楼回复；rootID 不能为空。
func (p *Plugin) ListCommentReplies(ctx context.Context, req plugin.CommentRepliesRequest) (plugin.CommentPage, error) {
	page, err := p.listReplies(ctx, req)
	if err != nil {
		return plugin.CommentPage{}, err
	}
	if page.Items == nil {
		page.Items = []plugin.CommentItem{}
	}
	return page, nil
}
