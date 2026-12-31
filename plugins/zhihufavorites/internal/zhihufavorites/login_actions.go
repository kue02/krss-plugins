package zhihufavorites

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/kue02/krss/sdk/plugin"
)

// zhihuLogin 是全局唯一的扫码登录服务：所有动作共用一份会话表，
// login.start 存的 cookie jar 才能被 login.poll 复用。
var zhihuLogin = newZhihuLoginService()

// qrPollSpec 告诉宿主「怎么拿二维码状态」。
type qrPollSpec struct {
	ActionID   string         `json:"actionId"`
	Params     map[string]any `json:"params,omitempty"`
	IntervalMs int            `json:"intervalMs"`
}

// qrStartPayload 是 login.start 的载荷（契约 v2 §4.4）。
type qrStartPayload struct {
	Kind      string            `json:"kind"`
	Image     string            `json:"image"`
	Poll      qrPollSpec        `json:"poll"`
	StatusMap map[string]string `json:"statusMap"`
}

// qrCredentials 是扫码成功后回给宿主的站点凭证。
type qrCredentials struct {
	Site   string            `json:"site"`
	Values map[string]string `json:"values"`
}

// qrPollStatusPayload 是非成功态的轮询结果（status + 文案 + 可选安全验证跳转/内嵌验证描述）。
type qrPollStatusPayload struct {
	Status   string        `json:"status"`
	Message  string        `json:"message"`
	Redirect string        `json:"redirect,omitempty"`
	Verify   *qrVerifySpec `json:"verify,omitempty"`
}

// qrPollSuccessPayload 是成功态的轮询结果（带 credentials）。
type qrPollSuccessPayload struct {
	Status      string        `json:"status"`
	Credentials qrCredentials `json:"credentials"`
}

// zhihuStatusMap 是宿主渲染二维码浮层时按轮询 status 显示的文案。
var zhihuStatusMap = map[string]string{
	"loading":      "二维码生成中…",
	"not_scanned":  "请用知乎 App 扫码",
	"scanned":      "已扫码，请在手机上确认",
	"success":      "登录成功",
	"expired":      "二维码已过期，请重试",
	"risk_control": "触发风控，请完成安全验证后继续扫码",
	"error":        "登录失败",
}

// marshalPayload 统一用 json.Marshal 产载荷，杜绝手拼字符串。
func marshalPayload(v any) (json.RawMessage, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
}

// loginStartAction 拉起知乎扫码登录，返回二维码 + 轮询说明。
type loginStartAction struct{}

func (loginStartAction) ID() string             { return "login.start" }
func (loginStartAction) Label() string          { return "扫码登录" }
func (loginStartAction) Fields() []plugin.Field { return nil }

func (loginStartAction) Execute(context.Context, plugin.ActionRequest) error {
	return errors.New("login.start 只支持设置页直调")
}

func (loginStartAction) Invoke(ctx context.Context, _ plugin.InvokeRequest) (plugin.InvokeResult, error) {
	_, key, image, err := zhihuLogin.CreateQRCode(ctx)
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	payload, err := marshalPayload(qrStartPayload{
		Kind:  "qr",
		Image: image,
		Poll: qrPollSpec{
			ActionID:   "login.poll",
			Params:     map[string]any{"qrcodeKey": key},
			IntervalMs: 1500,
		},
		StatusMap: zhihuStatusMap,
	})
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	return plugin.InvokeResult{Kind: "qr", Payload: payload}, nil
}

// loginPollAction 由宿主按 login.start 的 poll 描述轮询。
type loginPollAction struct{}

func (loginPollAction) ID() string             { return "login.poll" }
func (loginPollAction) Label() string          { return "扫码登录轮询" }
func (loginPollAction) Fields() []plugin.Field { return nil }

func (loginPollAction) Execute(context.Context, plugin.ActionRequest) error {
	return errors.New("login.poll 只由宿主轮询调用")
}

func (loginPollAction) Invoke(ctx context.Context, req plugin.InvokeRequest) (plugin.InvokeResult, error) {
	key, _ := req.Params["qrcodeKey"].(string)
	status, cookie, message, redirect, err := zhihuLogin.PollQRCode(ctx, key)
	if err != nil {
		payload, mErr := marshalPayload(qrPollStatusPayload{Status: "error", Message: err.Error()})
		if mErr != nil {
			return plugin.InvokeResult{}, mErr
		}
		return plugin.InvokeResult{Payload: payload}, nil
	}
	if status == "success" {
		payload, mErr := marshalPayload(qrPollSuccessPayload{
			Status: "success",
			Credentials: qrCredentials{
				Site:   "zhihu",
				Values: map[string]string{"cookie": cookie},
			},
		})
		if mErr != nil {
			return plugin.InvokeResult{}, mErr
		}
		return plugin.InvokeResult{Payload: payload}, nil
	}
	var verify *qrVerifySpec
	if status == "risk_control" {
		verify = newZhihuVerifySpec(key, redirect)
	}
	payload, mErr := marshalPayload(qrPollStatusPayload{Status: status, Message: message, Redirect: redirect, Verify: verify})
	if mErr != nil {
		return plugin.InvokeResult{}, mErr
	}
	return plugin.InvokeResult{Payload: payload}, nil
}

// cookieClearAction 清空知乎 Cookie（实际清理由宿主保存空白凭证完成，这里只回 toast）。
type cookieClearAction struct{}

func (cookieClearAction) ID() string             { return "cookie.clear" }
func (cookieClearAction) Label() string          { return "清除 Cookie" }
func (cookieClearAction) Fields() []plugin.Field { return nil }

func (cookieClearAction) Execute(context.Context, plugin.ActionRequest) error {
	return errors.New("cookie.clear 只支持设置页直调")
}

func (cookieClearAction) Invoke(context.Context, plugin.InvokeRequest) (plugin.InvokeResult, error) {
	return plugin.InvokeResult{Kind: "toast", Message: "已清除"}, nil
}

// 编译期确认三个动作都实现了动作扩展点与界面直调扩展点。
var (
	_ plugin.Action  = loginStartAction{}
	_ plugin.Action  = loginPollAction{}
	_ plugin.Action  = cookieClearAction{}
	_ plugin.Invoker = loginStartAction{}
	_ plugin.Invoker = loginPollAction{}
	_ plugin.Invoker = cookieClearAction{}
)
