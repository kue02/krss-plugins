package model

import (
	"net/url"
	"strings"
)

// IsValidFavoriteKind 是否是已知的收藏内容形态。
func IsValidFavoriteKind(kind string) bool {
	switch kind {
	case FavoriteKindVideo, FavoriteKindArticle, FavoriteKindPicture,
		FavoriteKindPodcast, FavoriteKindNotification, FavoriteKindSocial, FavoriteKindOther:
		return true
	default:
		return false
	}
}

// ClassifyFavoriteKind 按来源 + 链接自动判断一条收藏的内容形态。
//
// 原则：有把握才判具体形态，拿不准落 other，让用户手动标注；
// 一旦手动标注（favorites.kind_source = manual），同步不会覆盖。
func ClassifyFavoriteKind(source, rawURL, title, summary string) string {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return FavoriteKindOther
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return FavoriteKindOther
	}
	host := strings.ToLower(strings.TrimPrefix(u.Hostname(), "www."))
	path := strings.ToLower(u.Path)

	// ---- 视频 ----
	switch {
	case host == "b23.tv" || host == "bili2233.cn":
		return FavoriteKindVideo
	case host == "bilibili.com" || strings.HasSuffix(host, ".bilibili.com"):
		if strings.HasPrefix(path, "/video/") || strings.HasPrefix(path, "/bangumi/play/") {
			return FavoriteKindVideo
		}
	case host == "youtu.be" || host == "youtube.com" || strings.HasSuffix(host, ".youtube.com"):
		if host == "youtu.be" || strings.HasPrefix(path, "/watch") || strings.HasPrefix(path, "/shorts/") || strings.Contains(path, "/embed/") {
			return FavoriteKindVideo
		}
	case host == "douyin.com" || strings.HasSuffix(host, ".douyin.com") || host == "iesdouyin.com":
		if strings.Contains(path, "/video/") || strings.Contains(path, "/share/video/") {
			return FavoriteKindVideo
		}
	case host == "tiktok.com" || strings.HasSuffix(host, ".tiktok.com"):
		if strings.Contains(path, "/video/") {
			return FavoriteKindVideo
		}
	case host == "vimeo.com" || strings.HasSuffix(host, ".vimeo.com"):
		return FavoriteKindVideo
	case host == "zhihu.com" || strings.HasSuffix(host, ".zhihu.com"):
		if strings.HasPrefix(path, "/zvideo/") {
			return FavoriteKindVideo
		}
	}

	// ---- 播客（原「音乐」形态并入播客） ----
	switch {
	case host == "bilibili.com" || strings.HasSuffix(host, ".bilibili.com"):
		if strings.HasPrefix(path, "/audio/") {
			return FavoriteKindPodcast
		}
	case host == "music.163.com" || host == "y.qq.com" || host == "spotify.com" ||
		strings.HasSuffix(host, ".spotify.com") || host == "soundcloud.com" ||
		strings.HasSuffix(host, ".soundcloud.com") || host == "music.apple.com" ||
		host == "podcasts.apple.com" || host == "xiaoyuzhoufm.com" ||
		host == "kuwo.cn" || host == "kugou.com":
		return FavoriteKindPodcast
	}

	// ---- 图片 ----
	if isFavoriteImageURL(host, path) {
		return FavoriteKindPicture
	}

	// ---- 社交媒体 ----
	switch {
	case host == "x.com" || host == "twitter.com" || host == "mobile.twitter.com" ||
		host == "m.weibo.cn" || host == "weibo.com" || strings.HasSuffix(host, ".weibo.com") ||
		host == "okjike.com" || strings.HasSuffix(host, ".okjike.com"):
		if path != "" && path != "/" {
			return FavoriteKindSocial
		}
	}

	// ---- 文章 ----
	switch {
	case host == "zhihu.com" || strings.HasSuffix(host, ".zhihu.com"):
		if strings.HasPrefix(path, "/question/") || strings.HasPrefix(path, "/p/") ||
			strings.HasPrefix(path, "/column/") || strings.HasPrefix(path, "/pin/") {
			return FavoriteKindArticle
		}
		if host == "zhuanlan.zhihu.com" {
			return FavoriteKindArticle
		}
	case host == "bilibili.com" || strings.HasSuffix(host, ".bilibili.com"):
		if strings.HasPrefix(path, "/read/") || strings.HasPrefix(path, "/opus/") {
			return FavoriteKindArticle
		}
	case host == "mp.weixin.qq.com":
		return FavoriteKindArticle
	case host == "medium.com" || strings.HasSuffix(host, ".medium.com") ||
		host == "substack.com" || strings.HasSuffix(host, ".substack.com"):
		return FavoriteKindArticle
	}

	// 通用网页：路径像文章页才判文章（/article、/post、/blog、/news、.html 等），否则留 other。
	if source == "zhihu" {
		// 知乎收藏夹里剩下的多是回答/文章/想法，路径没命中时按文章算更贴近实际。
		return FavoriteKindArticle
	}
	if looksLikeArticlePath(path) {
		return FavoriteKindArticle
	}
	return FavoriteKindOther
}

func isFavoriteImageURL(host, path string) bool {
	switch strings.ToLower(pathExt(path)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".avif", ".bmp", ".svg":
		return true
	}
	switch {
	case host == "unsplash.com" || host == "images.unsplash.com",
		host == "pinterest.com" || strings.HasSuffix(host, ".pinterest.com") || strings.HasSuffix(host, ".pinimg.com"),
		host == "pixiv.net" || strings.HasSuffix(host, ".pixiv.net") || host == "i.pximg.net",
		host == "huaban.com" || strings.HasSuffix(host, ".huaban.com") || host == "imgur.com" || strings.HasSuffix(host, ".imgur.com"):
		return strings.Contains(path, "/pin/") || strings.Contains(path, "/photos/") ||
			strings.Contains(path, "/artworks/") || strings.Contains(path, "/status/") ||
			strings.HasPrefix(path, "/i/") || path == "/" || strings.Contains(path, "/gallery/")
	}
	return false
}

func pathExt(path string) string {
	base := path
	if i := strings.LastIndex(base, "/"); i >= 0 {
		base = base[i+1:]
	}
	if i := strings.LastIndex(base, "."); i >= 0 {
		return strings.ToLower(base[i:])
	}
	return ""
}

func looksLikeArticlePath(path string) bool {
	if path == "" || path == "/" {
		return false
	}
	if strings.HasSuffix(path, ".html") || strings.HasSuffix(path, ".htm") {
		return true
	}
	for _, seg := range []string{"/article/", "/articles/", "/post/", "/posts/", "/blog/", "/news/", "/p/", "/a/"} {
		if strings.Contains(path, seg) {
			return true
		}
	}
	return false
}
