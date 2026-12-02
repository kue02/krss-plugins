// bark：官方外部插件——Bark 推送到手机（动作 + 右键菜单贡献 + 全局设置）。
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/bark/internal/bark"
	"github.com/kue02/krss/sdk"
	"github.com/kue02/krss/sdk/plugin"
)

// withSettings 注入插件设置存储（bark.Configure 的 client 传 nil = 用默认 client 兜底）。
type withSettings struct{ bark.Plugin }

func (withSettings) ConfigureSettings(s plugin.SettingsStore) { bark.Configure(nil, s) }

func main() {
	if err := sdk.Serve(context.Background(), withSettings{}); err != nil {
		log.Fatalf("bark: %v", err)
	}
}
