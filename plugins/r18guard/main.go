// r18guard: 官方外部插件——R18 保护（整卡模糊 + 右键标记）。
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/r18guard/internal/r18guard"
	"github.com/kue02/krss/sdk"
	"github.com/kue02/krss/sdk/plugin"
)

// withSettings 包装插件实例：SDK 启动时把 settings.json 存储经 SettingsReceiver 注入。
type withSettings struct{ *r18guard.Plugin }

// ConfigureSettings 满足 plugin.SettingsReceiver（转发到指针实例，保持同一对象）。
func (w withSettings) ConfigureSettings(s plugin.SettingsStore) {
	w.Plugin.ConfigureSettings(s)
}

func main() {
	p := r18guard.New(sdk.NewHost(), sdk.NewData())
	if err := sdk.Serve(context.Background(), withSettings{Plugin: p}); err != nil {
		log.Fatalf("r18guard: %v", err)
	}
}
