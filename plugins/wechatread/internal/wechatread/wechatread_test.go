package wechatread

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

const minimalWeChatPage = `<!DOCTYPE html><html><head><title>标题</title></head><body>
<div class="rich_media_wrp">
  <h1 id="activity-name">文章标题</h1>
  <div id="js_content" style="visibility: hidden; opacity: 0;">
    <p>正文第一段</p>
    <img class="rich_pages" data-src="https://mmbiz.qpic.cn/mmbiz_png/abc/640?wx_fmt=png">
    <section style="visibility:hidden;opacity:0"><span>第二段</span></section>
    <script>alert('x')</script>
    <style>.a{color:red}</style>
  </div>
</div>
</body></html>`

func TestExtract_WeChatContent(t *testing.T) {
	got, err := Extract([]byte(minimalWeChatPage))
	require.NoError(t, err)

	require.Contains(t, got, "正文第一段")
	require.Contains(t, got, "第二段")
	// data-src 必须补成 src
	require.Contains(t, got, `src="https://mmbiz.qpic.cn/mmbiz_png/abc/640?wx_fmt=png"`)
	// 脚本/样式整段丢弃
	require.NotContains(t, got, "alert('x')")
	require.NotContains(t, got, "color:red")
	// 隐藏声明必须被去掉（否则前端仍看不见）
	require.NotContains(t, got, "visibility")
	require.NotContains(t, got, "opacity")
}

func TestExtract_NoContentContainer(t *testing.T) {
	got, err := Extract([]byte(`<html><body><div id="js_error">环境异常，请稍后重试</div></body></html>`))
	require.NoError(t, err)
	require.Empty(t, got, "找不到 js_content 应交回通用 readability")
}

func TestMatchReadability(t *testing.T) {
	p := Plugin{}
	for raw, want := range map[string]bool{
		"https://mp.weixin.qq.com/s?__biz=abc": true,
		"https://weixin.qq.com/something":      true,
		"https://example.com/post/1":           false,
	} {
		u, err := url.Parse(raw)
		require.NoError(t, err)
		require.Equal(t, want, p.MatchReadability(u), raw)
	}
}

func TestRenderOriginalSite_WrapsDocument(t *testing.T) {
	p := Plugin{}
	u, err := url.Parse("https://mp.weixin.qq.com/s?__biz=abc")
	require.NoError(t, err)

	got, err := p.RenderOriginalSite(t.Context(), u, []byte(minimalWeChatPage))
	require.NoError(t, err)
	require.Contains(t, got, "<!DOCTYPE html>")
	require.Contains(t, got, "正文第一段")
	require.Contains(t, got, "<base target=\"_blank\">")
	require.Contains(t, got, "/api/proxy/image/")
	require.NotContains(t, got, `src="https://mmbiz.qpic.cn`)
	require.NotContains(t, got, "alert('x')")
}

func TestMatchOriginalSite(t *testing.T) {
	p := Plugin{}
	u, _ := url.Parse("https://mp.weixin.qq.com/s?__biz=abc")
	other, _ := url.Parse("https://example.com/post")
	require.True(t, p.MatchOriginalSite(u))
	require.False(t, p.MatchOriginalSite(other))
}
