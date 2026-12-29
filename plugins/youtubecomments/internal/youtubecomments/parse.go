package youtubecomments

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

// ---- 通用 JSON 遍历（防御式解析，map[string]any / []any 下钻） ----

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// walk 深度遍历：每个对象（非数组）都喂给 visit，数组继续下钻。
func walk(v any, visit func(map[string]any)) {
	switch n := v.(type) {
	case []any:
		for _, x := range n {
			walk(x, visit)
		}
	case map[string]any:
		visit(n)
		for _, x := range n {
			walk(x, visit)
		}
	}
}

// runsText 从 runs 文本块取纯文本（simpleText 或 runs[].text，换行保留）。
func runsText(o map[string]any) string {
	if o == nil {
		return ""
	}
	if s, ok := o["simpleText"].(string); ok {
		return s
	}
	var b strings.Builder
	for _, r := range asSlice(o["runs"]) {
		if rm := asMap(r); rm != nil {
			if t, ok := rm["text"].(string); ok {
				b.WriteString(t)
			}
		}
	}
	return b.String()
}

// ---- 首屏：评论区 section / 总数 / 排序 token ----

// findCommentsSection 评论区所在的 itemSectionRenderer（sectionIdentifier / targetId 含 comment 即认）。
func findCommentsSection(root map[string]any) map[string]any {
	var found map[string]any
	walk(root, func(o map[string]any) {
		if found != nil {
			return
		}
		if isr := asMap(o["itemSectionRenderer"]); isr != nil {
			if strings.Contains(str(isr["sectionIdentifier"]), "comment") ||
				strings.Contains(str(isr["targetId"]), "comment") {
				found = isr
			}
		}
	})
	return found
}

// findCountText 评论总数文案（commentsHeaderRenderer.countText / commentsEntryPointHeaderRenderer.commentCount）。
func findCountText(root map[string]any) string {
	t := ""
	walk(root, func(o map[string]any) {
		if t != "" {
			return
		}
		if h := asMap(o["commentsHeaderRenderer"]); h != nil {
			t = runsText(asMap(h["countText"]))
		} else if h := asMap(o["commentsEntryPointHeaderRenderer"]); h != nil {
			t = runsText(asMap(h["commentCount"]))
		}
	})
	return strings.TrimSpace(t)
}

// countLabel 只有真的带数字才拿来当计数（纯「评论」标签不算）。
func countLabel(raw string) string {
	raw = strings.TrimSpace(raw)
	if !regexp.MustCompile(`\d`).MatchString(raw) {
		return ""
	}
	return raw
}

// countFrom 从总数文案里提取整数；含万/亿等单位或解析不出时回落 0。
func countFrom(root map[string]any) int {
	label := countLabel(findCountText(root))
	if label == "" {
		return 0
	}
	digits := strings.NewReplacer(",", "", "，", "").Replace(label)
	num := regexp.MustCompile(`^\d+`).FindString(digits)
	if num == "" {
		return 0
	}
	n, _ := strconv.Atoi(num)
	return n
}

// sortTokens 首屏排序菜单：Top→hot、Newest→new，各带 continuation token。
type sortTokens struct {
	top    string
	newest string
}

func findSortTokens(root map[string]any) sortTokens {
	var out sortTokens
	walk(root, func(o map[string]any) {
		sm := asMap(o["sortFilterSubMenuRenderer"])
		if sm == nil {
			return
		}
		for i, it := range asSlice(sm["subMenuItems"]) {
			itm := asMap(it)
			if itm == nil {
				continue
			}
			title := runsText(asMap(itm["title"]))
			if title == "" {
				title = str(itm["title"])
			}
			ep := asMap(itm["serviceEndpoint"])
			if ep == nil {
				ep = asMap(itm["navigationEndpoint"])
			}
			cmd := asMap(ep["continuationCommand"])
			token := str(cmd["token"])
			if token == "" {
				continue
			}
			t := strings.ToLower(strings.TrimSpace(title))
			key := ""
			switch {
			case regexp.MustCompile(`new|最新`).MatchString(t):
				key = "newest"
			case regexp.MustCompile(`top|hot|最热|热门`).MatchString(t):
				key = "top"
			}
			if key == "" {
				// 菜单缺省顺序兜底：idx 0=top，1=newest。
				switch i {
				case 0:
					key = "top"
				case 1:
					key = "newest"
				}
			}
			switch key {
			case "newest":
				if out.newest == "" {
					out.newest = token
				}
			case "top":
				if out.top == "" {
					out.top = token
				}
			}
		}
	})
	return out
}

