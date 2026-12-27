// hello-menu：最小官方外部插件示例（条目右键菜单加一项「打个招呼」）。
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/kue02/krss/sdk"
	"github.com/kue02/krss/sdk/plugin"
)

type helloPlugin struct{}

// 编译期断言：helloPlugin 实现插件核心接口与 ContributionsProvider，
// helloAction 实现 Invoker；签名必须与 SDK 接口一致。
var (
	_ plugin.Plugin                = helloPlugin{}
	_ plugin.ContributionsProvider = helloPlugin{}
	_ plugin.Invoker               = helloAction{}
)

func (helloPlugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:          "hello-menu",
		Name:        "打个招呼",
		Version:     "0.0.1",
		Description: "最小外部插件示例（右键菜单一项）",
		Transport:   "http",
		Permissions: []string{"entries:read"},
	}
}

func (helloPlugin) Actions() []plugin.Action                   { return []plugin.Action{helloAction{}} }
func (helloPlugin) SettingsSections() []plugin.SettingsSection { return nil }
func (helloPlugin) EntryProcessors() []plugin.EntryProcessor   { return nil }
func (helloPlugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

func (helloPlugin) Contributions() []plugin.Contribution {
	return []plugin.Contribution{{
		ID:        "hi",
		Surface:   plugin.SurfaceEntryContextMenu,
		Action:    "hi",
		Label:     "打个招呼",
		Icon:      "sparkles",
		Selection: plugin.SelectionSingle,
	}}
}

type helloAction struct{}

func (helloAction) ID() string                                          { return "hi" }
func (helloAction) Label() string                                       { return "打个招呼" }
func (helloAction) Fields() []plugin.Field                              { return nil }
func (helloAction) Execute(context.Context, plugin.ActionRequest) error { return nil }

func (helloAction) Invoke(_ context.Context, req plugin.InvokeRequest) (plugin.InvokeResult, error) {
	entryID := ""
	if len(req.Selection.EntryIDs) > 0 {
		entryID = fmt.Sprint(req.Selection.EntryIDs[0])
	}
	return plugin.InvokeResult{Message: fmt.Sprintf("你好，条目 %s", entryID), Level: "success"}, nil
}

func main() {
	if err := sdk.Serve(context.Background(), helloPlugin{}); err != nil {
		log.Fatalf("hello-menu: %v", err)
	}
}
