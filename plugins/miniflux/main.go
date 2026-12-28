// miniflux：官方外部插件——Miniflux 同步源（订阅/条目只读拉取 + 已读/星标状态回写）。
//
// 它是 plugins/miniflux 的薄入口：真正的逻辑在 internal/miniflux 包，
// main 只负责把插件交付给 sdk.Serve，并把设置存储注入回包内。
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/miniflux/internal/miniflux"
	"github.com/kue02/krss/sdk"
	"github.com/kue02/krss/sdk/plugin"
)

// withSettings 让 sdk.Serve 把基于插件目录 settings.json 的设置存储注入进 miniflux 包。
type withSettings struct{ *miniflux.Plugin }

func (withSettings) ConfigureSettings(s plugin.SettingsStore) {
	miniflux.Configure(sdk.NewHost(), s, sdk.NewData())
}

func main() {
	pluginInstance := miniflux.New(nil, nil)
	if err := sdk.Serve(context.Background(), withSettings{Plugin: pluginInstance}); err != nil {
		log.Fatalf("miniflux: %v", err)
	}
}
