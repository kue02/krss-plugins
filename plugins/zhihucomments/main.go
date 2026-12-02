// zhihucomments: official external plugin — 知乎评论 (entry.detail.footer rich panel;
// page rendered in sandbox iframe, network via host krss.net proxy).
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/zhihucomments/internal/zhihucomments"
	"github.com/kue02/krss/sdk"
)

func main() {
	if err := sdk.Serve(context.Background(), zhihucomments.New()); err != nil {
		log.Fatalf("zhihucomments: %v", err)
	}
}