// firstContinuationToken 从首屏 section 深搜末尾 continuationItemRenderer 的 token（评论区入口）。
func firstContinuationToken(root map[string]any) string {
	var token string
	walk(root, func(o map[string]any) {
		if token != "" {
			return
		}
		if cir := asMap(o["continuationItemRenderer"]); cir != nil {
			if ep := asMap(cir["continuationEndpoint"]); ep != nil {
				if cmd := asMap(ep["continuationCommand"]); cmd != nil {
					token = str(cmd["token"])
				}
			}
		}
	})
	// 入口还可能挂在 commentsEntryPointHeaderRenderer 上（评论区未展开的视频）。
	if token == "" {
		walk(root, func(o map[string]any) {
			if token != "" {
				return
			}
			h := asMap(o["commentsEntryPointHeaderRenderer"])
			if h == nil {
				return
			}
			if ep := asMap(h["continuationEndpoint"]); ep != nil {
				if cmd := asMap(ep["continuationCommand"]); cmd != nil {
					token = str(cmd["token"])
				}
			}
		})
	}
	return token
}

// ---- 分页 / 回复 continuation 提取 ----

// pageItems 一页响应里 onResponseReceivedEndpoints 携带的 continuationItems（顺序稳定）。
func pageItems(page map[string]any) []any {
	var items []any
	for _, ep := range asSlice(page["onResponseReceivedEndpoints"]) {
		epm := asMap(ep)
		if epm == nil {
			continue
		}
		var list []any
		if a := asMap(epm["appendContinuationItemsAction"]); a != nil {
			list = asSlice(a["continuationItems"])
		} else if r := asMap(epm["reloadContinuationItemsCommand"]); r != nil {
			list = asSlice(r["continuationItems"])
		}
		items = append(items, list...)
	}
	return items
}

// threadsFromPage 一页里的 commentThreadRenderer；优先 continuationItems，否则深搜整页。
func threadsFromPage(page map[string]any) []map[string]any {
	var threads []map[string]any
	for _, it := range pageItems(page) {
		if t := asMap(asMap(it)["commentThreadRenderer"]); t != nil {
			threads = append(threads, t)
		}
	}
	if len(threads) == 0 {
		walk(page, func(o map[string]any) {
			if t := asMap(o["commentThreadRenderer"]); t != nil {
				threads = append(threads, t)
			}
		})
	}
	return threads
}

// nextTokenFrom 下一页 token：优先 continuationItems 末尾的 continuationItemRenderer。
func nextTokenFrom(page map[string]any) string {
	items := pageItems(page)
	for i := len(items) - 1; i >= 0; i-- {
		if cir := asMap(asMap(items[i])["continuationItemRenderer"]); cir != nil {
			if ep := asMap(cir["continuationEndpoint"]); ep != nil {
				if cmd := asMap(ep["continuationCommand"]); cmd != nil {
					if token := str(cmd["token"]); token != "" {
						return token
					}
				}
			}
		}
	}
	return ""
}

// payloadIndex 新版 frameworkUpdates 的 commentEntityPayload 按 key 建索引。
func payloadIndex(page map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	muts := asSlice(asMap(asMap(page["frameworkUpdates"])["entityBatchUpdate"])["mutations"])
	for _, m := range muts {
		p := asMap(asMap(asMap(m)["payload"])["commentEntityPayload"])
		if p != nil {
			if key := str(p["key"]); key != "" {
				out[key] = p
			}
		}
	}
	return out
}

// ---- 单条评论解析 ----

type parsedComment struct {
	id         string
	author     string
	avatar     string
	profileURL string
	text       string
	timeText   string
	likeText   string
	likeCount  int
	replyCount int
	replyToken string
}

