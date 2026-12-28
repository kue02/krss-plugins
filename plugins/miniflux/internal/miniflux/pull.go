package miniflux

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/kue02/krss/sdk/plugin"
)

// 单页条数：单次 RPC 只发有限次上游请求（建议一页一次上游请求）。
const pageLimit = 200

// 时钟可在测试中替换。
var now = time.Now

// Pull 一次 pull 调用（一页）。cursor 为空 = 首轮全量；带 since = 增量。
// iconHashes 是宿主已落盘的远端图标指纹（key=SyncFeed.Key），可选；不传按空处理。
func (p *Plugin) Pull(ctx context.Context, cursor string, iconHashes ...map[string]string) (*plugin.SyncPullResult, error) {
	var heldIcons map[string]string
	if len(iconHashes) > 0 {
		heldIcons = iconHashes[0]
	}
	cur, err := decodeCursor(cursor)
	if err != nil {
		return nil, err
	}
	if cur.Since > 0 {
		// 持久化游标只回 since（stage 为空、offset=0）：默认落到变更阶段起点，
		// 否则 switch 落空会返回 nil Pull，宿主报「缺少 pull 字段」。
		if cur.Stage == "" {
			cur.Stage = stageChange
		}
		return p.pullIncremental(ctx, cur, heldIcons)
	}
	return p.pullFirstRound(ctx, cur, heldIcons)
}

// pullFirstRound 首轮：先分类+订阅（ReplaceFeeds 整刷），再分页未读、星标。
func (p *Plugin) pullFirstRound(ctx context.Context, cur pullCursor, iconHashes map[string]string) (*plugin.SyncPullResult, error) {
	client, err := p.client(ctx)
	if err != nil {
		return nil, err
	}

	switch cur.Stage {
	case "", stageInit:
		feedList, err := fetchFeedList(ctx, client, p, iconHashes)
		if err != nil {
			return nil, err
		}
		resp, err := client.Entries(ctx, unreadQuery(0))
		if err != nil {
			return nil, err
		}
		next := pullCursor{V: 1, Stage: stageUnread, Offset: pageLimit}
		if len(resp.Entries) < pageLimit {
			next.Stage = stageStar
			next.Offset = 0
		}
		return &plugin.SyncPullResult{
			NextCursor:   encodeCursor(next),
			Done:         false,
			ReplaceFeeds: true,
			Feeds:        feedList,
			Entries:      mapEntries(resp.Entries),
		}, nil

	case stageUnread:
		resp, err := client.Entries(ctx, unreadQuery(cur.Offset))
		if err != nil {
			return nil, err
		}
		next := pullCursor{V: 1, Stage: stageStar, Offset: 0}
		if len(resp.Entries) >= pageLimit {
			next.Stage = stageUnread
			next.Offset = cur.Offset + pageLimit
		}
		return &plugin.SyncPullResult{
			NextCursor: encodeCursor(next),
			Done:       false,
			Entries:    mapEntries(resp.Entries),
		}, nil

	case stageStar:
		resp, err := client.Entries(ctx, starredQuery(cur.Offset))
		if err != nil {
			return nil, err
		}
		done := len(resp.Entries) < pageLimit
		next := pullCursor{V: 1}
		if done {
			next.Since = sinceWindow(now())
		} else {
			next.Stage = stageStar
			next.Offset = cur.Offset + pageLimit
		}
		return &plugin.SyncPullResult{
			NextCursor: encodeCursor(next),
			Done:       done,
			Entries:    mapEntries(resp.Entries),
		}, nil
	}

	return nil, nil
}

// pullIncremental 增量：changed_after 变更分页 → after 补齐新发布条目；重叠 24h 防漏。
func (p *Plugin) pullIncremental(ctx context.Context, cur pullCursor, iconHashes map[string]string) (*plugin.SyncPullResult, error) {
	client, err := p.client(ctx)
	if err != nil {
		return nil, err
	}

	switch cur.Stage {
	case "", stageChange:
		// 增量轮第一页（offset=0）同样整刷订阅+分类，与远端对账改名/删除/换分组；
		// 后续分页与 after 阶段不再重复带清单。
		var feedList []plugin.SyncFeed
		if cur.Offset == 0 {
			feedList, err = fetchFeedList(ctx, client, p, iconHashes)
			if err != nil {
				return nil, err
			}
		}
		resp, err := client.Entries(ctx, changedQuery(cur.Since, cur.Offset))
		if err != nil {
			return nil, err
		}
		next := pullCursor{V: 1, Since: cur.Since, Stage: stageAfter, Offset: 0}
		if len(resp.Entries) >= pageLimit {
			next.Stage = stageChange
			next.Offset = cur.Offset + pageLimit
		}
		res := &plugin.SyncPullResult{
			NextCursor: encodeCursor(next),
			Done:       false,
			Entries:    mapEntries(resp.Entries),
		}
		if cur.Offset == 0 {
			res.ReplaceFeeds = true
			res.Feeds = feedList
		}
		return res, nil

	case stageAfter:
		resp, err := client.Entries(ctx, afterQuery(cur.Since, cur.Offset))
		if err != nil {
			return nil, err
		}
		done := len(resp.Entries) < pageLimit
		next := pullCursor{V: 1}
		if done {
			next.Since = sinceWindow(now())
		} else {
			next.Stage = stageAfter
			next.Offset = cur.Offset + pageLimit
		}
		return &plugin.SyncPullResult{
			NextCursor: encodeCursor(next),
			Done:       done,
			Entries:    mapEntries(resp.Entries),
		}, nil
	}

	return nil, nil
}

