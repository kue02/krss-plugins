// paper-screen 官方外部插件：纸感屏幕（Papiro Screen 面板语义 + 宿主 screen.write 整页效果）。
package main

import (
	"context"
	_ "embed"
	"log"

	"github.com/kue02/krss-plugins/plugins/paper-screen/internal/paperscreen"
	"github.com/kue02/krss/sdk"
)

//go:embed plugin.json
var manifestJSON []byte

func main() {
	if err := sdk.Serve(context.Background(), paperscreen.New(manifestJSON)); err != nil {
		log.Fatalf("paper-screen: %v", err)
	}
}
