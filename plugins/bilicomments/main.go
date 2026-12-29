// bilicomments: 官方外部插件——B 站评论数据提供方（comments.provider）。
// 宿主内置评论区负责渲染，本插件只提供顶层评论与楼中楼回复数据；出网走宿主 Net 代抓。
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/bilicomments/internal/bilicomments"
	"github.com/kue02/krss/sdk"
	"github.com/kue02/krss/sdk/plugin"
)

// withSettings 包装插件实例：SDK 启动时把 settings.json 存储经 SettingsReceiver 注入。
type withSettings struct{ *bilicomments.Plugin }

// ConfigureSettings 满足 plugin.SettingsReceiver（嵌入的 Plugin 已实现，这里显式转一层便于阅读）。
func (w withSettings) ConfigureSettings(s plugin.SettingsStore) {
	w.Plugin.ConfigureSettings(s)
}

func main() {
	p := bilicomments.New(sdk.NewHost(), nil)
	if err := sdk.Serve(context.Background(), withSettings{Plugin: p}); err != nil {
		log.Fatalf("bilicomments: %v", err)
	}
}
