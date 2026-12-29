// zhihucomments: official external plugin — 知乎评论数据源（comments.provider）。
// 宿主内置评论区负责渲染；插件只拉取知乎顶层评论 / 楼中楼回复，出网经宿主 krss.net 代抓。
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/zhihucomments/internal/zhihucomments"
	"github.com/kue02/krss/sdk"
)

func main() {
	if err := sdk.Serve(context.Background(), zhihucomments.New(sdk.NewHost())); err != nil {
		log.Fatalf("zhihucomments: %v", err)
	}
}
