package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kue02/krss/sdk/model"
	"github.com/kue02/krss/sdk/plugin"
	"github.com/kue02/krss/sdk/plugin/conformance"
)

const token = "SPT_example_test"
const ok = `{"code":1000,"success":true,"data":[{"code":1000}]}`

type fakeStore struct {
	plugin.SettingsStore
	token string
}

func (s *fakeStore) Get(_ context.Context, key string) (*model.Setting, error) {
	if key != "plugin.wxpusher.spt" {
		return nil, errors.New("unknown key")
	}
	return &model.Setting{Value: s.token}, nil
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fake(t *testing.T, spt string, statusCode int, result string) (*notifier, *[]string) {
	t.Helper()
	var messages []string
	n := &notifier{}
	var receiver plugin.SettingsReceiver = n
	receiver.ConfigureSettings(&fakeStore{token: spt})
	n.transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		if r.Method != http.MethodPost || r.URL.String() != "https://wxpusher.zjiecode.com/api/send/message/simple-push" || r.Header.Get("Content-Type") != "application/json" {
			t.Fatal("unexpected request")
		}
		if deadline, hasDeadline := r.Context().Deadline(); !hasDeadline || time.Until(deadline) > 8*time.Second {
			t.Fatal("missing request timeout")
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if len(payload) != 3 || payload["spt"] != token || payload["contentType"] != float64(1) {
			t.Fatal("unexpected payload")
		}
		messages = append(messages, payload["content"].(string))
		if statusCode == 0 {
			return nil, errors.New(token)
		}
		return &http.Response{
			StatusCode: statusCode, Header: http.Header{"Location": {"https://example.invalid/no-redirect"}},
			Body: io.NopCloser(strings.NewReader(result)), Request: r,
		}, nil
	})
	return n, &messages
}

func TestManifest(t *testing.T) {
	raw, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var meta plugin.Meta
	if err = json.Unmarshal(raw, &meta); err != nil {
		t.Fatal(err)
	}
	n := &notifier{}
	want := n.Meta()
	if meta.ID != want.ID || meta.Name != want.Name || meta.Version != want.Version || meta.SDKVersion != want.SDKVersion || meta.MinHostVersion != want.MinHostVersion || len(meta.Permissions) != 0 || !reflect.DeepEqual(meta.Network, want.Network) {
		t.Fatal("manifest and plugin disagree")
	}
	if !reflect.DeepEqual(plugin.SchemaSecretKeys(meta), []string{"plugin.wxpusher.spt"}) {
		t.Fatal("SPT must be secret")
	}
	if meta.Settings.Groups[0].Actions[0].ID != n.Actions()[0].ID() {
		t.Fatal("unknown test action")
	}
	report := conformance.Run(t.Context(), n, conformance.Options{Hosts: meta.Network.Hosts})
	if !report.OK() {
		t.Fatal(report.Error())
	}
	t.Logf("%d SDK checks passed", report.Checks)
}

func TestRuleHints(t *testing.T) {
	secret := "https://example.invalid/feed?private=sample"
	for hint, want := range map[string]string{
		"":        "Krss 订阅更新：有新条目符合规则。",
		"update":  "Krss 订阅更新：有新条目符合规则。",
		"release": "Krss 版本发布提醒：请到阅读器查看匹配的条目。",
		"article": "Krss 新文章提醒：请到阅读器查看匹配的条目。",
		secret:    "Krss 订阅更新：有新条目符合规则。",
	} {
		n, got := fake(t, " "+token+" ", 200, ok)
		err := n.Actions()[0].Execute(t.Context(), plugin.ActionRequest{
			Config: map[string]string{"hint": hint, "spt": "SPT_alternate"},
			Entry:  model.Entry{URL: &secret, Title: &secret, Content: &secret},
			Feed:   model.Feed{Title: secret}, Filter: model.Filter{Name: secret},
		})
		if err != nil || !reflect.DeepEqual(*got, []string{want}) {
			t.Fatal("expected exactly one fixed message")
		}
	}
}

func TestSettingsButton(t *testing.T) {
	n, got := fake(t, token, 200, `{"code":1000,"data":[{"code":1000,"success":true}]}`)
	action := n.Actions()[0]
	result, err := action.(plugin.Invoker).Invoke(t.Context(), plugin.InvokeRequest{Params: map[string]any{"text": "not forwarded"}})
	if err != nil || result.Kind != "inline" || !strings.Contains(result.Message, "受理") || !reflect.DeepEqual(*got, []string{testMessage}) {
		t.Fatal("expected a single test notification")
	}
}

func TestInvalidSettings(t *testing.T) {
	for _, value := range []string{"", "SPT_", "SPT_a,SPT_b", "SPT_a\nSPT_b", "wrong", "SPT_中文"} {
		n, got := fake(t, value, 200, ok)
		if err := n.Test(t.Context()); err == nil || len(*got) != 0 {
			t.Fatal("invalid configuration was accepted")
		}
	}
}

func TestNoRetryOrEcho(t *testing.T) {
	for name, c := range map[string]struct {
		status int
		body   string
	}{
		"transport":   {0, ""},
		"redirect":    {307, ok},
		"rate limit":  {429, token},
		"server":      {500, token},
		"non-json":    {200, token},
		"trailing":    {200, ok + token},
		"long":        {200, ok + strings.Repeat(" ", maxResponseSize)},
		"request":     {200, `{"code":1001,"msg":"SPT_example_test","data":[{"code":1000}]}`},
		"false":       {200, `{"code":1000,"success":false,"data":[{"code":1000}]}`},
		"null flag":   {200, `{"code":1000,"success":null,"data":[{"code":1000}]}`},
		"string flag": {200, `{"code":1000,"data":[{"code":1000,"success":"true"}]}`},
		"missing":     {200, `{"code":1000}`},
		"empty":       {200, `{"code":1000,"data":[]}`},
		"multiple":    {200, `{"code":1000,"data":[{"code":1000},{"code":1000}]}`},
		"recipient":   {200, `{"code":1000,"data":[{"code":1001,"spt":"SPT_example_test"}]}`},
		"rejected":    {200, `{"code":1000,"data":[{"code":1000,"success":false}]}`},
	} {
		t.Run(name, func(t *testing.T) {
			n, got := fake(t, token, c.status, c.body)
			result, err := n.Invoke(t.Context(), plugin.InvokeRequest{})
			if err == nil || strings.Contains(err.Error(), token) || result.Message != "" || len(*got) != 1 {
				t.Fatal("failed request retried, echoed token or reported success")
			}
		})
	}
}
