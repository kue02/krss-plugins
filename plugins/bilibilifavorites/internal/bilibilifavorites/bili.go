// Package bilibilifavorites B 站收藏插件。
//
// 移植自宿主旧内置 B 站收藏适配器，适配新收藏来源契约：自建 / 收藏的收藏夹 / 合集
// 范围分页、公开 UP 主收藏夹、取消收藏；出网经宿主代抓（Host.Net）。
package bilibilifavorites

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kue02/krss/sdk/plugin"
)

const (
	apiBase        = "https://api.bilibili.com"
	credentialSite = "bilibili"
	// pageSize 收藏夹单页条数（与网页端 ps=20 对齐）。
	pageSize = 20
	// pagesPerCap 单个收藏夹单轮安全上限（25 页 ≈ 500 条）。
	pagesPerCap = 25
	userAgent   = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"
)

// biliEnvelope B 站接口统一响应包。
type biliEnvelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

// biliFolder 自建收藏夹（/x/v3/fav/folder/created/list-all）。
type biliFolder struct {
	ID         int64  `json:"id"`
	Title      string `json:"title"`
	MediaCount int    `json:"media_count"`
}

// biliCollected 收藏的收藏夹 / 订阅的合集（/x/v3/fav/folder/collected/list）。
type biliCollected struct {
	ID         int64  `json:"id"`
	SeasonID   int64  `json:"season_id"`
	SeriesID   int64  `json:"series_id"`
	Type       int    `json:"type"`
	Title      string `json:"title"`
	Cover      string `json:"cover"`
	MediaCount int    `json:"media_count"`
	Mid        int64  `json:"mid"`
	Upper      struct {
		Mid  int64  `json:"mid"`
		Name string `json:"name"`
	} `json:"upper"`
}

// biliMedia 收藏夹里的单条媒体（视频 / 合集条目）。
type biliMedia struct {
	ID       int64  `json:"id"`
	Bvid     string `json:"bvid"`
	Title    string `json:"title"`
	Cover    string `json:"cover"`
	Intro    string `json:"intro"`
	Page     int    `json:"page"`
	Duration int    `json:"duration"`
	Upper    struct {
		Mid  int64  `json:"mid"`
		Name string `json:"name"`
	} `json:"upper"`
	Ctime   int64 `json:"ctime"`
	Pubtime int64 `json:"pubtime"`
	FavTime int64 `json:"fav_time"`
	Type    int   `json:"type"`
}

// biliResourceMeta 入库 source_meta，取消收藏 / 定位用。
type biliResourceMeta struct {
	FolderID    int64  `json:"folderId"`
	FolderTitle string `json:"folderTitle"`
	Aid         int64  `json:"aid"`
	Type        int    `json:"type"`
	Bvid        string `json:"bvid"`
	SeasonID    int64  `json:"seasonId,omitempty"`
	SeasonTitle string `json:"seasonTitle,omitempty"`
	Kind        string `json:"kind,omitempty"`
}

// bilibiliStatusError 按 HTTP 传输层状态码归一化错误（口径对齐旧宿主
// favorite_bilibili_progressive.go 的 bilibiliRiskError）：412/403 风控、401 未登录、429 限流。
func bilibiliStatusError(status int) *plugin.FavoriteError {
	switch status {
	case http.StatusPreconditionFailed, http.StatusForbidden:
		return plugin.NewFavoriteError(plugin.FavoriteErrorRiskControl,
			fmt.Sprintf("B 站接口返回 HTTP %d，已放慢拉取节奏，请稍后再试", status), 0)
	case http.StatusUnauthorized:
		return plugin.NewFavoriteError(plugin.FavoriteErrorLoginRequired, "B 站 Cookie 未登录或已过期", 0)
	case http.StatusTooManyRequests:
		return plugin.NewFavoriteError(plugin.FavoriteErrorRateLimited, "B 站请求被限流，请稍后再试", 0)
	default:
		return nil
	}
}

// biliError 按 B 站 code 归一化错误。
func biliError(code int, message string) *plugin.FavoriteError {
	switch code {
	case -101, -111:
		return plugin.NewFavoriteError(plugin.FavoriteErrorLoginRequired, "B 站 Cookie 未登录或已过期", 0)
	case -799, 12051, 12052:
		return plugin.NewFavoriteError(plugin.FavoriteErrorRiskControl, "B 站风控拦截，请稍后再试", 0)
	case 404:
		return plugin.NewFavoriteError(plugin.FavoriteErrorNotFound, message, 0)
	default:
		if code != 0 {
			return plugin.NewFavoriteError(plugin.FavoriteErrorOther,
				fmt.Sprintf("B 站接口返回 %d: %s", code, message), 0)
		}
		return nil
	}
}

