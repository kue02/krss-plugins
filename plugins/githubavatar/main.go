// githubavatar: official external plugin — 让 GitHub 订阅源显示账号头像（FeedIconProvider）。
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/githubavatar/internal/githubavatar"
	"github.com/kue02/krss/sdk"
)

func main() {
	if err := sdk.Serve(context.Background(), githubavatar.Plugin{}); err != nil {
		log.Fatalf("githubavatar: %v", err)
	}
}
