// google-translate: 官方外部插件——免密钥 Google 翻译通道（translate.text）。
// 出网一律走宿主 Net 代抓；插件进程不直连公网。
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/google-translate/internal/google"
	"github.com/kue02/krss/sdk"
)

func main() {
	if err := sdk.Serve(context.Background(), google.New(sdk.NewHost())); err != nil {
		log.Fatalf("google-translate: %v", err)
	}
}
