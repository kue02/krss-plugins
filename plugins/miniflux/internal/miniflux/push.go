package miniflux

import (
	"context"
	"errors"
	"strconv"

	"github.com/kue02/krss/sdk/plugin"
)

// 批量分块上限：Miniflux 批量接口单次 entry_ids 不超过 200。
const pushChunkSize = 200

// Push 把用户显式状态变更回写：read/unread 走 status 批量，star/unstar 走 starred 批量。
// 失败逐条归类：网络/5xx/429 可重试；401/403 不可重试（token 无效）；404 视为远端已删除。
func (p *Plugin) Push(ctx context.Context, changes []plugin.SyncChange) (*plugin.SyncPushResult, error) {
	client, err := p.client(ctx)
	if err != nil {
		return nil, err
	}
	res := &plugin.SyncPushResult{}

	statusGroups := map[string][]int64{}
	starGroups := map[bool][]int64{}

	for _, ch := range changes {
		id, parseErr := strconv.ParseInt(ch.EntryKey, 10, 64)
		if parseErr != nil {
			res.Failed = append(res.Failed, plugin.SyncPushFailure{
				EntryKey: ch.EntryKey, Action: ch.Action,
				Error:     "条目 ID 非法：" + ch.EntryKey,
				Retryable: false,
				Code:      plugin.SyncErrorCodeInvalid,
			})
			continue
		}
		switch ch.Action {
		case plugin.SyncActionRead, plugin.SyncActionUnread:
			statusGroups[ch.Action] = append(statusGroups[ch.Action], id)
		case plugin.SyncActionStar, plugin.SyncActionUnstar:
			starred := ch.Action == plugin.SyncActionStar
			starGroups[starred] = append(starGroups[starred], id)
		default:
			res.Failed = append(res.Failed, plugin.SyncPushFailure{
				EntryKey: ch.EntryKey, Action: ch.Action,
				Error:     "未知回写动作：" + ch.Action,
				Retryable: false,
				Code:      plugin.SyncErrorCodeInvalid,
			})
		}
	}

	for action, ids := range statusGroups {
		status := "read"
		if action == plugin.SyncActionUnread {
			status = "unread"
		}
		for _, chunk := range chunkIDs(ids, pushChunkSize) {
			p.applyStatusChunk(ctx, client, chunk, action, status, res)
		}
	}

	for starred, ids := range starGroups {
		for _, chunk := range chunkIDs(ids, pushChunkSize) {
			p.applyStarredChunk(ctx, client, chunk, starred, res)
		}
	}

	return res, nil
}

// applyStatusChunk 一批已读/未读回写；整批成功则全部 Accepted，失败按分类整体 Failed。
func (p *Plugin) applyStatusChunk(ctx context.Context, client *Client, ids []int64, action, status string, res *plugin.SyncPushResult) {
	err := client.UpdateEntriesStatus(ctx, ids, status)
	if err == nil {
		for _, id := range ids {
			res.Accepted = append(res.Accepted, plugin.SyncChange{EntryKey: strconv.FormatInt(id, 10), Action: action})
		}
		return
	}
	retryable, code, msg := classifyPushError(err)
	for _, id := range ids {
		res.Failed = append(res.Failed, failureFor(id, action, msg, code, retryable))
	}
}

// applyStarredChunk 一批星标回写；旧版 Miniflux（<2.3.2）批量 starred 不支持时回退逐条 bookmark toggle。
func (p *Plugin) applyStarredChunk(ctx context.Context, client *Client, ids []int64, starred bool, res *plugin.SyncPushResult) {
	action := plugin.SyncActionUnstar
	if starred {
		action = plugin.SyncActionStar
	}

	if !p.noBatchStarred {
		err := client.UpdateEntriesStarred(ctx, ids, starred)
		if err == nil {
			for _, id := range ids {
				res.Accepted = append(res.Accepted, plugin.SyncChange{EntryKey: strconv.FormatInt(id, 10), Action: action})
			}
			return
		}
		if apiErr, ok := asAPIError(err); ok && (apiErr.Status == 400 || apiErr.Status == 422) {
			p.noBatchStarred = true // 记住该服务器不支持批量 starred，后续不再试批量
		} else {
			retryable, code, msg := classifyPushError(err)
			for _, id := range ids {
				res.Failed = append(res.Failed, failureFor(id, action, msg, code, retryable))
			}
			return
		}
	}

	for _, id := range ids {
		p.applyOneStar(ctx, client, id, starred, action, res)
	}
}

// applyOneStar 逐条回退：GET 读当前 starred，一致即幂等成功；不一致才 toggle bookmark。
func (p *Plugin) applyOneStar(ctx context.Context, client *Client, id int64, starred bool, action string, res *plugin.SyncPushResult) {
	entry, err := client.Entry(ctx, id)
	if err != nil {
		apiErr, ok := asAPIError(err)
		if ok && apiErr.Status == 404 {
			res.Failed = append(res.Failed, failureFor(id, action, "条目已被远端删除", plugin.SyncErrorCodeNotFound, false))
			return
		}
		retryable, code, msg := classifyPushError(err)
		res.Failed = append(res.Failed, failureFor(id, action, msg, code, retryable))
		return
	}
	if entry.Starred == starred {
		// 已经是目标状态：幂等成功，不再 toggle。
		res.Accepted = append(res.Accepted, plugin.SyncChange{EntryKey: strconv.FormatInt(id, 10), Action: action})
		return
	}
	if err := client.Bookmark(ctx, id); err != nil {
		retryable, code, msg := classifyPushError(err)
		res.Failed = append(res.Failed, failureFor(id, action, msg, code, retryable))
		return
	}
	res.Accepted = append(res.Accepted, plugin.SyncChange{EntryKey: strconv.FormatInt(id, 10), Action: action})
}

// classifyPushError 回写失败分类：401/403 不可重试（token 无效）；429/5xx 可重试；其他 4xx 不可重试；传输错误可重试。
// code 取 SDK 通用错误码：404=not_found，401/403=unauthorized，429/5xx/传输错误=upstream，其余 4xx=invalid。
func classifyPushError(err error) (retryable bool, code, message string) {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		switch {
		case apiErr.Status == 401 || apiErr.Status == 403:
			return false, plugin.SyncErrorCodeUnauthorized, "API Token 无效或无权回写：" + apiErr.Message
		case apiErr.Status == 404:
			return false, plugin.SyncErrorCodeNotFound, apiErr.Error()
		case apiErr.Status == 429 || apiErr.Status >= 500:
			return true, plugin.SyncErrorCodeUpstream, apiErr.Error()
		default:
			return false, plugin.SyncErrorCodeInvalid, apiErr.Error()
		}
	}
	return true, plugin.SyncErrorCodeUpstream, err.Error()
}

func asAPIError(err error) (*APIError, bool) {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr, true
	}
	return nil, false
}

func failureFor(id int64, action, msg, code string, retryable bool) plugin.SyncPushFailure {
	return plugin.SyncPushFailure{
		EntryKey:  strconv.FormatInt(id, 10),
		Action:    action,
		Error:     msg,
		Retryable: retryable,
		Code:      code,
	}
}

func chunkIDs(ids []int64, size int) [][]int64 {
	var out [][]int64
	for i := 0; i < len(ids); i += size {
		end := i + size
		if end > len(ids) {
			end = len(ids)
		}
		out = append(out, ids[i:end])
	}
	return out
}
