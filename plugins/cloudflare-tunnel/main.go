// cloudflare-tunnel 官方外部插件：Cloudflare 临时隧道（trycloudflare.com）+ 自有域名命名隧道。
//
// 插件实现 plugin.Plugin 与 plugin.RemoteAccessProvider：后台 Manager 维护隧道生命周期与
// 状态快照，GET /remote-access 只读快照；设置经 plugin.SettingsReceiver 注入，轮询热更新。
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/kue02/krss-plugins/plugins/cloudflare-tunnel/internal/cf"
	"github.com/kue02/krss/sdk"
	"github.com/kue02/krss/sdk/plugin"
)

// 编译期断言：接口少实现一个，注册期 / 界面直调期才发现就太晚。
var (
	_ plugin.Plugin              = pluginImpl{}
	_ plugin.RemoteAccessProvider = pluginImpl{}
	_ plugin.SettingsReceiver    = pluginImpl{}
)

type pluginImpl struct {
	mgr *cf.Manager
}

func (p pluginImpl) Meta() plugin.Meta {
	return plugin.Meta{
		ID:          "cloudflare-tunnel",
		Name:        "Cloudflare 隧道",
		Description: "通过 Cloudflare Tunnel 把本机 Krss 开放到外网（临时隧道或自有域名）。",
		Version:     "0.0.2",
		Transport:   plugin.TransportHTTP,
		Permissions: []string{plugin.PermissionRemoteAccess},
		I18n:        manifestI18n,
	}
}

func (p pluginImpl) Actions() []plugin.Action              { return nil }
func (p pluginImpl) SettingsSections() []plugin.SettingsSection { return nil }
func (p pluginImpl) EntryProcessors() []plugin.EntryProcessor { return nil }
func (p pluginImpl) FetchClassifiers() []plugin.FetchClassifier { return nil }

// ConfigureSettings 实现 plugin.SettingsReceiver：SDK 把基于 settings.json 的存储注入进来。
func (p pluginImpl) ConfigureSettings(store plugin.SettingsStore) { p.mgr.SetStore(store) }

// RemoteAccess 实现 plugin.RemoteAccessProvider：返回后台状态快照，只读、不阻塞。
func (p pluginImpl) RemoteAccess(_ context.Context) plugin.RemoteAccessStatus {
	return p.mgr.Status()
}

// manifestI18n 中英字典（与 plugin.json 的 i18n 段保持键一致）。
var manifestI18n = map[string]map[string]string{
	"zh": {
		"name":            "Cloudflare 隧道",
		"description":     "通过 Cloudflare Tunnel 把本机 Krss 开放到外网（临时隧道或自有域名）。",
		"group_title":     "Cloudflare 隧道",
		"group_description": "选择临时隧道（无需账号，地址每次变化）或使用自己域名的命名隧道。",
		"mode_label":      "隧道模式",
		"mode_quick":      "临时隧道（trycloudflare.com）",
		"mode_token":      "自有域名（命名隧道 Token）",
		"token_label":     "Tunnel token",
		"token_placeholder": "粘贴 Cloudflare Zero Trust 里的 Tunnel token",
		"url_label":       "访问地址",
		"url_placeholder": "https://krss.example.com",
	},
	"en": {
		"name":            "Cloudflare Tunnel",
		"description":     "Expose local Krss to the internet via Cloudflare Tunnel (quick tunnel or your own domain).",
		"group_title":     "Cloudflare Tunnel",
		"group_description": "Use a quick tunnel (no account, address changes each time) or a named tunnel with your own domain.",
		"mode_label":      "Tunnel mode",
		"mode_quick":      "Quick tunnel (trycloudflare.com)",
		"mode_token":      "Own domain (named tunnel token)",
		"token_label":     "Tunnel token",
		"token_placeholder": "Paste the tunnel token from Cloudflare Zero Trust",
		"url_label":       "Public URL",
		"url_placeholder": "https://krss.example.com",
	},
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	mgr := cf.NewManager(cf.Options{
		Runner: cf.NewCloudflaredRunner(),
		Logger: log.Printf,
	})
	go mgr.Run(ctx)

	if err := sdk.Serve(ctx, pluginImpl{mgr}); err != nil {
		log.Fatalf("cloudflare-tunnel: %v", err)
	}
}
