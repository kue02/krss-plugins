package conformance_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/kue02/krss/sdk/plugin"
	"github.com/kue02/krss/sdk/plugin/conformance"
)

// recordingTB 记录 Errorf 调用，不真正失败。
type recordingTB struct {
	errs []string
}

func (r *recordingTB) Helper() {}
func (r *recordingTB) Errorf(format string, args ...any) {
	r.errs = append(r.errs, strings.TrimSpace(fmt.Sprintf(format, args...)))
}

// plainAction 只实现 plugin.Action，不实现 Invoker。
type plainAction struct {
	id    string
	label string
}

func (a plainAction) ID() string                                          { return a.id }
func (a plainAction) Label() string                                       { return a.label }
func (a plainAction) Fields() []plugin.Field                              { return nil }
func (a plainAction) Execute(context.Context, plugin.ActionRequest) error { return nil }

// invokerAction 额外实现 Invoker。
type invokerAction struct {
	plainAction
	result plugin.InvokeResult
}

func (a invokerAction) Invoke(_ context.Context, _ plugin.InvokeRequest) (plugin.InvokeResult, error) {
	return a.result, nil
}

func TestAssertActionOK(t *testing.T) {
	rb := &recordingTB{}
	conformance.AssertAction(rb, plainAction{id: "hi", label: "打招呼"})
	if len(rb.errs) != 0 {
		t.Fatalf("期望无错误，得到 %v", rb.errs)
	}
}

func TestAssertActionMissingIdentity(t *testing.T) {
	rb := &recordingTB{}
	conformance.AssertAction(rb, plainAction{})
	if len(rb.errs) == 0 {
		t.Fatal("空 ID/Label 应被记录为错误")
	}
}

func TestAssertInvokerOK(t *testing.T) {
	rb := &recordingTB{}
	conformance.AssertInvoker(rb, invokerAction{plainAction: plainAction{id: "hi"}})
	if len(rb.errs) != 0 {
		t.Fatalf("期望无错误，得到 %v", rb.errs)
	}
}

func TestAssertInvokerMissing(t *testing.T) {
	rb := &recordingTB{}
	conformance.AssertInvoker(rb, plainAction{id: "hi"})
	if len(rb.errs) == 0 {
		t.Fatal("未实现 Invoker 应被记录为错误")
	}
}

func TestAssertActionResultOK(t *testing.T) {
	rb := &recordingTB{}
	conformance.AssertActionResult(rb, plugin.InvokeResult{
		Kind:    plugin.ResultKindToast,
		Level:   "success",
		Refresh: []string{"entries", "views"},
	})
	if len(rb.errs) != 0 {
		t.Fatalf("期望无错误，得到 %v", rb.errs)
	}
}

func TestAssertActionResultBadKind(t *testing.T) {
	rb := &recordingTB{}
	conformance.AssertActionResult(rb, plugin.InvokeResult{Kind: "not-a-kind"})
	if len(rb.errs) == 0 {
		t.Fatal("未知 kind 应被记录为错误")
	}
}

func TestAssertActionResultBadRefresh(t *testing.T) {
	rb := &recordingTB{}
	conformance.AssertActionResult(rb, plugin.InvokeResult{Refresh: []string{"settings"}})
	if len(rb.errs) == 0 {
		t.Fatal("未知 refresh 名应被记录为错误")
	}
}

func TestAssertActionResultBadLevel(t *testing.T) {
	rb := &recordingTB{}
	conformance.AssertActionResult(rb, plugin.InvokeResult{Level: "purple"})
	if len(rb.errs) == 0 {
		t.Fatal("未知 level 应被记录为错误")
	}
}

func TestAssertNilAction(t *testing.T) {
	rb := &recordingTB{}
	conformance.AssertAction(rb, nil)
	conformance.AssertInvoker(rb, nil)
	if len(rb.errs) == 0 {
		t.Fatal("nil 动作应被记录为错误")
	}
}
