package bilicomments

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/kue02/krss/sdk/plugin"
)

// B 站接口常量。实测完整 Chrome UA 会被风控（-352），简短的 Mozilla/5.0 反而稳定。
const (
	apiBase   = "https://api.bilibili.com"
	userAgent = "Mozilla/5.0"
	referer   = "https://www.bilibili.com/"
	pageSize  = 20

	// riskCode 风控码：无 buvid 时偶发 -352，领匿名 buvid 后重试一次即可恢复。
	riskCode = -352
)

// ---- 链接解析 ----

var (
	bvRe  = regexp.MustCompile(`BV[0-9A-Za-z]{10}`)
	avRe  = regexp.MustCompile(`(?i)/av(\d+)`)
	aidRe = regexp.MustCompile(`[?&]aid=(\d+)`)
)

type biliID struct {
	bvid string
	aid  string
}

// parseBiliURL 从条目 URL 解析 BV 号或 av 号；两者都不中返回 ok=false。
func parseBiliURL(raw string) (biliID, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return biliID{}, false
	}
	out := biliID{bvid: bvRe.FindString(s)}
	if m := avRe.FindStringSubmatch(s); m != nil {
		out.aid = m[1]
	} else if m := aidRe.FindStringSubmatch(s); m != nil {
		out.aid = m[1]
	}
	if out.bvid == "" && out.aid == "" {
		return biliID{}, false
	}
	return out, true
}

// ---- 排序映射 ----

// sortMode 把宿主排序口径映射成 B 站 mode：3=最热，2=最新；空/非法回落最热。
func sortMode(sort string) int {
	if sort == plugin.CommentSortNew {
		return 2
	}
	return 3
}

// normalizeSort 回填实际生效的排序（与宿主回落口径一致：空/非法 = hot）。
func normalizeSort(sort string) string {
	if sort == plugin.CommentSortNew {
		return plugin.CommentSortNew
	}
	return plugin.CommentSortHot
}

// ---- 游标编码（不透明；宿主不解析里面的结构）----

type topCursor struct {
	Next   int64  `json:"next"`
	Offset string `json:"offset,omitempty"`
}

