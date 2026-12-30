// Package zhihucomments 知乎评论插件：作为宿主内置评论区的 comments.provider 数据源，
// 只提供知乎文章 / 回答 / 想法的评论与楼中楼回复数据；界面由宿主渲染。
//
// 登录态：评论接口需要登录 Cookie（z_c0 + d_c0），且请求要带 x-zse-93 / x-zse-96 签名头。
// 扫码登录 / 清除 / 安全验证动作保留在插件设置里（见 login*.go）；Cookie 从宿主凭证库读取，
// 空回落插件设置里的 legacy `zhihu_cookie`。
package zhihucomments

import (
	"context"
	"net/url"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

const (
	pluginID      = "zhihucomments"
	pluginVersion = "0.0.3"
)

// New 构造插件实例。host 由 main 注入 sdk.NewHost()；store 经 SettingsReceiver 注入。
func New(host CommentsHost) *Plugin {
	return &Plugin{host: host}
}

// Plugin 知乎评论插件。
type Plugin struct {
	host  CommentsHost
	store plugin.SettingsStore
}

var (
	_ plugin.Plugin           = (*Plugin)(nil)
	_ plugin.CommentProvider  = (*Plugin)(nil)
	_ plugin.SettingsReceiver = (*Plugin)(nil)
)

// ConfigureSettings 实现 plugin.SettingsReceiver：外部插件进程内注入 settings.json 存储。
func (p *Plugin) ConfigureSettings(store plugin.SettingsStore) {
	p.store = store
}

// Meta 插件元信息。
func (p *Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:          pluginID,
		Name:        "知乎评论",
		Description: "提供知乎文章 / 回答 / 想法的评论数据（需登录），由宿主内置评论区渲染。",
		Version:     pluginVersion,
		Builtin:     false,
		Transport:   plugin.TransportHTTP,
		Permissions: []string{
			plugin.PermissionNetwork,
			plugin.PermissionCommentsProvider,
			plugin.PermissionSettings,
			plugin.PermissionCredentials,
		},
	}
}

// Actions 设置页的扫码登录 / 轮询 / 清除 Cookie，以及宿主内嵌安全验证代理 / 续扫两个内部动作。
func (p *Plugin) Actions() []plugin.Action {
	return []plugin.Action{loginStartAction{}, loginPollAction{}, cookieClearAction{}, loginVerifyAction{}, loginResumeAction{}}
}

// SettingsSections 无（settings schema 在 plugin.json 声明）。
func (p *Plugin) SettingsSections() []plugin.SettingsSection { return nil }

// EntryProcessors 无。
func (p *Plugin) EntryProcessors() []plugin.EntryProcessor { return nil }

// FetchClassifiers 无。
func (p *Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// CommentProviders 声明知乎评论来源。
func (p *Plugin) CommentProviders() []plugin.CommentProviderInfo {
	return []plugin.CommentProviderInfo{{
		ID:    "zhihucomments",
		Label: "知乎评论",
		Hosts: []string{"zhihu.com"},
		Sorts: []string{plugin.CommentSortHot, plugin.CommentSortNew},
	}}
}

// ListComments 分页拉取顶层评论。
func (p *Plugin) ListComments(ctx context.Context, req plugin.CommentListRequest) (plugin.CommentPage, error) {
	target, ok := parseTarget(req.Target.URL)
	if !ok {
		return plugin.CommentPage{}, plugin.NewCommentError(plugin.CommentErrorUnsupported,
			"该页面暂不支持知乎评论", false)
	}
	cookie, dc0, err := p.resolveCookie(ctx)
	if err != nil {
		return plugin.CommentPage{}, err
	}

	order := orderBy(req.Sort)
	var fullURL string
	if strings.TrimSpace(req.Cursor) != "" {
		// 翻页游标就是 paging.next 完整 URL，直接请求（仍按最终 URL path 签名）。
		fullURL = strings.TrimSpace(req.Cursor)
	} else {
		fullURL = rootCommentURL(target.kind, target.id, order)
	}

	resp, err := p.fetchCommentJSON(ctx, req.Target, fullURL, cookie, dc0)
	if err != nil {
		return plugin.CommentPage{}, err
	}
	body, apiErr := classifyResponse(resp)
	if apiErr != nil {
		return plugin.CommentPage{}, apiErr
	}
	page := buildPage(body, "", sortOf(order))
	return page, nil
}

// ListCommentReplies 分页拉取某顶层评论的楼中楼回复。
func (p *Plugin) ListCommentReplies(ctx context.Context, req plugin.CommentRepliesRequest) (plugin.CommentPage, error) {
	rootID := strings.TrimSpace(req.RootID)
	if rootID == "" {
		return plugin.CommentPage{}, plugin.NewCommentError(plugin.CommentErrorUnknown, "缺少顶层评论 ID", false)
	}
	cookie, dc0, err := p.resolveCookie(ctx)
	if err != nil {
		return plugin.CommentPage{}, err
	}

	var fullURL string
	if cursor := strings.TrimSpace(req.Cursor); cursor != "" {
		fullURL = cursor
	} else {
		fullURL = childCommentURL(rootID)
	}

	resp, err := p.fetchCommentJSON(ctx, req.Target, fullURL, cookie, dc0)
	if err != nil {
		return plugin.CommentPage{}, err
	}
	body, apiErr := classifyResponse(resp)
	if apiErr != nil {
		return plugin.CommentPage{}, apiErr
	}
	page := buildPage(body, rootID, sortOf(orderBy(req.Sort)))
	return page, nil
}

// rootCommentURL 顶层评论接口（不显式带 limit/offset，靠 paging.next 自行分页）。
func rootCommentURL(kind, id, order string) string {
	return zhihuAPIHost + "/api/v4/comment_v5/" + kind + "/" +
		url.PathEscape(id) + "/root_comment?order_by=" + url.QueryEscape(order)
}

// childCommentURL 楼中楼回复接口。
func childCommentURL(rootID string) string {
	return zhihuAPIHost + "/api/v4/comment_v5/comment/" +
		url.PathEscape(rootID) + "/child_comment"
}
