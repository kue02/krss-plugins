// tailscale：官方外部插件——Tailscale 内网 HTTPS / Funnel 公网访问 Krss。
package main

import (
	"context"
	"log"

	"github.com/kue02/krss-plugins/plugins/tailscale/internal/tailscale"
	"github.com/kue02/krss/sdk"
)

func main() {
	if err := sdk.Serve(context.Background(), tailscale.New()); err != nil {
		log.Fatalf("tailscale: %v", err)
	}
}