// extractCookie 从 Cookie 串取键值（不剥引号）。
func extractCookie(cookie, name string) string {
	lower := strings.ToLower(name)
	for _, part := range strings.Split(cookie, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		eq := strings.Index(part, "=")
		if eq < 0 {
			continue
		}
		if strings.ToLower(strings.TrimSpace(part[:eq])) == lower {
			return strings.TrimSpace(part[eq+1:])
		}
	}
	return ""
}

// normalizeCookie 清理 Cookie 串。
func normalizeCookie(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.ReplaceAll(s, "\r", ";")
	s = strings.ReplaceAll(s, "\n", ";")
	return strings.Trim(s, " ;")
}

// ---------------------------------------------------------------------------
// WBI 签名（mixinKey + w_rid）
// ---------------------------------------------------------------------------

var mixinKeyEncTab = []int{
	46, 47, 18, 2, 53, 8, 23, 32, 15, 50, 10, 31, 58, 3, 45, 35,
	27, 43, 5, 49, 33, 9, 42, 19, 29, 28, 14, 39, 12, 38, 41, 13,
	37, 48, 7, 16, 24, 55, 40, 61, 26, 17, 0, 1, 60, 51, 30, 4,
	22, 25, 54, 21, 56, 59, 6, 63, 57, 62, 11, 36, 20, 34, 44, 52,
}

// mixinKey 由 nav 下发的两张 wbi_img 文件名派生。
func mixinKey(imgURL, subURL string) string {
	imgKey := strings.TrimSuffix(path.Base(imgURL), ".png")
	subKey := strings.TrimSuffix(path.Base(subURL), ".png")
	raw := imgKey + subKey
	var b strings.Builder
	for i := 0; i < 32 && i < len(mixinKeyEncTab); i++ {
		idx := mixinKeyEncTab[i]
		if idx < len(raw) {
			b.WriteByte(raw[idx])
		}
	}
	return b.String()
}

func sanitizeWBIParam(v string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '!', '\'', '(', ')', '*':
			return -1
		}
		return r
	}, v)
}

// signQuery 给查询参数补 wts 与 w_rid（WBI 签名）。
func signQuery(params map[string]string, key string) string {
	params["wts"] = strconv.FormatInt(time.Now().Unix(), 10)
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		v := sanitizeWBIParam(params[k])
		parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(v))
	}
	query := strings.Join(parts, "&")
	sum := md5.Sum([]byte(query + key))
	return query + "&w_rid=" + hex.EncodeToString(sum[:])
}

// videoURL 拼视频链接（优先 bvid）。
func videoURL(bvid string, aid int64) string {
	if bvid = strings.TrimSpace(bvid); bvid != "" {
		return "https://www.bilibili.com/video/" + bvid
	}
	if aid > 0 {
		return fmt.Sprintf("https://www.bilibili.com/video/av%d", aid)
	}
	return ""
}

// normalizeCover 补全封面协议头。
func normalizeCover(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "http://") {
		return "https://" + strings.TrimPrefix(raw, "http://")
	}
	if !strings.HasPrefix(raw, "https://") {
		return "https:" + raw
	}
	return raw
}

// mediaToItem 把单条媒体映射为 FavoriteItem。
func mediaToItem(folderID int64, folderTitle, kind string, media biliMedia) plugin.FavoriteItem {
	mediaType := media.Type
	if mediaType == 0 {
		mediaType = 2
	}
	authorURL := ""
	if media.Upper.Mid > 0 {
		authorURL = fmt.Sprintf("https://space.bilibili.com/%d", media.Upper.Mid)
	}
	published := media.Pubtime
	if published <= 0 {
		published = media.Ctime
	}
	meta, _ := json.Marshal(biliResourceMeta{
		FolderID:    folderID,
		FolderTitle: folderTitle,
		Aid:         media.ID,
		Type:        mediaType,
		Bvid:        media.Bvid,
		Kind:        kind,
	})
	item := plugin.FavoriteItem{
		ID:        fmt.Sprintf("%d:%d:%d", folderID, mediaType, media.ID),
		Title:     strings.TrimSpace(media.Title),
		URL:       videoURL(media.Bvid, media.ID),
		Author:    strings.TrimSpace(media.Upper.Name),
		AuthorURL: authorURL,
		ImageURL:  normalizeCover(media.Cover),
		Summary:   strings.TrimSpace(media.Intro),
		FeedTitle: folderTitle,
		Meta:      string(meta),
	}
	if published > 0 {
		item.PublishedAt = time.Unix(published, 0).UTC().Format("2006-01-02T15:04:05Z")
	}
	if media.FavTime > 0 {
		item.SavedAt = time.Unix(media.FavTime, 0).UTC().Format("2006-01-02T15:04:05Z")
	}
	return item
}
