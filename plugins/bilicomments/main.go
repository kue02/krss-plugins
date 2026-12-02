// bilicomments: official external plugin — B 站评论 (entry.detail.footer rich panel;
// page rendered in sandbox iframe, network via host krss.net proxy).
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/bilicomments/internal/bilicomments"
	"github.com/kue02/krss/sdk"
)

func main() {
	if err := sdk.Serve(context.Background(), bilicomments.New()); err != nil {
		log.Fatalf("bilicomments: %v", err)
	}
}
