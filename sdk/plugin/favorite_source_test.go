package plugin

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidFavoriteErrorCode(t *testing.T) {
	for _, code := range FavoriteErrorCodes {
		require.True(t, ValidFavoriteErrorCode(code), "收藏错误码 %q 应合法", code)
	}
	require.False(t, ValidFavoriteErrorCode(""))
	// 动作四码不属于收藏错误码名单，不能冒充收藏合法码。
	require.False(t, ValidFavoriteErrorCode("auth_expired"))
	require.False(t, ValidFavoriteErrorCode("upstream_error"))
	require.False(t, ValidFavoriteErrorCode("evil-code"))
}

func TestNewFavoriteErrorNormalizesCode(t *testing.T) {
	require.Equal(t, FavoriteErrorRateLimited, NewFavoriteError(" rate_limited ", "限流", 30).Code)
	require.Equal(t, FavoriteErrorOther, NewFavoriteError("", "空码", 0).Code)
	// 动作四码不属于收藏错误码名单，构造时同样归一为 other，不冒充合法码。
	require.Equal(t, FavoriteErrorOther, NewFavoriteError("auth_expired", "动作码", 0).Code)
	require.Equal(t, FavoriteErrorOther, NewFavoriteError("evil-code", "未知码", 0).Code)
}
