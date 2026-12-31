// zhihufavorites: 官方外部插件 —— 知乎收藏来源。
// 出网经宿主 krss.net 代抓；插件只拉取 / 取消收藏，界面由宿主收藏视图渲染。
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/zhihufavorites/internal/zhihufavorites"
	"github.com/kue02/krss/sdk"
)

func main() {
	if err := sdk.Serve(context.Background(), zhihufavorites.New(sdk.NewHost())); err != nil {
		log.Fatalf("zhihufavorites: %v", err)
	}
}
