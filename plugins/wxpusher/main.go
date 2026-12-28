package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"time"

	"github.com/kue02/krss/sdk"
	"github.com/kue02/krss/sdk/plugin"
)

const (
	endpoint        = "https://wxpusher.zjiecode.com/api/send/message/simple-push"
	testMessage     = "Krss 测试提醒：个人推送已连接。"
	maxResponseSize = 64 << 10
)

var sptPattern = regexp.MustCompile(`^SPT_[A-Za-z0-9_-]+$`)

type notifier struct {
	settings  plugin.Settings
	transport http.RoundTripper
}

func (*notifier) Meta() plugin.Meta {
	return plugin.Meta{
		ID: "wxpusher", Name: "WxPusher 订阅提醒", Version: "0.0.1",
		Description: "过滤规则命中时，向自己的 WxPusher 发送固定短句，不附带条目内容。",
		SDKVersion:  "0.1.3", MinHostVersion: "1.4.8", Transport: plugin.TransportHTTP,
		Network: &plugin.NetworkConfig{Hosts: []string{"wxpusher.zjiecode.com"}},
	}
}

func (n *notifier) ConfigureSettings(store plugin.SettingsStore) {
	n.settings = plugin.Settings{PluginID: n.Meta().ID, Store: store}
}

func (n *notifier) Actions() []plugin.Action                 { return []plugin.Action{n} }
func (*notifier) SettingsSections() []plugin.SettingsSection { return nil }
func (*notifier) EntryProcessors() []plugin.EntryProcessor   { return nil }
func (*notifier) FetchClassifiers() []plugin.FetchClassifier { return nil }

func (*notifier) ID() string    { return "notify" }
func (*notifier) Label() string { return "推送订阅提醒（WxPusher）" }
func (*notifier) Fields() []plugin.Field {
	return []plugin.Field{{
		Key: "hint", Label: "提醒类型", Type: "select",
		Options: []plugin.Option{
			{Value: "update", Label: "订阅更新"},
			{Value: "release", Label: "版本发布"},
			{Value: "article", Label: "新文章"},
		},
	}}
}

func (n *notifier) Execute(ctx context.Context, req plugin.ActionRequest) error {
	// 只映射固定短句。条目、规则名、配置中的任意文本都不应被转发。
	text := "Krss 订阅更新：有新条目符合规则。"
	switch req.Config["hint"] {
	case "release":
		text = "Krss 版本发布提醒：请到阅读器查看匹配的条目。"
	case "article":
		text = "Krss 新文章提醒：请到阅读器查看匹配的条目。"
	}
	return n.send(ctx, text)
}

func (n *notifier) Test(ctx context.Context) error { return n.send(ctx, testMessage) }

func (n *notifier) Invoke(ctx context.Context, _ plugin.InvokeRequest) (plugin.InvokeResult, error) {
	if err := n.Test(ctx); err != nil {
		return plugin.InvokeResult{}, err
	}
	return plugin.InvokeResult{Kind: plugin.ResultKindInline, Message: "测试提醒已受理，请在 WxPusher 客户端核对收件。"}, nil
}

type status struct {
	Code    int             `json:"code"`
	Success json.RawMessage `json:"success"`
}

func (s status) accepted() bool {
	return s.Code == 1000 && (s.Success == nil || string(s.Success) == "true")
}

func (n *notifier) send(ctx context.Context, content string) error {
	spt := n.settings.Get(ctx, "spt")
	if !sptPattern.MatchString(spt) {
		return errors.New("请在插件设置中保存一个有效的 WxPusher 个人推送令牌")
	}
	body, err := json.Marshal(map[string]any{"spt": spt, "content": content, "contentType": 1})
	if err != nil {
		return errors.New("无法生成 WxPusher 提醒")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("无法创建 WxPusher 请求")
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{
		Transport: n.transport, Timeout: 8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("WxPusher 请求失败，请先核对收件再重试")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("WxPusher 返回 HTTP %d", resp.StatusCode)
	}
	// 错误会保存在规则记录中。响应可能回显令牌，不能直接传回宿主。
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize+1))
	var result struct {
		status
		Data []status `json:"data"`
	}
	if err != nil || len(raw) > maxResponseSize || json.Unmarshal(raw, &result) != nil {
		return errors.New("WxPusher 响应无效")
	}
	if !result.accepted() || len(result.Data) != 1 || !result.Data[0].accepted() {
		return errors.New("WxPusher 未确认受理单个收件目标")
	}
	return nil
}

func main() {
	if err := sdk.Serve(context.Background(), &notifier{}); err != nil {
		log.Fatal("WxPusher 插件服务启动或运行失败")
	}
}
