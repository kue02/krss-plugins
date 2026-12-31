// bilibili-translate: 官方外部插件——免密钥 B 站翻译通道（translate.text）。
// 出网一律走宿主 Net 代抓；插件进程不直连公网。
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/bilibili-translate/internal/bilibili"
	"github.com/kue02/krss/sdk"
)

func main() {
	if err := sdk.Serve(context.Background(), bilibili.New(sdk.NewHost())); err != nil {
		log.Fatalf("bilibili-translate: %v", err)
	}
}
