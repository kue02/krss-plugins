package bilicomments

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/kue02/krss/sdk/plugin"
)

// 扫码登录的三种设置动作。三者都只面向设置页直调（settings.schema actions），
// 自动化规则里没有意义，所以 Execute 一律返回 unsupported。

// qrPollSpec 告诉宿主「怎么拿二维码状态」：轮询哪个 action、带什么参数、间隔多少毫秒。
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

// qrCredentials 是扫码成功后回给宿主的站点凭证（宿主校验 site ∈ credentialSites 后落库）。
type qrCredentials struct {
	Site   string            `json:"site"`
	Values map[string]string `json:"values"`
}

// qrPollStatusPayload 是非成功态的轮询结果（status + 文案）。
type qrPollStatusPayload struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

// qrPollSuccessPayload 是成功态的轮询结果（带 credentials）。
type qrPollSuccessPayload struct {
	Status      string        `json:"status"`
	Credentials qrCredentials `json:"credentials"`
}

// biliStatusMap 是宿主渲染二维码浮层时按轮询 status 显示的文案。
var biliStatusMap = map[string]string{
	"loading":     "二维码生成中…",
	"not_scanned": "请用 B 站 App 扫码",
	"scanned":     "已扫码，请在手机上确认",
	"success":     "登录成功",
	"expired":     "二维码已过期，请重试",
	"error":       "登录失败",
}

// marshalPayload 统一用 json.Marshal 产载荷，杜绝手拼字符串。
func marshalPayload(v any) (json.RawMessage, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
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
		payload, mErr := marshalPayload(qrPollStatusPayload{Status: "error", Message: err.Error()})
		if mErr != nil {
			return plugin.InvokeResult{}, mErr
		}
		return plugin.InvokeResult{Payload: payload}, nil
	}
	if status.Status == "success" {
		payload, mErr := marshalPayload(qrPollSuccessPayload{
			Status: "success",
			Credentials: qrCredentials{
				Site:   "bilibili",
				Values: map[string]string{"cookie": status.Cookie},
			},
		})
		if mErr != nil {
			return plugin.InvokeResult{}, mErr
		}
		return plugin.InvokeResult{Payload: payload}, nil
	}
	payload, mErr := marshalPayload(qrPollStatusPayload{Status: status.Status, Message: status.Message})
	if mErr != nil {
		return plugin.InvokeResult{}, mErr
	}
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

// 编译期确认三个动作都实现了动作扩展点与界面直调扩展点。
var (
	_ plugin.Action  = loginStartAction{}
	_ plugin.Action  = loginPollAction{}
	_ plugin.Action  = cookieClearAction{}
	_ plugin.Invoker = loginStartAction{}
	_ plugin.Invoker = loginPollAction{}
	_ plugin.Invoker = cookieClearAction{}
)