// parseLegacy 旧版 commentRenderer。
func parseLegacy(cr map[string]any) *parsedComment {
	if cr == nil {
		return nil
	}
	out := &parsedComment{
		id:       str(cr["commentId"]),
		author:   orDefault(runsText(asMap(cr["authorText"])), "匿名用户"),
		text:     runsText(asMap(cr["contentText"])),
		timeText: runsText(asMap(cr["publishedTimeText"])),
		likeText: runsText(asMap(cr["voteCount"])),
	}
	if th := asMap(cr["authorThumbnail"]); th != nil {
		if ts := asSlice(th["thumbnails"]); len(ts) > 0 {
			if last := asMap(ts[len(ts)-1]); last != nil {
				out.avatar = str(last["url"])
			}
		}
	}
	out.profileURL = profileURLFromRenderer(cr)
	return out
}

// parseModern 新版 commentEntityPayload（properties / author / toolbar）。
func parseModern(vm, payload map[string]any) *parsedComment {
	if payload == nil {
		return nil
	}
	pr := asMap(payload["properties"])
	if pr == nil {
		return nil
	}
	a := asMap(payload["author"])
	tb := asMap(payload["toolbar"])
	out := &parsedComment{
		id:       str(pr["commentId"]),
		author:   orDefault(str(a["displayName"]), "匿名用户"),
		avatar:   str(a["avatarThumbnailUrl"]),
		timeText: str(pr["publishedTime"]),
	}
	if c := asMap(pr["content"]); c != nil {
		out.text = str(c["content"])
	}
	out.likeText = orDefault(str(tb["likeCountNotliked"]), str(tb["likeCountLiked"]))
	out.profileURL = modernProfileURL(a)
	return out
}

// parseThread 从 commentThreadRenderer 解析顶层评论（legacy / modern 都支持）。
func parseThread(t map[string]any, payloads map[string]map[string]any) *parsedComment {
	if t == nil {
		return nil
	}
	vmHost := asMap(t["commentViewModel"])
	vm := asMap(vmHost["commentViewModel"])
	var c *parsedComment
	switch {
	case vm != nil && str(vm["commentKey"]) != "":
		c = parseModern(vm, payloads[str(vm["commentKey"])])
		if c == nil {
			// payload 不在本页 frameworkUpdates：退回 VM 自带信息。
			c = &parsedComment{id: str(vm["commentId"]), author: "匿名用户"}
		}
	default:
		c = parseLegacy(asMap(asMap(t["comment"])["commentRenderer"]))
	}
	if c != nil {
		c.replyToken, c.replyCount = replyInfo(t)
	}
	return c
}

// parseReplyItem 回复页里的一条回复（commentRenderer / commentThreadRenderer / commentViewModel）。
func parseReplyItem(it any, payloads map[string]map[string]any) *parsedComment {
	im := asMap(it)
	if im == nil {
		return nil
	}
	switch {
	case asMap(im["commentThreadRenderer"]) != nil:
		return parseThread(im["commentThreadRenderer"].(map[string]any), payloads)
	case asMap(im["commentRenderer"]) != nil:
		return parseLegacy(asMap(im["commentRenderer"]))
	case asMap(im["commentViewModel"]) != nil:
		vmh := asMap(im["commentViewModel"])
		vm := asMap(vmh["commentViewModel"])
		if vm == nil {
			vm = vmh
		}
		return parseModern(vm, payloads[str(vm["commentKey"])])
	}
	return nil
}

// replyInfo 从 thread 取回复 continuation token 与回复数。
func replyInfo(t map[string]any) (token string, count int) {
	host := asMap(t["replies"])
	if host != nil {
		walk(host, func(o map[string]any) {
			if token != "" {
				return
			}
			if cir := asMap(o["continuationItemRenderer"]); cir != nil {
				if ep := asMap(cir["continuationEndpoint"]); ep != nil {
					if cmd := asMap(ep["continuationCommand"]); cmd != nil {
						token = str(cmd["token"])
					}
				}
			}
		})
	}
	// 回复数：优先 commentViewModel.replies 数值字段。
	walk(t, func(o map[string]any) {
		if count > 0 {
			return
		}
		vmh := asMap(o["commentViewModel"])
		if vmh == nil {
			return
		}
		vm := asMap(vmh["commentViewModel"])
		if vm == nil {
			vm = vmh
		}
		if n, ok := vm["replies"].(float64); ok && n > 0 {
			count = int(n)
		}
	})
	// 其次从「查看 N 条回复」按钮文案里抠数字。
	if count == 0 && host != nil {
		var texts []string
		walk(host, func(o map[string]any) {
			if br := asMap(o["buttonRenderer"]); br != nil {
				texts = append(texts, runsText(asMap(br["text"])))
			}
			if mt := asMap(o["moreText"]); mt != nil {
				texts = append(texts, runsText(mt))
			}
		})
		for _, tx := range texts {
			if m := regexp.MustCompile(`(\d[\d,]*)`).FindStringSubmatch(tx); m != nil {
				n, _ := strconv.Atoi(strings.ReplaceAll(m[1], ",", ""))
				if n > 0 {
					count = n
					break
				}
			}
		}
	}
	return token, count
}

