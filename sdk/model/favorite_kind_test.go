package model_test

import (
	"testing"

	"github.com/kue02/krss/sdk/model"

	"github.com/stretchr/testify/require"
)

func TestClassifyFavoriteKind_ViewTypes(t *testing.T) {
	cases := []struct {
		name   string
		source string
		url    string
		want   string
	}{
		{name: "视频", source: "bilibili", url: "https://www.bilibili.com/video/BV1xx411c7mD", want: model.FavoriteKindVideo},
		{name: "文章", source: "zhihu", url: "https://zhuanlan.zhihu.com/p/123456", want: model.FavoriteKindArticle},
		{name: "图片直链", source: "x", url: "https://example.com/photo/cover.webp", want: model.FavoriteKindPicture},
		{name: "图片站", source: "x", url: "https://www.pinterest.com/pin/123456/", want: model.FavoriteKindPicture},
		{name: "播客站点", source: "x", url: "https://www.xiaoyuzhoufm.com/episode/123", want: model.FavoriteKindPodcast},
		{name: "旧音乐站点并入播客", source: "x", url: "https://music.163.com/song?id=123", want: model.FavoriteKindPodcast},
		{name: "X 帖子归社交", source: "x", url: "https://x.com/alice/status/123456", want: model.FavoriteKindSocial},
		{name: "未知链接兜底", source: "x", url: "https://example.com/unknown", want: model.FavoriteKindOther},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, model.ClassifyFavoriteKind(tc.source, tc.url, "", ""))
		})
	}
}

func TestIsValidFavoriteKind_RejectsRemovedMusic(t *testing.T) {
	require.False(t, model.IsValidFavoriteKind("music"))
	for _, kind := range []string{
		model.FavoriteKindVideo, model.FavoriteKindArticle, model.FavoriteKindPicture,
		model.FavoriteKindPodcast, model.FavoriteKindNotification, model.FavoriteKindSocial,
		model.FavoriteKindOther,
	} {
		require.True(t, model.IsValidFavoriteKind(kind), kind)
	}
}
