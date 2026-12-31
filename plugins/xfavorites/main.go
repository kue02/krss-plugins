// xfavorites: 官方外部插件 —— X（Twitter）书签收藏来源。
// 出网经宿主 krss.net 代抓；插件只拉取 / 取消书签，界面由宿主收藏视图渲染。
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/xfavorites/internal/xfavorites"
	"github.com/kue02/krss/sdk"
)

func main() {
	if err := sdk.Serve(context.Background(), xfavorites.New(sdk.NewHost())); err != nil {
		log.Fatalf("xfavorites: %v", err)
	}
}
