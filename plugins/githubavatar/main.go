// githubavatar: official external plugin — 让 GitHub 订阅源显示作者头像 / 项目头像（FeedIconWithBadgeProvider）。
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/githubavatar/internal/githubavatar"
	"github.com/kue02/krss/sdk"
)

func main() {
	if err := sdk.Serve(context.Background(), githubavatar.New(sdk.NewHost())); err != nil {
		log.Fatalf("githubavatar: %v", err)
	}
}