func encodeTopCursor(next int64, offset string) string {
	if next == 0 && offset == "" {
		return ""
	}
	raw, _ := json.Marshal(topCursor{Next: next, Offset: offset})
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeTopCursor(cursor string) (next int64, offset string, err error) {
	if cursor == "" {
		return 0, "", nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, "", err
	}
	var c topCursor
	if err := json.Unmarshal(raw, &c); err != nil {
		return 0, "", err
	}
	return c.Next, c.Offset, nil
}

// encodeRepliesCursor 楼中楼游标只记页码 pn（首屏 pn=1，不出游标）。
func encodeRepliesCursor(pn int) string {
	if pn <= 1 {
		return ""
	}
	raw, _ := json.Marshal(map[string]int{"pn": pn})
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeRepliesCursor(cursor string) (int, error) {
	if cursor == "" {
		return 1, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, err
	}
	var c struct {
		Pn int `json:"pn"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return 0, err
	}
	if c.Pn > 0 {
		return c.Pn, nil
	}
	return 1, nil
}

// ---- 响应模型（rpid / mid / ctime 等大整数一律 json.Number，防精度丢失）----

type biliMember struct {
	Mid    json.Number `json:"mid"`
	Uname  string      `json:"uname"`
	Avatar string      `json:"avatar"`
}

type biliContent struct {
	Message string `json:"message"`
}

type biliReply struct {
	Rpid    json.Number `json:"rpid"`
	Member  biliMember  `json:"member"`
	Content biliContent `json:"content"`
	Ctime   json.Number `json:"ctime"`
	Like    json.Number `json:"like"`
	Rcount  json.Number `json:"rcount"`
}

type biliCursor struct {
	AllCount        json.Number `json:"all_count"`
	Next            json.Number `json:"next"`
	IsEnd           bool        `json:"is_end"`
	PaginationReply struct {
		NextOffset string `json:"next_offset"`
	} `json:"pagination_reply"`
}

type biliMainData struct {
	Replies []biliReply `json:"replies"`
	Cursor  biliCursor  `json:"cursor"`
}

type biliMainResp struct {
	Code int           `json:"code"`
	Data *biliMainData `json:"data"`
}

type biliReplyData struct {
	Replies []biliReply `json:"replies"`
	Page    *struct {
		Count json.Number `json:"count"`
	} `json:"page"`
}

type biliReplyResp struct {
	Code int            `json:"code"`
	Data *biliReplyData `json:"data"`
}

type biliViewResp struct {
	Code int `json:"code"`
	Data *struct {
		Aid json.Number `json:"aid"`
	} `json:"data"`
}

type biliSPIResp struct {
	Code int `json:"code"`
	Data *struct {
		B3 string `json:"b_3"`
		B4 string `json:"b_4"`
	} `json:"data"`
}

// ---- 错误归类（中文、可读、不含 Cookie）----

func errNetwork(message string) *plugin.CommentError {
	return plugin.NewCommentError(plugin.CommentErrorNetwork, message, true)
}

func errUnavailable(message string) *plugin.CommentError {
	return plugin.NewCommentError(plugin.CommentErrorUnavailable, message, false)
}

func errUnknown(message string) *plugin.CommentError {
	return plugin.NewCommentError(plugin.CommentErrorUnknown, message, true)
}

func errRisk(message string) *plugin.CommentError {
	return plugin.NewCommentError(plugin.CommentErrorRisk, message, true)
}

// ---- Cookie ----

// normalizeCookie 清洗粘贴进来的 Cookie：去掉开头的 "cookie:" 前缀、换行换成 "; "、去空白。
func normalizeCookie(raw string) string {
	v := strings.TrimSpace(raw)
	v = regexp.MustCompile(`(?i)^\s*cookie\s*:\s*`).ReplaceAllString(v, "")
	v = strings.ReplaceAll(v, "\r", "; ")
	v = strings.ReplaceAll(v, "\n", "; ")
	return strings.TrimSpace(v)
}

// cookieValue 取请求 Cookie：优先宿主凭证库的 bilibili.cookie；为空回退旧版设置 bili_cookie。
// 评论匿名即可拉取，凭证读取失败也降级为匿名，不阻断评论区。
func (p *Plugin) cookieValue(ctx context.Context) string {
	if p.host != nil {
		if creds, err := p.host.Credentials(ctx, cookieSite); err == nil {
			if c := normalizeCookie(creds["cookie"]); c != "" {
				return c
			}
		}
	}
	if p.store != nil {
		if c := normalizeCookie(plugin.Settings{PluginID: pluginID, Store: p.store}.Get(ctx, cookieSettingKey)); c != "" {
			return c
		}
	}
	return ""
}

// mergeCookie 把匿名 buvid Cookie 拼到用户登录态 Cookie 之后（都为空时返回空）。
func mergeCookie(userCookie, buvidCookie string) string {
	parts := make([]string, 0, 2)
	if c := strings.TrimSpace(userCookie); c != "" {
		parts = append(parts, c)
	}
	if c := strings.TrimSpace(buvidCookie); c != "" {
		parts = append(parts, c)
	}
	return strings.Join(parts, "; ")
}

// ---- 出网 ----

// debugBase 调试钩子：非空时把 apiBase 前缀替换成该地址，用标准 http.Client 直连；
// 仅用于本地预览 / 测试，正常链路一律走宿主 Net（域名白名单 + 授权 + 限速）。
func debugBase() string {
	return strings.TrimRight(strings.TrimSpace(os.Getenv("KRSS_BILICOMMENTS_API_BASE")), "/")
}

// fetchBody 代抓一次接口，返回响应体与 HTTP 状态。
func (p *Plugin) fetchBody(ctx context.Context, feedID int64, rawURL, cookie string) ([]byte, int, error) {
	headers := map[string]string{
		"referer":    referer,
		"user-agent": userAgent,
	}
	if cookie != "" {
		headers["cookie"] = cookie
	}

	if base := debugBase(); base != "" {
		target := strings.Replace(rawURL, apiBase, base, 1)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return nil, 0, errNetwork("构造 B 站请求失败")
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := p.httpClient.Do(req)
		if err != nil {
			return nil, 0, errNetwork("连接 B 站失败，请检查网络后重试")
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		return body, resp.StatusCode, nil
	}

	if p.host == nil {
		return nil, 0, errNetwork("宿主通道不可用，请重启插件后重试")
	}
	resp, err := p.host.Net(ctx, plugin.NetRequest{
		URL:     rawURL,
		Method:  http.MethodGet,
		Headers: headers,
		FeedID:  feedID,
	})
	if err != nil {
		return nil, 0, errNetwork("连接 B 站失败，请检查网络后重试")
	}
	return []byte(resp.Body), resp.Status, nil
}

// decodeBody 解析 JSON；非 2xx 归 network（可重试），坏 JSON 归 unknown（可重试）。
func decodeBody(body []byte, status int, out any, what string) error {
	if status < 200 || status >= 300 {
		return errNetwork(fmt.Sprintf("B 站%s接口返回 HTTP %d", what, status))
	}
	if err := json.Unmarshal(body, out); err != nil {
		return errUnknown(fmt.Sprintf("解析 B 站%s响应失败", what))
	}
	return nil
}

// parseFeedID 把条目所属订阅 ID 字符串转 int64；解析失败传 0（宿主按全局规则出网）。
func parseFeedID(s string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return n
}

// ---- 视频 ID 解析 ----

// resolveAid 从条目 URL 解析出评论接口要用的 aid；只有 BV 号时打 view 接口换取 aid（带内存缓存）。
func (p *Plugin) resolveAid(ctx context.Context, rawURL string, feedID string) (string, error) {
	ids, ok := parseBiliURL(rawURL)
	if !ok {
		return "", plugin.NewCommentError(plugin.CommentErrorUnsupported, "不支持的 B 站链接", false)
	}
	if ids.aid != "" {
		return ids.aid, nil
	}
	if v, ok := p.aidCache.Load(ids.bvid); ok {
		return v.(string), nil
	}

	u := apiBase + "/x/web-interface/view?bvid=" + url.QueryEscape(ids.bvid)
	body, status, err := p.fetchBody(ctx, parseFeedID(feedID), u, p.cookieValue(ctx))
	if err != nil {
		return "", err
	}
	var view biliViewResp
	if err := decodeBody(body, status, &view, "视频信息"); err != nil {
		return "", err
	}
	if view.Code != 0 || view.Data == nil {
		return "", errUnavailable(fmt.Sprintf("B 站视频信息返回错误（code=%d）", view.Code))
	}
	aid := view.Data.Aid.String()
	if aid == "" || aid == "0" {
		return "", errUnavailable("未取到 B 站视频 ID")
	}
	p.aidCache.Store(ids.bvid, aid)
	return aid, nil
}

// fetchBuvid 领一对匿名 buvid（x/frontend/finger/spi）；失败返回空串，调用方仍按原 Cookie 重试一次。
func (p *Plugin) fetchBuvid(ctx context.Context, feedID int64, cookie string) string {
	u := apiBase + "/x/frontend/finger/spi"
	body, status, err := p.fetchBody(ctx, feedID, u, cookie)
	if err != nil {
		return ""
	}
	var spi biliSPIResp
	if err := decodeBody(body, status, &spi, "匿名标识"); err != nil {
		return ""
	}
	if spi.Code != 0 || spi.Data == nil || spi.Data.B3 == "" {
		return ""
	}
	buvid := "buvid3=" + spi.Data.B3
	if spi.Data.B4 != "" {
		buvid += "; buvid4=" + spi.Data.B4
	}
	return buvid
}

// ---- 顶层评论 ----

// listComments 拉取一页顶层评论。
func (p *Plugin) listComments(ctx context.Context, req plugin.CommentListRequest) (plugin.CommentPage, error) {
	feedID := parseFeedID(req.Target.FeedID)
	aid, err := p.resolveAid(ctx, req.Target.URL, req.Target.FeedID)
	if err != nil {
		return plugin.CommentPage{}, err
	}

	next, offset, err := decodeTopCursor(req.Cursor)
	if err != nil {
		return plugin.CommentPage{}, plugin.NewCommentError(plugin.CommentErrorUnsupported, "评论分页游标无效", false)
	}
	mode := sortMode(req.Sort)
	cookie := p.cookieValue(ctx)

	resp, err := p.fetchMainPage(ctx, feedID, aid, mode, next, offset, cookie)
	if err != nil {
		return plugin.CommentPage{}, err
	}

	items := make([]plugin.CommentItem, 0, len(resp.Data.Replies))
	for _, r := range resp.Data.Replies {
		items = append(items, mapReply(r, ""))
	}

	allCount, _ := resp.Data.Cursor.AllCount.Int64()
	total := int(allCount)

	nextNext, _ := resp.Data.Cursor.Next.Int64()
	end := resp.Data.Cursor.IsEnd || nextNext == 0
	// 翻页拿到空页：到底（与 app.js 的 pn>1 空页兜底一致）。
	if len(resp.Data.Replies) == 0 && (next > 0 || offset != "") {
		end = true
	}

	hasMore := !end
	var nextCursor string
	if hasMore {
		nextCursor = encodeTopCursor(nextNext, resp.Data.Cursor.PaginationReply.NextOffset)
		if nextCursor == "" {
			hasMore = false
		}
	}

	return plugin.CommentPage{
		Items:      items,
		Total:      total,
		NextCursor: nextCursor,
		HasMore:    hasMore,
		Sort:       normalizeSort(req.Sort),
	}, nil
}

// fetchMainPage 拉 reply/main 一页；-352 风控时领匿名 buvid 后仅重试一次。
func (p *Plugin) fetchMainPage(ctx context.Context, feedID int64, aid string, mode int, next int64, offset, cookie string) (*biliMainResp, error) {
	u := mainPageURL(aid, mode, next, offset)

	body, status, err := p.fetchBody(ctx, feedID, u, cookie)
	if err != nil {
		return nil, err
	}
	var resp biliMainResp
	if err := decodeBody(body, status, &resp, "评论"); err != nil {
		return nil, err
	}
	if resp.Code == riskCode {
		// 仅重试一次：领匿名 buvid 拼进 Cookie；领不到也照常重试（等价于原 Cookie 再试一次）。
		buvid := p.fetchBuvid(ctx, feedID, cookie)
		body2, status2, err2 := p.fetchBody(ctx, feedID, u, mergeCookie(cookie, buvid))
		if err2 != nil {
			return nil, err2
		}
		var resp2 biliMainResp
		if err := decodeBody(body2, status2, &resp2, "评论"); err != nil {
			return nil, err
		}
		if resp2.Code == riskCode {
			return nil, errRisk("B 站接口风控，请稍后重试")
		}
		if resp2.Code != 0 || resp2.Data == nil {
			return nil, errUnavailable(fmt.Sprintf("B 站评论接口返回错误（code=%d）", resp2.Code))
		}
		return &resp2, nil
	}
	if resp.Code != 0 || resp.Data == nil {
		return nil, errUnavailable(fmt.Sprintf("B 站评论接口返回错误（code=%d）", resp.Code))
	}
	return &resp, nil
}

// mainPageURL 拼 reply/main 地址；offset 非空时附加 pagination_str（转义与 app.js 的 encodeURIComponent 一致）。
func mainPageURL(aid string, mode int, next int64, offset string) string {
	u := fmt.Sprintf("%s/x/v2/reply/main?type=1&oid=%s&mode=%d&ps=%d&next=%d",
		apiBase, aid, mode, pageSize, next)
	if offset != "" {
		u += "&pagination_str=" + url.QueryEscape(`{"offset":"`+offset+`"}`)
	}
	return u
}

// ---- 楼中楼 ----

// listReplies 拉取某顶层评论的一页回复。
func (p *Plugin) listReplies(ctx context.Context, req plugin.CommentRepliesRequest) (plugin.CommentPage, error) {
	rootID := strings.TrimSpace(req.RootID)
	if rootID == "" {
		return plugin.CommentPage{}, plugin.NewCommentError(plugin.CommentErrorUnsupported, "缺少顶层评论 ID", false)
	}
	feedID := parseFeedID(req.Target.FeedID)
	aid, err := p.resolveAid(ctx, req.Target.URL, req.Target.FeedID)
	if err != nil {
		return plugin.CommentPage{}, err
	}
	pn, err := decodeRepliesCursor(req.Cursor)
	if err != nil {
		return plugin.CommentPage{}, plugin.NewCommentError(plugin.CommentErrorUnsupported, "回复分页游标无效", false)
	}
	mode := sortMode(req.Sort)
	cookie := p.cookieValue(ctx)

	u := fmt.Sprintf("%s/x/v2/reply/reply?type=1&oid=%s&root=%s&ps=%d&pn=%d&mode=%d",
		apiBase, aid, url.QueryEscape(rootID), pageSize, pn, mode)
	body, status, err := p.fetchBody(ctx, feedID, u, cookie)
	if err != nil {
		return plugin.CommentPage{}, err
	}
	var rep biliReplyResp
	if err := decodeBody(body, status, &rep, "回复"); err != nil {
		return plugin.CommentPage{}, err
	}
	if rep.Code == riskCode {
		return plugin.CommentPage{}, errRisk("B 站接口风控，请稍后重试")
	}
	if rep.Code != 0 || rep.Data == nil {
		return plugin.CommentPage{}, errUnavailable(fmt.Sprintf("B 站回复接口返回错误（code=%d）", rep.Code))
	}

	items := make([]plugin.CommentItem, 0, len(rep.Data.Replies))
	for _, r := range rep.Data.Replies {
		items = append(items, mapReply(r, rootID))
	}

	total := 0
	if rep.Data.Page != nil {
		if n, err := rep.Data.Page.Count.Int64(); err == nil {
			total = int(n)
		}
	}
	// 与 app.js 口径一致：本页满 20 条且未达总数才算还有下一页。
	hasMore := len(rep.Data.Replies) == pageSize && (total == 0 || len(items) < total)
	var nextCursor string
	if hasMore {
		nextCursor = encodeRepliesCursor(pn + 1)
	}

	return plugin.CommentPage{
		Items:      items,
		Total:      total,
		NextCursor: nextCursor,
		HasMore:    hasMore,
		Sort:       normalizeSort(req.Sort),
	}, nil
}

// ---- 条目归一化 ----

// mapReply 把一条 B 站评论归一化成 CommentItem；rootID 为楼中楼回复所属的顶层评论 ID。
func mapReply(r biliReply, rootID string) plugin.CommentItem {
	mid := r.Member.Mid.String()
	name := strings.TrimSpace(r.Member.Uname)
	if name == "" {
		name = "匿名用户"
	}
	profileURL := ""
	if mid != "" && mid != "0" {
		profileURL = "https://space.bilibili.com/" + mid
	}
	like, _ := r.Like.Int64()
	rcount, _ := r.Rcount.Int64()

	createdAt := ""
	if sec, err := r.Ctime.Int64(); err == nil && sec > 0 {
		createdAt = time.Unix(sec, 0).Format(time.RFC3339)
	}

	return plugin.CommentItem{
		ID:     r.Rpid.String(),
		RootID: rootID,
		Author: plugin.CommentAuthor{
			ID:         mid,
			Name:       name,
			AvatarURL:  r.Member.Avatar,
			ProfileURL: profileURL,
		},
		Content:    r.Content.Message,
		CreatedAt:  createdAt,
		LikeCount:  int(like),
		ReplyCount: int(rcount),
	}
}
