package paperscreen

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/kue02/krss/sdk/plugin"
)

// openAction 「打开纸感屏幕面板」动作：在顶层插件模态框里加载沙箱页面 index.html。
type openAction struct {
	p Plugin
}

func (a openAction) ID() string { return "open" }

func (a openAction) Label() string { return a.p.text("", "entry.title") }

func (a openAction) Fields() []plugin.Field { return nil }

// Execute 自动化规则不使用本动作：面板只在「设置 → 外观」入口直调打开。
func (a openAction) Execute(context.Context, plugin.ActionRequest) error {
	return errors.New("纸感屏幕面板请在「设置 → 外观」入口打开")
}

// pageModalPayload 宿主 pageModal 模态框载荷：标题按当前语言、页面入口与模态尺寸。
type pageModalPayload struct {
	Title string `json:"title"`
	Page  string `json:"page"`
	Size  string `json:"size"`
}

// Invoke 返回 pageModal 结果：宿主用插件模态框加载 ui/index.html，页面经 host:init 拿到 locale / theme。
func (a openAction) Invoke(_ context.Context, req plugin.InvokeRequest) (plugin.InvokeResult, error) {
	payload, err := json.Marshal(pageModalPayload{
		Title: a.p.text(req.Lang, "title"),
		Page:  "index.html",
		Size:  "md",
	})
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	return plugin.InvokeResult{Kind: plugin.ResultKindPageModal, Payload: payload}, nil
}
