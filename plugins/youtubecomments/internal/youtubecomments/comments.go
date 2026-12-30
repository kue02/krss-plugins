package youtubecomments

import (
	"context"
	"fmt"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

// ListComments 分页拉取顶层评论；cursor 为空 = 第一页。
func (p *Plugin) ListComments(ctx context.Context, req plugin.CommentListRequest) (page plugin.CommentPage, err error) {
	defer recoverPanic(&err)
	return p.listComments(ctx, req)
}

// ListCommentReplies 分页拉取某顶层评论的楼中楼回复。
//
// 游标口径：宿主首次回复调用 cursor 可能为空；此时插件无状态，凭 rootId 重新拉首屏，
// 遍历线程找到该顶层评论的回复 continuation token 再请求回复页。cursor 非空则直接作为
// continuation 翻页（顶层 / 楼中楼共用同一 next 接口）。
func (p *Plugin) ListCommentReplies(ctx context.Context, req plugin.CommentRepliesRequest) (page plugin.CommentPage, err error) {
	defer recoverPanic(&err)
	return p.listReplies(ctx, req)
}

func (p *Plugin) listComments(ctx context.Context, req plugin.CommentListRequest) (plugin.CommentPage, error) {
	vid, err := parseVideoID(req.Target.URL)
	if err != nil {
		return plugin.CommentPage{}, err
	}
	feedID := feedIDFromTarget(req.Target.FeedID)
	sort := normalizeSort(req.Sort)

	if strings.TrimSpace(req.Cursor) != "" {
		page, err := p.fetchContinuation(ctx, strings.TrimSpace(req.Cursor), feedID)
		if err != nil {
			return plugin.CommentPage{}, err
		}
		return buildTopPage(page, 0, sort), nil
	}

	first, err := p.fetchVideo(ctx, vid, feedID)
	if err != nil {
		return plugin.CommentPage{}, err
	}
	total := countFrom(first)
	tokens := findSortTokens(first)
	sectionToken := firstContinuationToken(first)
	topToken := tokens.top
	if topToken == "" {
		topToken = sectionToken
	}

	// 首屏每次都先取该排序的排序 token，再用它请求一次 next 拿第一页（与 app.js 行为一致）。
	sortToken := topToken
	if sort == plugin.CommentSortNew {
		sortToken = tokens.newest
	}

	var page map[string]any
	if sortToken != "" {
		cont, err := p.fetchContinuation(ctx, sortToken, feedID)
		if err != nil {
			return plugin.CommentPage{}, err
		}
		// 少数视频首屏就带评论（无 continuation）：退回首屏 section 里的线程。
		if len(threadsFromPage(cont)) == 0 {
			page = first
		} else {
			page = cont
		}
	} else {
		page = first
	}
	return buildTopPage(page, total, sort), nil
}

func (p *Plugin) listReplies(ctx context.Context, req plugin.CommentRepliesRequest) (plugin.CommentPage, error) {
	if strings.TrimSpace(req.RootID) == "" {
		return plugin.CommentPage{}, plugin.NewCommentError(plugin.CommentErrorUnsupported, "缺少顶层评论 ID，无法加载楼中楼回复", false)
	}
	feedID := feedIDFromTarget(req.Target.FeedID)

	if strings.TrimSpace(req.Cursor) != "" {
		page, err := p.fetchContinuation(ctx, strings.TrimSpace(req.Cursor), feedID)
		if err != nil {
			return plugin.CommentPage{}, err
		}
		return buildReplyPage(page, req.RootID), nil
	}

	vid, err := parseVideoID(req.Target.URL)
	if err != nil {
		return plugin.CommentPage{}, err
	}
	first, err := p.fetchVideo(ctx, vid, feedID)
	if err != nil {
		return plugin.CommentPage{}, err
	}
	token := replyTokenForRoot(first, req.RootID)
	if token == "" {
		// 首屏找不到该顶层评论的回复 token：无回复可拉，正常空页。
		return plugin.CommentPage{Items: []plugin.CommentItem{}}, nil
	}
	page, err := p.fetchContinuation(ctx, token, feedID)
	if err != nil {
		return plugin.CommentPage{}, err
	}
	return buildReplyPage(page, req.RootID), nil
}

// fetchVideo 首屏请求：POST next {context, videoId}。
func (p *Plugin) fetchVideo(ctx context.Context, vid string, feedID int64) (map[string]any, error) {
	return newInnertubeClient(p.host).post(ctx, map[string]any{
		"context": clientContext(),
		"videoId": vid,
	}, feedID)
}

// fetchContinuation 翻页 / 回复请求：POST next {context, continuation}。
func (p *Plugin) fetchContinuation(ctx context.Context, token string, feedID int64) (map[string]any, error) {
	return newInnertubeClient(p.host).post(ctx, map[string]any{
		"context":      clientContext(),
		"continuation": token,
	}, feedID)
}

// replyTokenForRoot 首屏线程里找 commentId == rootID 的回复 continuation token。
func replyTokenForRoot(first map[string]any, rootID string) string {
	payloads := payloadIndex(first)
	for _, t := range threadsFromPage(first) {
		c := parseThread(t, payloads)
		if c != nil && c.id == rootID {
			return c.replyToken
		}
	}
	return ""
}

// buildTopPage 组装顶层评论页。
func buildTopPage(page map[string]any, total int, sort string) plugin.CommentPage {
	payloads := payloadIndex(page)
	items := []plugin.CommentItem{}
	for _, t := range threadsFromPage(page) {
		c := parseThread(t, payloads)
		if c == nil || strings.TrimSpace(c.text) == "" {
			continue
		}
		items = append(items, toItem(c, ""))
	}
	next := nextTokenFrom(page)
	return plugin.CommentPage{
		Items:      items,
		Total:      total,
		NextCursor: next,
		HasMore:    next != "",
		Sort:       sort,
	}
}

// buildReplyPage 组装楼中楼回复页。
func buildReplyPage(page map[string]any, rootID string) plugin.CommentPage {
	payloads := payloadIndex(page)
	items := []plugin.CommentItem{}
	for _, it := range pageItems(page) {
		c := parseReplyItem(it, payloads)
		if c == nil || strings.TrimSpace(c.text) == "" {
			continue
		}
		items = append(items, toItem(c, rootID))
	}
	if len(items) == 0 {
		// 回复项也可能直接是 commentRenderer（旧结构）：深搜兜底。
		walk(page, func(o map[string]any) {
			if c := parseLegacy(asMap(o["commentRenderer"])); c != nil && strings.TrimSpace(c.text) != "" {
				items = append(items, toItem(c, rootID))
			}
		})
	}
	next := nextTokenFrom(page)
	return plugin.CommentPage{
		Items:      items,
		NextCursor: next,
		HasMore:    next != "",
	}
}

// toItem 内部解析结果转契约条目。
func toItem(c *parsedComment, rootID string) plugin.CommentItem {
	item := plugin.CommentItem{
		ID: c.id,
		Author: plugin.CommentAuthor{
			Name:       c.author,
			AvatarURL:  c.avatar,
			ProfileURL: c.profileURL,
		},
		Content:       c.text,
		CreatedAtText: c.timeText,
		LikeText:      c.likeText,
		LikeCount:     likeCountFromText(c.likeText),
		ReplyCount:    c.replyCount,
		RepliesCursor: c.replyToken,
	}
	if rootID != "" {
		item.RootID = rootID
	}
	return item
}

// recoverPanic 把解析期 panic 统一转成 *CommentError（unknown，不可重试）。
func recoverPanic(err *error) {
	if r := recover(); r != nil {
		*err = plugin.NewCommentError(plugin.CommentErrorUnknown, fmt.Sprintf("评论解析 panic: %v", r), false)
	}
}
