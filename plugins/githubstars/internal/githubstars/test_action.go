package githubstars

import (
	"context"
	"encoding/json"

	"github.com/kue02/krss/sdk/plugin"
)

// githubTestAction 「测试连接」动作：GET /user 验证 PAT 是否有效。
type githubTestAction struct {
	host HostClient
}

func (a *githubTestAction) ID() string    { return "github.test" }
func (a *githubTestAction) Label() string { return "测试连接" }
func (a *githubTestAction) Fields() []plugin.Field { return nil }

func (a *githubTestAction) Execute(_ context.Context, _ plugin.ActionRequest) error { return nil }

func (a *githubTestAction) Invoke(ctx context.Context, _ plugin.InvokeRequest) (plugin.InvokeResult, error) {
	p := &Plugin{host: a.host}
	token, err := p.token(ctx, "")
	if err != nil {
		return plugin.InvokeResult{Kind: plugin.ResultKindToast, Level: "error", Message: err.Error()}, nil
	}
	if token == "" {
		return plugin.InvokeResult{Kind: plugin.ResultKindToast, Level: "info", Message: "未配置 token：无法拉取自己的 Star 与 Gist"}, nil
	}
	resp, err := p.do(ctx, "GET", "/user", token, "application/vnd.github+json", "")
	if err != nil {
		return plugin.InvokeResult{Kind: plugin.ResultKindToast, Level: "error", Message: err.Error()}, nil
	}
	if fe := classify(resp.Status, ""); fe != nil {
		return plugin.InvokeResult{Kind: plugin.ResultKindToast, Level: "error", Message: fe.Message}, nil
	}
	var user struct {
		Login string `json:"login"`
	}
	if json.Unmarshal([]byte(resp.Body), &user) == nil && user.Login != "" {
		return plugin.InvokeResult{Kind: plugin.ResultKindToast, Level: "success", Message: "已连接：" + user.Login}, nil
	}
	return plugin.InvokeResult{Kind: plugin.ResultKindToast, Level: "success", Message: "连接成功"}, nil
}
