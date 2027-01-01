package runner

import (
	"path/filepath"
	"testing"

	"github.com/kue02/krss/sdk/cmd/krss-plugin/internal/scaffold"
	"github.com/kue02/krss/sdk/cmd/krss-plugin/internal/sdkpath"
	"github.com/kue02/krss/sdk/cmd/krss-plugin/internal/validate"
)

func TestMissingGoMod(t *testing.T) {
	// 空目录没有 go.mod：应给作者引导并返回非零退出码，而不是直接跑 go test。
	code, err := Test(t.TempDir())
	if err != nil {
		t.Fatalf("缺 go.mod 不应返回环境错误：%v", err)
	}
	if code != 1 {
		t.Fatalf("期望退出码 1，得到 %d", code)
	}
}

// TestE2E_InitValidateTest 开箱端到端：init 两种模板 → validate → test，退出码 0。
// 产物目录用本地 replace 指向当前仓库 sdk/，依赖从模块缓存解析，不联网。
func TestE2E_InitValidateTest(t *testing.T) {
	sdkDir, ok := sdkpath.Locate()
	if !ok {
		t.Skip("定位不到本机 SDK，跳过开箱 e2e（作者环境自行 go mod tidy）")
	}
	t.Setenv(sdkpath.EnvVar, sdkDir)

	for _, kind := range []string{scaffold.KindBasic, scaffold.KindSandboxView} {
		t.Run(kind, func(t *testing.T) {
			id := "demo-" + kind
			dir := filepath.Join(t.TempDir(), id)
			opts := scaffold.Options{
				ID:          id,
				Name:        "演示插件",
				Description: "e2e 开箱自检",
				Version:     "0.0.1",
				Kind:        kind,
			}
			if err := scaffold.Generate(dir, opts); err != nil {
				t.Fatalf("init 失败：%v", err)
			}

			rep, err := validate.Validate(dir)
			if err != nil {
				t.Fatalf("validate 返回 fatal 错误：%v", err)
			}
			if !rep.OK() {
				for _, e := range rep.Errors {
					t.Errorf("validate ERROR %s: %s", e.Field, e.Reason)
				}
				t.Fatal("validate 未通过")
			}

			code, err := Test(dir)
			if err != nil {
				t.Fatalf("test 环境错误：%v", err)
			}
			if code != 0 {
				t.Fatalf("go test ./... 退出码 %d", code)
			}
		})
	}
}
