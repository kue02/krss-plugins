// wechatread: official external plugin — 阅读模式直接从公众号网页的 js_content 抽取正文（ReadabilityExtractor + OriginalSiteRenderer）。
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/wechatread/internal/wechatread"
	"github.com/kue02/krss/sdk"
)

func main() {
	if err := sdk.Serve(context.Background(), wechatread.Plugin{}); err != nil {
		log.Fatalf("wechatread: %v", err)
	}
}
