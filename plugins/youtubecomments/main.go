// youtubecomments: official external plugin — YouTube 评论 (entry.detail.footer rich panel;
// page rendered in sandbox iframe, network via host krss.net proxy).
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/youtubecomments/internal/youtubecomments"
	"github.com/kue02/krss/sdk"
)

func main() {
	if err := sdk.Serve(context.Background(), youtubecomments.New()); err != nil {
		log.Fatalf("youtubecomments: %v", err)
	}
}
