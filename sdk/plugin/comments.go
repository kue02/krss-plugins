package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// 评论区扩展点契约（comments.provider）。
//
// 宿主内置评论区负责渲染（排序 / 分页 / 楼中楼 / 作者链接），插件只提供数据：
// 声明自己覆盖哪些站点（Hosts），并响应顶层评论拉取与楼中楼回复拉取。
// 内置轨直接实现 CommentProvider；外部轨由宿主经能力派发（/capabilities/comments.provider）
// 桥接，两侧同形（见 registry 枚举方法与宿主 plugin_comment_ext.go）。
//
// 授权：PermissionCommentsProvider（comments.provider）；停用 / 卸载插件 ⇒ 其评论来源
// 一并从评论区消失（注册表不保留残留）。

// PermissionCommentsProvider 「提供评论数据」——允许插件声明评论来源并响应评论 / 回复拉取。
// 契约类型见本文件；能力 key 与权限词同名。
const PermissionCommentsProvider = "comments.provider"

// 评论排序口径。
const (
	CommentSortHot = "hot"
	CommentSortNew = "new"
)

// CommentProviderInfo 一个插件提供的评论来源描述。
type CommentProviderInfo struct {
	// ID 插件内来源标识；与插件 id 组合后在宿主内全局唯一。
	ID string `json:"id"`
	// Label 来源展示名（如「B 站评论」）。
	Label string `json:"label"`
	// Hosts 条目原文 URL 主机后缀（子域自动命中；大小写不敏感）。
	Hosts []string `json:"hosts"`
	// Sorts 支持排序；缺省 ["hot","new"]。
	Sorts []string `json:"sorts,omitempty"`
}

// CommentAuthor 评论作者。
type CommentAuthor struct {
	// ID 作者在原平台的标识（可选；无主页时为空）。
	ID string `json:"id,omitempty"`
	// Name 作者展示名。
	Name string `json:"name"`
	// AvatarURL 头像地址（宿主只保留 http/https，其余清空）。
	AvatarURL string `json:"avatarUrl,omitempty"`
	// ProfileURL 原平台主页；空 = 不可点。
	ProfileURL string `json:"profileUrl,omitempty"`
}

// CommentItem 一条评论（纯文本；换行保留）。
type CommentItem struct {
	// ID 插件内评论标识；与来源组合后宿主据此去重 / 定位。
	ID string `json:"id"`
	// RootID 楼中楼回复所属的顶层评论 ID；顶层评论为空。
	RootID string `json:"rootId,omitempty"`
	// Author 作者。
	Author CommentAuthor `json:"author"`
	// Content 评论正文（纯文本，换行保留）。
	Content string `json:"content"`
	// CreatedAt RFC3339 时间（可选；空 = 未知）。
	CreatedAt string `json:"createdAt,omitempty"`
	// CreatedAtText 平台相对时间兜底（如 YouTube 的 "2 days ago"）；有 CreatedAt 时可省略。
	CreatedAtText string `json:"createdAtText,omitempty"`
	// LikeCount 点赞数（可选）。
	LikeCount int `json:"likeCount,omitempty"`
	// LikeText 点赞文案兜底（YouTube 可给 "1.2K" 之类）。
	LikeText string `json:"likeText,omitempty"`
	// ReplyCount 顶层楼中楼总数（仅顶层评论填）。
	ReplyCount int `json:"replyCount,omitempty"`
	// RepliesCursor 顶层：楼中楼第一页游标（不透明）。
	RepliesCursor string `json:"repliesCursor,omitempty"`
}

// CommentTarget 一条宿主条目，作为拉取评论的定位上下文。
type CommentTarget struct {
	// EntryID 宿主条目 id（字符串；雪花 ID 不进前端数字）。
	EntryID string `json:"entryId,omitempty"`
	// URL 条目原文链接。
	URL string `json:"url"`
	// Title 条目标题（纯文本）。
	Title string `json:"title,omitempty"`
	// FeedID 所属订阅 id。
	FeedID string `json:"feedId,omitempty"`
	// ContentType 条目类型（article / video / podcast / picture / notification / social）。
	ContentType string `json:"contentType,omitempty"`
}

// CommentListRequest 顶层评论拉取请求。
type CommentListRequest struct {
	// ProviderID 来源标识（与描述符 ID 一致；宿主按命中来源注入）。
	ProviderID string        `json:"providerId,omitempty"`
	Target     CommentTarget `json:"target"`
	// Sort 排序；空 = hot。
	Sort string `json:"sort,omitempty"`
	// Cursor 分页游标；空 = 第一页。
	Cursor string `json:"cursor,omitempty"`
	// Limit 期望条数；宿主最终清洗时最多保留 50 条。
	Limit int `json:"limit,omitempty"`
}

// CommentRepliesRequest 楼中楼回复拉取请求。
type CommentRepliesRequest struct {
	// ProviderID 来源标识（与描述符 ID 一致）。
	ProviderID string        `json:"providerId,omitempty"`
	Target     CommentTarget `json:"target"`
	// RootID 顶层评论 ID。
	RootID string `json:"rootId"`
	// Sort 排序；空 = hot。
	Sort string `json:"sort,omitempty"`
	// Cursor 分页游标；空 = 第一页（用顶层 RepliesCursor 或插件自行推导）。
	Cursor string `json:"cursor,omitempty"`
	// Limit 期望条数；宿主最终清洗时最多保留 50 条。
	Limit int `json:"limit,omitempty"`
}

