// reader-api: 官方外部插件「Google Reader API、Fever API 适配」。
//
// 把 Krss 开放为 Google Reader API / Fever API 服务端，供 Reeder、NetNewsWire、
// ReadYou、Fluent Reader 等第三方阅读器连接；连接信息与开关保存在插件自己的 KV 存储中。
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/reader-api/internal/readerapi"
	"github.com/kue02/krss/sdk"
)

func main() {
	if err := sdk.Serve(context.Background(), readerapi.New(sdk.NewHost(), sdk.NewData())); err != nil {
		log.Fatalf("reader-api: %v", err)
	}
}
