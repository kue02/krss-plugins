// youdao-translate: 官方外部插件——免密钥有道翻译通道（translate.text）。
// 出网一律走宿主 Net 代抓；插件进程不直连公网。
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/youdao-translate/internal/youdao"
	"github.com/kue02/krss/sdk"
)

func main() {
	if err := sdk.Serve(context.Background(), youdao.New(sdk.NewHost())); err != nil {
		log.Fatalf("youdao-translate: %v", err)
	}
}
