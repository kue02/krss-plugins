package youtubecomments

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/kue02/krss/sdk/plugin"
)

// envAPIBase 仅本地预览 / 测试钩子：非空时绕过宿主代抓，直连该 base（替换
// https://www.youtube.com 前缀）。默认不设置，正常运行一律走 host.Net。
const envAPIBase = "KRSS_YOUTUBECOMMENTS_API_BASE"

const directRequestTimeout = 20 * time.Second

// innertubeHeaders 与旧版 app.js 的 Innertube 请求头保持一致。
func innertubeHeaders() map[string]string {
	return map[string]string{
		"Content-Type":    "application/json",
		"User-Agent":      "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36",
		"Origin":          "https://www.youtube.com",
		"Referer":         "https://www.youtube.com/",
		"Accept-Language": "zh-CN,zh;q=0.9,en;q=0.6",
	}
}

// clientContext InnerTube WEB client 上下文（hl/gl 按 app.js 取值）。
func clientContext() map[string]any {
	return map[string]any{
		"client": map[string]any{
			"clientName":    clientName,
			"clientVersion": clientVer,
			"hl":            "zh-CN",
			"gl":            "US",
		},
	}
}

// innertubeClient 封装一次 next 接口调用：默认走宿主代抓，env 变量覆盖时直连。
type innertubeClient struct {
	host Host
	http *http.Client
}

func newInnertubeClient(host Host) *innertubeClient {
	return &innertubeClient{host: host, http: &http.Client{Timeout: directRequestTimeout}}
}

// post 发一次 POST next，返回解析后的 JSON 对象。
func (c *innertubeClient) post(ctx context.Context, payload map[string]any, feedID int64) (map[string]any, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, plugin.NewCommentError(plugin.CommentErrorUnknown, fmt.Sprintf("构造请求失败：%v", err), false)
	}

	base := strings.TrimSpace(os.Getenv(envAPIBase))
	if base != "" {
		return c.postDirect(ctx, strings.TrimRight(base, "/"), body)
	}

	if c.host == nil {
		return nil, plugin.NewCommentError(plugin.CommentErrorNetwork, "宿主通道不可用：未注入宿主网络客户端", false)
	}
	resp, err := c.host.Net(ctx, plugin.NetRequest{
		URL:     innertubeURL,
		Method:  http.MethodPost,
		Headers: innertubeHeaders(),
		Body:    string(body),
		FeedID:  feedID,
	})
	if err != nil {
		return nil, plugin.NewCommentError(plugin.CommentErrorNetwork, fmt.Sprintf("网络请求失败：%v", err), true)
	}
	if resp.Status < 200 || resp.Status >= 300 {
		return nil, plugin.NewCommentError(plugin.CommentErrorNetwork, fmt.Sprintf("YouTube 接口返回 HTTP %d", resp.Status), true)
	}
	return decodeBody(resp.Body)
}

// postDirect env 钩子：直连调试 base（仅本地预览 / 测试用，不经宿主白名单）。
func (c *innertubeClient) postDirect(ctx context.Context, base string, body []byte) (map[string]any, error) {
	endpoint := strings.Replace(innertubeURL, "https://www.youtube.com", base, 1)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, plugin.NewCommentError(plugin.CommentErrorUnknown, fmt.Sprintf("构造请求失败：%v", err), false)
	}
	for k, v := range innertubeHeaders() {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, plugin.NewCommentError(plugin.CommentErrorNetwork, fmt.Sprintf("直连请求失败：%v", err), true)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, plugin.NewCommentError(plugin.CommentErrorNetwork, fmt.Sprintf("YouTube 接口返回 HTTP %d", resp.StatusCode), true)
	}
	return decodeBody(string(raw))
}

func decodeBody(body string) (map[string]any, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return nil, plugin.NewCommentError(plugin.CommentErrorUnknown, "YouTube 返回空响应", false)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		return nil, plugin.NewCommentError(plugin.CommentErrorUnknown, fmt.Sprintf("解析 YouTube 响应失败：%v", err), false)
	}
	return out, nil
}

// feedIDFromTarget 把 Target.FeedID（字符串）解析成订阅 id；失败回落 0。
func feedIDFromTarget(feedID string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(feedID), 10, 64)
	return n
}

// asCommentError 把任意 error 归一成 *CommentError（已是原样，否则 unknown）。
func asCommentError(err error) *plugin.CommentError {
	var ce *plugin.CommentError
	if errors.As(err, &ce) {
		return ce
	}
	return plugin.NewCommentError(plugin.CommentErrorUnknown, err.Error(), false)
}