// ---- 作者主页 URL ----

// findBrowseEndpoint 在评论节点里找第一个 browseEndpoint（authorEndpoint / authorText.runs 导航端点）。
func findBrowseEndpoint(cr map[string]any) map[string]any {
	var be map[string]any
	walk(cr, func(o map[string]any) {
		if be != nil {
			return
		}
		if e := asMap(o["browseEndpoint"]); e != nil {
			be = e
		}
	})
	return be
}

// profileURLFromRenderer 旧版作者主页：canonicalBaseUrl 优先，否则 browseId(UC...) 拼 channel 链接。
func profileURLFromRenderer(cr map[string]any) string {
	be := findBrowseEndpoint(cr)
	if be == nil {
		return ""
	}
	if cb := strings.TrimSpace(str(be["canonicalBaseUrl"])); cb != "" {
		return normalizeYouTubeURL(cb)
	}
	if bid := strings.TrimSpace(str(be["browseId"])); strings.HasPrefix(bid, "UC") {
		return "https://www.youtube.com/channel/" + bid
	}
	return ""
}

// modernProfileURL 新版作者主页：author.channelId(UC...) → channel 链接。
func modernProfileURL(a map[string]any) string {
	if a == nil {
		return ""
	}
	if cid := strings.TrimSpace(str(a["channelId"])); strings.HasPrefix(cid, "UC") {
		return "https://www.youtube.com/channel/" + cid
	}
	return ""
}

// normalizeYouTubeURL 把 /@handle、/channel/UC... 相对路径补成 https 绝对地址。
func normalizeYouTubeURL(raw string) string {
	switch {
	case strings.HasPrefix(raw, "//"):
		return "https:" + raw
	case strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://"):
		return raw
	case strings.HasPrefix(raw, "/"):
		return "https://www.youtube.com" + raw
	default:
		return "https://www.youtube.com/" + raw
	}
}

// ---- videoId 解析 / 排序归一 ----

var videoIDPatterns = []*regexp.Regexp{
	regexp.MustCompile(`[?&]v=([A-Za-z0-9_-]{11})`),
	regexp.MustCompile(`youtu\.be/([A-Za-z0-9_-]{11})`),
	regexp.MustCompile(`/shorts/([A-Za-z0-9_-]{11})`),
	regexp.MustCompile(`/embed/([A-Za-z0-9_-]{11})`),
	regexp.MustCompile(`/live/([A-Za-z0-9_-]{11})`),
}

// parseVideoID 从条目 URL 解析 11 位 videoId；解析不到返回 unsupported 错误。
func parseVideoID(rawURL string) (string, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return "", plugin.NewCommentError(plugin.CommentErrorUnsupported, "条目 URL 为空，无法解析 YouTube 视频 ID", false)
	}
	for _, re := range videoIDPatterns {
		if m := re.FindStringSubmatch(rawURL); m != nil {
			return m[1], nil
		}
	}
	return "", plugin.NewCommentError(plugin.CommentErrorUnsupported, "该条目不是 YouTube 视频链接，无法加载评论", false)
}

// normalizeSort 排序归一：空 / 非法回落 hot。
func normalizeSort(sort string) string {
	switch strings.ToLower(strings.TrimSpace(sort)) {
	case plugin.CommentSortNew:
		return plugin.CommentSortNew
	default:
		return plugin.CommentSortHot
	}
}

func orDefault(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

// likeCountFromText 点赞文案若可解析整数则回填 LikeCount。
func likeCountFromText(text string) int {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0
	}
	num := regexp.MustCompile(`^[\d,]+`).FindString(strings.ReplaceAll(text, ",", ""))
	if num == "" {
		return 0
	}
	n, _ := strconv.Atoi(num)
	return n
}
