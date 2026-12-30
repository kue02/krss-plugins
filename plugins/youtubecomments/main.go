// youtubecomments: 外部插件——YouTube 评论数据源（宿主内置评论区渲染，comments.provider）。
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/youtubecomments/internal/youtubecomments"
	"github.com/kue02/krss/sdk"
)

func main() {
	if err := sdk.Serve(context.Background(), youtubecomments.NewPlugin(sdk.NewHost())); err != nil {
		log.Fatalf("youtubecomments: %v", err)
	}
}
