package bilibilifavorites

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/kue02/krss/sdk/plugin"
)

// 扫码 / 清除 Cookie 的设置动作。三者只面向设置页直调，Execute 一律返回 unsupported。

type qrPollSpec struct {
	ActionID   string         `json:"actionId"`
	Params     map[string]any `json:"params,omitempty"`
	IntervalMs int            `json:"intervalMs"`
}

type qrStartPayload struct {
	Kind      string            `json:"kind"`
	Image     string            `json:"image"`
	Poll      qrPollSpec        `json:"poll"`
	StatusMap map[string]string `json:"statusMap"`
}

type qrCredentials struct {
	Site   string            `json:"site"`
	Values map[string]string `json:"values"`
}

type qrPollStatusPayload struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

type qrPollSuccessPayload struct {
	Status      string        `json:"status"`
	Credentials qrCredentials `json:"credentials"`
}

var biliStatusMap = map[string]string{
	"loading":     "二维码生成中…",
	"not_scanned": "请用 B 站 App 扫码",
	"scanned":     "已扫码，请在手机上确认",
	"success":     "登录成功",
	"expired":     "二维码已过期，请重试",
	"error":       "登录失败",
}

func marshalPayload(v any) (json.RawMessage, error) {
	b, err := json.Marshal(v)
	return json.RawMessage(b), err
}

// loginStartAction 拉起 B 站扫码登录，返回二维码 + 轮询说明。
type loginStartAction struct{}

func (loginStartAction) ID() string             { return "login.start" }
func (loginStartAction) Label() string          { return "扫码登录" }
func (loginStartAction) Fields() []plugin.Field { return nil }

func (loginStartAction) Execute(context.Context, plugin.ActionRequest) error {
	return errors.New("login.start 只支持设置页直调")
}

func (loginStartAction) Invoke(ctx context.Context, _ plugin.InvokeRequest) (plugin.InvokeResult, error) {
	qr, err := newBiliLoginService().CreateQRCode(ctx)
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	payload, err := marshalPayload(qrStartPayload{
		Kind:  "qr",
		Image: qr.Image,
		Poll: qrPollSpec{
			ActionID:   "login.poll",
			Params:     map[string]any{"qrcodeKey": qr.Key},
			IntervalMs: 1500,
		},
		StatusMap: biliStatusMap,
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
	status, err := newBiliLoginService().PollQRCode(ctx, key)
	if err != nil {
		payload, _ := marshalPayload(qrPollStatusPayload{Status: "error", Message: err.Error()})
		return plugin.InvokeResult{Payload: payload}, nil
	}
	if status.Status == "success" {
		payload, _ := marshalPayload(qrPollSuccessPayload{
			Status: "success",
			Credentials: qrCredentials{
				Site:   "bilibili",
				Values: map[string]string{"cookie": status.Cookie},
			},
		})
		return plugin.InvokeResult{Payload: payload}, nil
	}
	payload, _ := marshalPayload(qrPollStatusPayload{Status: status.Status, Message: status.Message})
	return plugin.InvokeResult{Payload: payload}, nil
}

// cookieClearAction 清空 B 站 Cookie（实际清理由宿主保存空白凭证完成，这里只回 toast）。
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

var (
	_ plugin.Action  = loginStartAction{}
	_ plugin.Action  = loginPollAction{}
	_ plugin.Action  = cookieClearAction{}
	_ plugin.Invoker = loginStartAction{}
	_ plugin.Invoker = loginPollAction{}
	_ plugin.Invoker = cookieClearAction{}
)
