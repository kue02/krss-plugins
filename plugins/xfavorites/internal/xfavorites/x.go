// Package xfavorites X（Twitter）书签收藏插件。
//
// 移植自宿主旧内置 X 书签适配器 favorite_x.go，适配新收藏来源契约：
// PullFavorites 单页游标分页、RemoveFavorite 取消书签、结构化 FavoriteError。
// 出网一律走宿主代抓（Host.Net），插件不直连。
package xfavorites

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"html"
	"regexp"
	"strings"
	"time"

	"github.com/kue02/krss/sdk/plugin"
)

const (
	// xWebBearerToken 是 X 网页端公开的 GraphQL Bearer（与 bird 等开源客户端同值）。
	xWebBearerToken = "AAAAAAAAAAAAAAAAAAAAANRILgAAAAAAnNwIzUejRCOuH5E6I8xnZz4puTs%3D1Zv7ttfk8LF81IUq16cHjhLTvJu4FA33AGWWjCpTnA"

	xBookmarksQueryID         = "RV1g3b8n_SGOHwkqKYSCFw"
	xBookmarksFallbackQueryID = "tmd4ifV8RHltzn8ymGg1aw"
	xDeleteBookmarkQueryID    = "Wlmlj2-xzyS1GN3a6cj-mQ"

	xUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"

	// bookmarkPageSize 每页书签条数（与网页端 GraphQL 变量 count 对齐）。
	bookmarkPageSize = 20
	// bookmarkPagesCap 单轮同步安全上限（25 页 ≈ 500 条）。
	bookmarkPagesCap = 25

	authMessage = "需要登录 X：请在来源卡片粘贴含 auth_token 与 ct0 的 Cookie"
)

// xBookmarksFeatures 是网页端 Bookmarks GraphQL 查询需要的 feature 开关（参考 bird 的
// buildBookmarksFeatures：timeline 默认集 + graphql_timeline_v2_bookmark_timeline）。
// X 偶尔增删 feature 时旧开关一般仍被接受；若接口开始报错，先对照网页端请求补这里。
var xBookmarksFeatures = map[string]bool{
	"rweb_video_screen_enabled":                                               true,
	"profile_label_improvements_pcf_label_in_post_enabled":                    true,
	"responsive_web_profile_redirect_enabled":                                 true,
	"rweb_tipjar_consumption_enabled":                                         true,
	"verified_phone_label_enabled":                                            false,
	"creator_subscriptions_tweet_preview_api_enabled":                         true,
	"responsive_web_graphql_timeline_navigation_enabled":                      true,
	"responsive_web_graphql_exclude_directive_enabled":                         true,
	"responsive_web_graphql_skip_user_profile_image_extensions_enabled":       false,
	"premium_content_api_read_enabled":                                        false,
	"communities_web_enable_tweet_community_results_fetch":                     true,
	"c9s_tweet_anatomy_moderator_badge_enabled":                               true,
	"responsive_web_grok_analyze_button_fetch_trends_enabled":                  false,
	"responsive_web_grok_analyze_post_followups_enabled":                        false,
	"responsive_web_grok_annotations_enabled":                                 false,
	"responsive_web_jetfuel_frame":                                            true,
	"post_ctas_fetch_enabled":                                                 true,
	"responsive_web_grok_share_attachment_enabled":                             true,
	"responsive_web_edit_tweet_api_enabled":                                  true,
	"graphql_is_translatable_rweb_tweet_is_translatable_enabled":              true,
	"view_counts_everywhere_api_enabled":                                      true,
	"longform_notetweets_consumption_enabled":                                 true,
	"responsive_web_twitter_article_tweet_consumption_enabled":               true,
	"tweet_awards_web_tipping_enabled":                                        false,
	"responsive_web_grok_show_grok_translated_post":                           false,
	"responsive_web_grok_analysis_button_from_backend":                        true,
	"creator_subscriptions_quote_tweet_preview_enabled":                       false,
	"freedom_of_speech_not_reach_fetch_enabled":                               true,
	"standardized_nudges_misinfo":                                             true,
	"tweet_with_visibility_results_prefer_gql_limited_actions_policy_enabled": true,
	"rweb_video_timestamps_enabled":                                           true,
	"longform_notetweets_rich_text_read_enabled":                              true,
	"longform_notetweets_inline_media_enabled":                                true,
	"responsive_web_grok_image_annotation_enabled":                            true,
	"responsive_web_grok_imagine_annotation_enabled":                          true,
	"responsive_web_grok_community_note_auto_translation_is_enabled":          false,
	"articles_preview_enabled":                                                true,
	"responsive_web_enhance_cards_enabled":                                    false,
	"blue_business_profile_image_shape_enabled":                               true,
	"responsive_web_text_conversations_enabled":                               false,
	"tweetypie_unmention_optimization_enabled":                               true,
	"vibe_api_enabled":                                                        true,
	"responsive_web_twitter_blue_verified_badge_is_enabled":                    true,
	"interactive_text_enabled":                                                true,
	"longform_notetweets_richtext_consumption_enabled":                        true,
	"responsive_web_media_download_video_enabled":                             false,
	"graphql_timeline_v2_bookmark_timeline":                                   true,
}

