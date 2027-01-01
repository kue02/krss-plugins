// Command {{.ID}} 由 krss-plugin init 脚手架生成。
//
// 最小外部插件：条目右键菜单里多一项「{{.Name}}」。
// 编译：go build -o {{.Entrypoint}} .
// 打包：zip -r {{.ID}}.zip plugin.json {{.Entrypoint}}
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/kue02/krss/sdk"
	"github.com/kue02/krss/sdk/plugin"
)

const pluginID = "{{.ID}}"

// Plugin 实现 plugin.Plugin。
type Plugin struct{}

func (Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:          pluginID,
		Name:        "{{.Name}}",
		Version:     "{{.Version}}",
		Description: "{{.Description}}",
		Transport:   plugin.TransportHTTP,
		Permissions: []string{plugin.PermissionEntriesRead},
		// 构建所用 SDK 版本；宿主安装/更新时据此校验兼容性。
		SDKVersion: plugin.SDKVersion,
	}
}

func (Plugin) Actions() []plugin.Action { return []plugin.Action{helloAction{}} }

func (Plugin) SettingsSections() []plugin.SettingsSection { return nil }
func (Plugin) EntryProcessors() []plugin.EntryProcessor   { return nil }
func (Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// Contributions 声明「条目右键菜单里加一项」。Plugin 字段由宿主注入，这里不填。
func (Plugin) Contributions() []plugin.Contribution {
	return []plugin.Contribution{
		{
			ID:        "hi",
			Surface:   plugin.SurfaceEntryContextMenu,
			Action:    "hi",
			Label:     "{{.Name}}",
			Selection: plugin.SelectionSingle,
		},
	}
}

type helloAction struct{}

func (helloAction) ID() string    { return "hi" }
func (helloAction) Label() string { return "{{.Name}}" }
func (helloAction) Fields() []plugin.Field { return nil }
func (helloAction) Execute(context.Context, plugin.ActionRequest) error { return nil }

// Invoke 界面点下去时走这里：返回的 message 会被宿主弹成提示。
func (helloAction) Invoke(_ context.Context, req plugin.InvokeRequest) (plugin.InvokeResult, error) {
	entryID := ""
	if len(req.Selection.EntryIDs) > 0 {
		entryID = fmt.Sprint(req.Selection.EntryIDs[0])
	}
	return plugin.InvokeResult{
		Message: fmt.Sprintf("你好，条目 %s", entryID),
		Level:   "success",
		Refresh: []string{"entries"},
	}, nil
}

func main() {
	if err := sdk.Serve(context.Background(), Plugin{}); err != nil {
		log.Fatalf("%s: %v", pluginID, err)
	}
}
