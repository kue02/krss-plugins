// rsshub：官方外部插件——RSSHub 实例适配（抓取失败归类 + 实例设置）。
//
// 它是 plugins/rsshub 的「薄入口」：真正的逻辑在 rsshub 包（与本体内置轨同源），
// main 只负责把插件交付给 sdk.Serve，并把设置存储注入回包内。
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/rsshub/internal/rsshub"
	"github.com/kue02/krss/sdk"
	"github.com/kue02/krss/sdk/plugin"
)

// withSettings 让 sdk.Serve 把基于插件目录 settings.json 的设置存储注入进 rsshub 包，
// 使 classifier 在运行时也能读到 plugin.rsshub.base_url / access_key。
type withSettings struct{ rsshub.Plugin }

func (withSettings) ConfigureSettings(s plugin.SettingsStore) { rsshub.Configure(s) }

func main() {
	if err := sdk.Serve(context.Background(), withSettings{}); err != nil {
		log.Fatalf("rsshub: %v", err)
	}
}