// xTransactionID 生成 x-client-transaction-id（16 字节随机 hex）。
func xTransactionID() string {
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

// xParsedTweet 解析后的一条推文。
type xParsedTweet struct {
	ID          string
	Text        string
	AuthorName  string
	ScreenName  string
	AvatarURL   string
	CoverURL    string
	PublishedAt *time.Time
}

func xMapString(m map[string]any, keys ...string) string {
	for _, key := range keys {
		if v, ok := m[key]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
	}
	return ""
}

func xMapMap(m map[string]any, key string) map[string]any {
	if v, ok := m[key]; ok {
		if mm, ok := v.(map[string]any); ok {
			return mm
		}
	}
	return nil
}

func parseXTweetResult(raw map[string]any) *xParsedTweet {
	result := raw
	if inner := xMapMap(result, "tweet"); inner != nil {
		// TweetWithVisibilityResults 包了一层 tweet
		result = inner
	}
	if xMapString(result, "__typename") == "TweetTombstone" {
		return nil
	}
	id := xMapString(result, "rest_id")
	legacy := xMapMap(result, "legacy")
	if id == "" || legacy == nil {
		return nil
	}
	text := xMapString(legacy, "full_text")
	if noteTweet := xMapMap(result, "note_tweet"); noteTweet != nil {
		if noteResult := xMapMap(noteTweet, "note_tweet_results"); noteResult != nil {
			if noteInner := xMapMap(noteResult, "result"); noteInner != nil {
				if t := xMapString(noteInner, "text"); t != "" {
					text = t
				}
			}
		}
	}
	text = html.UnescapeString(strings.TrimSpace(text))

	authorName, screenName, avatar := "", "", ""
	if core := xMapMap(result, "core"); core != nil {
		if userResults := xMapMap(core, "user_results"); userResults != nil {
			if userResult := xMapMap(userResults, "result"); userResult != nil {
				if userLegacy := xMapMap(userResult, "legacy"); userLegacy != nil {
					authorName = xMapString(userLegacy, "name")
					screenName = xMapString(userLegacy, "screen_name")
					avatar = xMapString(userLegacy, "profile_image_url_https")
				}
			}
		}
	}

	cover := ""
	if ext := xMapMap(legacy, "extended_entities"); ext != nil {
		if mediaList, ok := ext["media"].([]any); ok && len(mediaList) > 0 {
			if media, ok := mediaList[0].(map[string]any); ok {
				cover = xMapString(media, "media_url_https")
				if cover == "" {
					cover = xMapString(media, "preview_image_url")
				}
			}
		}
	}

	var publishedAt *time.Time
	if created := xMapString(legacy, "created_at"); created != "" {
		if t, err := time.Parse("Mon Jan 02 15:04:05 -0700 2006", created); err == nil {
			utc := t.UTC()
			publishedAt = &utc
		}
	}
	return &xParsedTweet{
		ID:          id,
		Text:        text,
		AuthorName:  authorName,
		ScreenName:  screenName,
		AvatarURL:   avatar,
		CoverURL:    cover,
		PublishedAt: publishedAt,
	}
}

// collectXTweets 递归翻 instructions（TimelineAddEntries / TimelineTimelineModule 等），
// 遇到 tweet_results 就解析并跳过其内部（不把转推里嵌的引用推文当书签本身）。
func collectXTweets(node any, seen map[string]bool, out *[]xParsedTweet) {
	switch v := node.(type) {
	case map[string]any:
		if tweetResults, ok := v["tweet_results"].(map[string]any); ok {
			if result, ok := tweetResults["result"].(map[string]any); ok {
				if tweet := parseXTweetResult(result); tweet != nil && !seen[tweet.ID] {
					seen[tweet.ID] = true
					*out = append(*out, *tweet)
				}
			}
			return
		}
		for _, child := range v {
			collectXTweets(child, seen, out)
		}
	case []any:
		for _, child := range v {
			collectXTweets(child, seen, out)
		}
	}
}

func findXBottomCursor(node any) string {
	switch v := node.(type) {
	case map[string]any:
		if cursorType, _ := v["cursorType"].(string); strings.EqualFold(cursorType, "Bottom") {
			if value, _ := v["value"].(string); value != "" {
				return value
			}
		}
		for _, child := range v {
			if cursor := findXBottomCursor(child); cursor != "" {
				return cursor
			}
		}
	case []any:
		for _, child := range v {
			if cursor := findXBottomCursor(child); cursor != "" {
				return cursor
			}
		}
	}
	return ""
}

func truncateRunes(text string, limit int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit])
}

func xTweetTitle(text string) string {
	compact := strings.Join(strings.Fields(text), " ")
	if compact == "" {
		return "X 书签"
	}
	return truncateRunes(compact, 100)
}

// metaTweetID 从入库时保存的 source_meta JSON 里取 tweetId。
func metaTweetID(meta string) string {
	meta = strings.TrimSpace(meta)
	if meta == "" {
		return ""
	}
	var parsed struct {
		TweetID string `json:"tweetId"`
	}
	if err := json.Unmarshal([]byte(meta), &parsed); err != nil {
		return ""
	}
	return parsed.TweetID
}

var xStatusURLPattern = regexp.MustCompile(`/status/(\d+)`)

// tweetIDFromURL 从推文链接里解析 tweet id（兜底）。
func tweetIDFromURL(rawURL string) string {
	if m := xStatusURLPattern.FindStringSubmatch(rawURL); len(m) == 2 {
		return m[1]
	}
	return ""
}

// classifyXStatus 把 HTTP 状态归一成结构化收藏错误。
func classifyXStatus(status int, message string) *plugin.FavoriteError {
	switch {
	case status == httpUnauthorized || status == httpForbidden:
		return plugin.NewFavoriteError(plugin.FavoriteErrorLoginRequired, message, 0)
	case status == httpTooManyRequests:
		return plugin.NewFavoriteError(plugin.FavoriteErrorRateLimited, "X 书签请求被限流，请稍后再试", 0)
	default:
		return plugin.NewFavoriteError(plugin.FavoriteErrorOther, message, 0)
	}
}

const (
	httpUnauthorized    = 401
	httpForbidden       = 403
	httpTooManyRequests = 429
	httpNotFound        = 404
)
