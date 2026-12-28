// deepl：官方外部插件——DeepL 翻译通道（translate.text 能力 + settings）。
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/deepl/internal/deepl"
	"github.com/kue02/krss/sdk"
	"github.com/kue02/krss/sdk/plugin"
)

// withSettings 注入插件设置存储（外部插件进程内由 SDK 管 settings.json）。
type withSettings struct{ deepl.Plugin }

func (withSettings) ConfigureSettings(s plugin.SettingsStore) {
	deepl.Configure(nil, s)
}

func main() {
	if err := sdk.Serve(context.Background(), withSettings{}); err != nil {
		log.Fatalf("deepl: %v", err)
	}
}