// CommentPage 一次分页拉取结果。
type CommentPage struct {
	// Items 本页评论；空切片 = 本页无更多（宿主保证非 null）。
	Items []CommentItem `json:"items"`
	// Total 评论总数（可选；负数宿主归零）。
	Total int `json:"total,omitempty"`
	// NextCursor 下一页游标；空 + HasMore=false 表示已到末尾。
	NextCursor string `json:"nextCursor,omitempty"`
	// HasMore 是否还有下一页。
	HasMore bool `json:"hasMore"`
	// Sort 实际生效的排序（透传宿主回落口径）。
	Sort string `json:"sort,omitempty"`
}

// CommentErrorKind 评论调用失败归类。
type CommentErrorKind string

const (
	// CommentErrorUnknown 未知错误。
	CommentErrorUnknown CommentErrorKind = "unknown"
	// CommentErrorNetwork 联系不上目标平台 / 网络失败。
	CommentErrorNetwork CommentErrorKind = "network"
	// CommentErrorAuth 未登录 / 登录态失效（不可重试；前端提示去设置登录）。
	CommentErrorAuth CommentErrorKind = "auth"
	// CommentErrorRisk 风控 / 验证码（可重试）。
	CommentErrorRisk CommentErrorKind = "risk"
	// CommentErrorUnavailable 平台暂不可用。
	CommentErrorUnavailable CommentErrorKind = "unavailable"
	// CommentErrorUnsupported 不支持该条目 / 排序。
	CommentErrorUnsupported CommentErrorKind = "unsupported"
)

// CommentError 评论调用失败归类（宿主 200 响应里的 error 字段，Go error 同形）。
type CommentError struct {
	Kind      CommentErrorKind `json:"kind"`
	Message   string           `json:"message"`
	Retryable bool             `json:"retryable,omitempty"`
}

// Error 实现 error 接口。
func (e *CommentError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("comment error: %s: %s", e.Kind, e.Message)
}

// NewCommentError 构造一个评论错误；kind 空白回落 unknown。
func NewCommentError(kind CommentErrorKind, message string, retryable bool) *CommentError {
	if kind == "" {
		kind = CommentErrorUnknown
	}
	return &CommentError{Kind: kind, Message: message, Retryable: retryable}
}

// AsCommentError 把任意 error 归一成 *CommentError：
// nil → nil；已是 *CommentError 原样返回；否则包成 unknown + err.Error()。
func AsCommentError(err error) *CommentError {
	if err == nil {
		return nil
	}
	var ce *CommentError
	if errors.As(err, &ce) {
		return ce
	}
	return NewCommentError(CommentErrorUnknown, err.Error(), false)
}

// CommentProvider 评论来源可选扩展点。内置轨直接实现；外部轨由宿主经能力派发桥接。
type CommentProvider interface {
	// CommentProviders 本插件声明的评论来源（可多个）。
	CommentProviders() []CommentProviderInfo
	// ListComments 分页拉取顶层评论；cursor 为空 = 第一页。
	ListComments(ctx context.Context, req CommentListRequest) (CommentPage, error)
	// ListCommentReplies 分页拉取某顶层评论的楼中楼回复；rootID 不能为空。
	ListCommentReplies(ctx context.Context, req CommentRepliesRequest) (CommentPage, error)
}

// NamedCommentProvider 一个已登记的评论来源（带归属插件）。
type NamedCommentProvider struct {
	PluginID string
	Provider CommentProvider
}

// commentCapabilityHandler 把 CommentProvider 包成 comments.provider 能力实现：
// 入参 payload {op:"list", list:CommentListRequest} / {op:"replies", replies:CommentRepliesRequest}；
// 出参 payload {page:CommentPage} / {error:CommentError}；一律 Go error=nil，错误归类走 payload.error。
func commentCapabilityHandler(provider CommentProvider) CapabilityHandler {
	return func(ctx context.Context, req CapabilityRequest) (CapabilityResult, error) {
		var payload struct {
			Op      string                `json:"op"`
			List    CommentListRequest    `json:"list"`
			Replies CommentRepliesRequest `json:"replies"`
		}
		if len(req.Payload) > 0 {
			if err := json.Unmarshal(req.Payload, &payload); err != nil {
				return commentErrorResult(NewCommentError(CommentErrorUnknown, fmt.Sprintf("comments.provider 载荷解析失败: %v", err), false)), nil
			}
		}
		switch payload.Op {
		case "list":
			page, err := provider.ListComments(ctx, payload.List)
			if err != nil {
				return commentErrorResult(AsCommentError(err)), nil
			}
			normalizeCommentPage(&page)
			raw, _ := json.Marshal(map[string]any{"page": page})
			return CapabilityResult{Payload: raw}, nil
		case "replies":
			page, err := provider.ListCommentReplies(ctx, payload.Replies)
			if err != nil {
				return commentErrorResult(AsCommentError(err)), nil
			}
			normalizeCommentPage(&page)
			raw, _ := json.Marshal(map[string]any{"page": page})
			return CapabilityResult{Payload: raw}, nil
		default:
			return commentErrorResult(NewCommentError(CommentErrorUnsupported, fmt.Sprintf("unsupported op: %q", payload.Op), false)), nil
		}
	}
}

// commentErrorResult 把评论错误包成能力出参 payload（Go error 仍为 nil）。
func commentErrorResult(e *CommentError) CapabilityResult {
	if e == nil {
		e = NewCommentError(CommentErrorUnknown, "unknown comment error", false)
	}
	raw, _ := json.Marshal(map[string]any{"error": e})
	return CapabilityResult{Payload: raw}
}

// normalizeCommentPage 保证 Items 非 null（空页也是 []）。
func normalizeCommentPage(page *CommentPage) {
	if page != nil && page.Items == nil {
		page.Items = []CommentItem{}
	}
}
