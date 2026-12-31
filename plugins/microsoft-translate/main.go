// microsoft-translate: 官方外部插件——免密钥微软翻译通道（translate.text）。
// 出网一律走宿主 Net 代抓；插件进程不直连公网。
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/microsoft-translate/internal/microsoft"
	"github.com/kue02/krss/sdk"
)

func main() {
	if err := sdk.Serve(context.Background(), microsoft.New(sdk.NewHost())); err != nil {
		log.Fatalf("microsoft-translate: %v", err)
	}
}
