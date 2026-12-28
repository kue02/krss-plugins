// share-links: 官方外部插件「只读分享链接」。
//
// 把视图、文件夹、智能文件夹或订阅组合生成匿名只读网页 / JSON / Atom 链接；
// 匿名公开路由由宿主按 manifest 的 publicRoutes(/share) 转发，数据存插件自己的 KV 存储。
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/share-links/internal/sharelinks"
	"github.com/kue02/krss/sdk"
)

func main() {
	if err := sdk.Serve(context.Background(), sharelinks.New(sdk.NewHost(), sdk.NewData())); err != nil {
		log.Fatalf("share-links: %v", err)
	}
}
