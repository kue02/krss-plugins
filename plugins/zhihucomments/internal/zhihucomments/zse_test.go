package zhihucomments

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestZSE96KnownVector 与宿主 favorite_service_test.go 的固定向量对齐：
// pathname=/api/v4/me、d_c0 为空时签名必须逐字节一致（算法与旧 app.js / 宿主 zhihu_zse.go 同一套）。
func TestZSE96KnownVector(t *testing.T) {
	got := zhihuCreateZSE96("https://www.zhihu.com/api/v4/me", "")
	require.Equal(t, "2.0_JiqOBSvfUuTt28VKHDHpMzuS8bXtWHl6KbmGWzgWMXU8YrBDtzqqlG30fvtuMYVa", got)
}

func TestZSE96Deterministic(t *testing.T) {
	u := "https://www.zhihu.com/api/v4/comment_v5/articles/123/root_comment?order_by=score"
	a := zhihuCreateZSE96(u, "dc0abc")
	b := zhihuCreateZSE96(u, "dc0abc")
	require.Equal(t, a, b)
}

func TestZSE96SignChangesWithURLAndDc0(t *testing.T) {
	u1 := "https://www.zhihu.com/api/v4/comment_v5/articles/123/root_comment?order_by=score"
	u2 := "https://www.zhihu.com/api/v4/comment_v5/articles/456/root_comment?order_by=score"
	require.NotEqual(t, zhihuCreateZSE96(u1, "dc0abc"), zhihuCreateZSE96(u2, "dc0abc"))
	require.NotEqual(t, zhihuCreateZSE96(u1, "dc0abc"), zhihuCreateZSE96(u1, "other"))
}

// 签名不含 host：同一路径不同域名前缀应得到同一签名。
func TestZSE96PathnameIgnoresHost(t *testing.T) {
	a := zhihuCreateZSE96("https://www.zhihu.com/api/v4/me", "d")
	b := zhihuCreateZSE96("https://zhihu.com/api/v4/me", "d")
	require.Equal(t, a, b)
}

func TestZSEPathname(t *testing.T) {
	require.Equal(t, "/api/v4/me", zhihuZSEPathname("https://www.zhihu.com/api/v4/me"))
	require.Equal(t, "/api/v4/x?cursor=abc", zhihuZSEPathname("https://www.zhihu.com/api/v4/x?cursor=abc"))
}
