// nowledge-mem：官方外部插件——Nowledge Mem 外部记忆通道（memory.context 能力）。
//
// 通过本机 Nowledge Mem 的 HTTP API（默认 http://127.0.0.1:14242）读取当前工作记忆
// （Focus Areas / Briefing）与最近记忆，映射为宿主 memory.context 契约的只读 MemoryItem；
// 不写入 Mem，也不把任何内容写回 Krss 画像。
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/nowledge-mem/internal/nowledgemem"
	"github.com/kue02/krss/sdk"
	"github.com/kue02/krss/sdk/plugin"
)

// withSettings 注入插件设置存储（外部插件进程内由 SDK 管 settings.json）。
type withSettings struct{ nowledgemem.Plugin }

func (withSettings) ConfigureSettings(s plugin.SettingsStore) {
	nowledgemem.Configure(nil, s)
}

func main() {
	if err := sdk.Serve(context.Background(), withSettings{}); err != nil {
		log.Fatalf("nowledge-mem: %v", err)
	}
}