// Feeds 轻量订阅元数据快照（op=feeds，manifest sync.metadataSync=true）：只拉分类+订阅清单
// （含七项规则字段与图标 enrich），绝不调用任何 entries 接口；不消费/推进游标，不写条目映射、
// 不推 outbox。client()/categories/feeds 任一步失败直接返回 RPC error（宿主独立记录 LastFeedsError，
// 不对账、不删本地），不得退化成空清单；成功时 Feeds 必为非 nil 显式数组，远端无订阅返回 []。
func (p *Plugin) Feeds(ctx context.Context, iconHashes ...map[string]string) (*plugin.SyncFeedsResult, error) {
	var heldIcons map[string]string
	if len(iconHashes) > 0 {
		heldIcons = iconHashes[0]
	}
	client, err := p.client(ctx)
	if err != nil {
		return nil, err
	}
	feeds, err := fetchFeedList(ctx, client, p, heldIcons)
	if err != nil {
		return nil, err
	}
	if feeds == nil {
		feeds = []plugin.SyncFeed{}
	}
	return &plugin.SyncFeedsResult{Feeds: feeds}, nil
}

// fetchFeedList 拉分类+订阅并映射成完整清单，随后补齐图标契约；任一步列表失败即报错，
// 绝不返回空清单让宿主误删远端订阅；图标级失败在 enrichIcons 内部吞掉，不影响清单。
func fetchFeedList(ctx context.Context, client *Client, p *Plugin, iconHashes map[string]string) ([]plugin.SyncFeed, error) {
	cats, err := client.Categories(ctx)
	if err != nil {
		return nil, err
	}
	feeds, err := client.Feeds(ctx)
	if err != nil {
		return nil, err
	}
	catMap := make(map[int64]string, len(cats))
	for _, cat := range cats {
		catMap[cat.ID] = cat.Title
	}
	syncFeeds := mapFeeds(feeds, catMap)
	p.enrichIcons(ctx, client, syncFeeds, feeds, iconHashes)
	return syncFeeds, nil
}

// ---- 查询与映射 ----

func unreadQuery(offset int) url.Values {
	q := url.Values{}
	q.Set("status", "unread")
	q.Set("limit", strconv.Itoa(pageLimit))
	q.Set("offset", strconv.Itoa(offset))
	q.Set("order", "published_at")
	q.Set("direction", "desc")
	return q
}

func starredQuery(offset int) url.Values {
	q := url.Values{}
	q.Set("starred", "true")
	q.Set("limit", strconv.Itoa(pageLimit))
	q.Set("offset", strconv.Itoa(offset))
	return q
}

func changedQuery(since int64, offset int) url.Values {
	q := url.Values{}
	q.Set("changed_after", strconv.FormatInt(since, 10))
	q.Set("limit", strconv.Itoa(pageLimit))
	q.Set("offset", strconv.Itoa(offset))
	q.Set("order", "changed_at")
	q.Set("direction", "asc")
	return q
}

func afterQuery(since int64, offset int) url.Values {
	q := url.Values{}
	q.Set("after", strconv.FormatInt(since, 10))
	q.Set("limit", strconv.Itoa(pageLimit))
	q.Set("offset", strconv.Itoa(offset))
	return q
}

func mapFeeds(feeds []feed, cats map[int64]string) []plugin.SyncFeed {
	out := make([]plugin.SyncFeed, 0, len(feeds))
	for _, f := range feeds {
		folder := ""
		if f.Category != nil {
			folder = f.Category.Title
			if title, ok := cats[f.Category.ID]; ok && strings.TrimSpace(title) != "" {
				folder = title
			}
		}
		out = append(out, plugin.SyncFeed{
			Key:     strconv.FormatInt(f.ID, 10),
			URL:     f.FeedURL,
			SiteURL: f.SiteURL,
			Title:   f.Title,
			Folder:  folder,
			IconURL: "",
			Fields:  ruleFieldsMap(f),
		})
	}
	return out
}

// ruleFieldsMap 把远端七项规则原样装进 Fields；七个 key 始终出现，空值也带空串。
func ruleFieldsMap(f feed) map[string]string {
	return map[string]string{
		"scraper_rules":            f.ScraperRules,
		"blocklist_rules":          f.BlocklistRules,
		"keeplist_rules":           f.KeeplistRules,
		"rewrite_rules":            f.RewriteRules,
		"block_filter_entry_rules": f.BlockFilterEntryRules,
		"keep_filter_entry_rules":  f.KeepFilterEntryRules,
		"urlrewrite_rules":         f.URLRewriteRules,
	}
}

func mapEntries(list []entry) []plugin.SyncEntry {
	out := make([]plugin.SyncEntry, 0, len(list))
	for _, e := range list {
		if strings.TrimSpace(e.URL) == "" {
			continue // 无 url 的条目跳过
		}
		se := plugin.SyncEntry{
			Key:         strconv.FormatInt(e.ID, 10),
			FeedKey:     strconv.FormatInt(e.FeedID, 10),
			URL:         e.URL,
			Title:       e.Title,
			Author:      e.Author,
			Content:     e.Content,
			PublishedAt: e.PublishedAt,
			Read:        e.Status == "read",
			Starred:     e.Starred,
		}
		if len(e.Enclosures) > 0 {
			se.EnclosureURL = e.Enclosures[0].URL
			se.EnclosureType = e.Enclosures[0].MimeType
		}
		out = append(out, se)
	}
	return out
}
