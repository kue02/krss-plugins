// Command {{.ID}} 由 krss-plugin init 脚手架生成。
//
// 沙箱自绘视图模板：注册一个 kind=custom 的视图，页面资源在 ui/ 目录，
// 经 SDK 内嵌 bridge.js 与宿主 postMessage 通信。
// 编译：go build -o {{.Entrypoint}} .
// 打包：zip -r {{.ID}}.zip plugin.json {{.Entrypoint}} ui/
package main

import (
	"context"
	"embed"
	"io/fs"
	"log"

	"github.com/kue02/krss/sdk"
	"github.com/kue02/krss/sdk/plugin"
)

const pluginID = "{{.ID}}"

//go:embed ui
var uiAssets embed.FS

// Plugin 实现 plugin.Plugin 与 plugin.ViewProvider / plugin.UIAssets。
type Plugin struct{}

func (Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:          pluginID,
		Name:        "{{.Name}}",
		Version:     "{{.Version}}",
		Description: "{{.Description}}",
		Transport:   plugin.TransportHTTP,
		// 自绘界面必须声明 ui:custom；没声明宿主会丢弃 custom 视图。
		Permissions: []string{plugin.PermissionUICustom},
		SDKVersion:  plugin.SDKVersion,
	}
}

func (Plugin) Actions() []plugin.Action { return nil }

func (Plugin) SettingsSections() []plugin.SettingsSection { return nil }
func (Plugin) EntryProcessors() []plugin.EntryProcessor   { return nil }
func (Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// Views 注册一个沙箱自绘视图。
func (Plugin) Views() []plugin.View {
	return []plugin.View{
		{
			ID:    "panel",
			Label: "{{.Name}}",
			Kind:  plugin.ViewKindCustom,
			Entry: "index.html",
		},
	}
}

// UIAssets 返回 ui/ 目录作为沙箱界面资源根（bridge.js / plugin-ui.css 由 SDK 直出，不用放进来）。
func (Plugin) UIAssets() fs.FS {
	sub, err := fs.Sub(uiAssets, "ui")
	if err != nil {
		return nil
	}
	return sub
}

func main() {
	if err := sdk.Serve(context.Background(), Plugin{}); err != nil {
		log.Fatalf("%s: %v", pluginID, err)
	}
}
