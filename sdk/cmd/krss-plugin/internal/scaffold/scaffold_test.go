package scaffold

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kue02/krss/sdk/cmd/krss-plugin/internal/sdkpath"
)

func writeAll(t *testing.T, dir string, opts Options) {
	t.Helper()
	if err := Generate(dir, opts); err != nil {
		t.Fatalf("Generate 失败：%v", err)
	}
}

func TestGenerateBasic(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "demo-basic")
	writeAll(t, dir, Options{
		ID:          "demo-basic",
		Name:        "演示插件",
		Description: "一个最小示例",
		Version:     "0.0.1",
		Kind:        KindBasic,
	})

	expected := []string{
		"plugin.json", "main.go", "main_test.go", "go.mod", "README.md", ".gitignore",
	}
	for _, name := range expected {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("缺少产物 %s：%v", name, err)
		}
	}

	raw, err := os.ReadFile(filepath.Join(dir, "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest["id"] != "demo-basic" || manifest["name"] != "演示插件" {
		t.Errorf("plugin.json 替换不正确：%s", raw)
	}

	goMod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(goMod), "module demo-basic") {
		t.Errorf("go.mod module 名不正确：%s", goMod)
	}
	assertLocalReplace(t, dir)

	mainGo, err := os.ReadFile(filepath.Join(dir, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mainGo), "const pluginID = \"demo-basic\"") {
		t.Errorf("main.go id 未替换：%s", mainGo)
	}
}

func TestGenerateSandboxView(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "demo-view")
	writeAll(t, dir, Options{
		ID:          "demo-view",
		Name:        "自绘视图",
		Description: "沙箱页面示例",
		Version:     "0.0.2",
		Kind:        KindSandboxView,
	})

	for _, name := range []string{"plugin.json", "main.go", "main_test.go", "go.mod", "ui/index.html"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("缺少产物 %s：%v", name, err)
		}
	}

	raw, _ := os.ReadFile(filepath.Join(dir, "plugin.json"))
	var manifest map[string]any
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	perms, _ := manifest["permissions"].([]any)
	if len(perms) != 1 || perms[0] != "ui:custom" {
		t.Errorf("sandbox-view 模板权限不正确：%s", raw)
	}

	assertLocalReplace(t, dir)
	index, _ := os.ReadFile(filepath.Join(dir, "ui/index.html"))
	if !strings.Contains(string(index), "krss.onInit") {
		t.Errorf("沙箱页面未包含 onInit 示例：%s", index)
	}
}

// assertLocalReplace 校验产物 go.mod 写入了本机 SDK replace，且 go.sum 已从 SDK 复制。
// 本机定位不到 SDK 时跳过（作者环境自行 go mod tidy 的场景）。
func assertLocalReplace(t *testing.T, dir string) {
	t.Helper()
	sdkDir, ok := sdkpath.Locate()
	if !ok {
		t.Log("本机 SDK 定位不到，跳过 replace / go.sum 断言")
		return
	}
	goMod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	want := "replace github.com/kue02/krss/sdk => " + filepath.ToSlash(sdkDir)
	if !strings.Contains(string(goMod), want) {
		t.Errorf("go.mod 未写入本机 SDK replace：\n%s", goMod)
	}
	sumRaw, err := os.ReadFile(filepath.Join(dir, "go.sum"))
	if err != nil {
		t.Errorf("产物 go.sum 未从 SDK 复制：%v", err)
	} else if !strings.Contains(string(sumRaw), "testify v1.12.1") {
		t.Errorf("go.sum 缺 testify 条目：\n%s", sumRaw)
	}
}

func TestGenerateRefusesExistingNonEmpty(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "existing.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := Generate(dir, Options{ID: "x", Name: "X", Kind: KindBasic, Version: "0.0.1"})
	if err == nil {
		t.Fatal("非空目录未加 --force 应报错")
	}
	if !strings.Contains(err.Error(), "--force") {
		t.Errorf("错误信息应提示 --force：%v", err)
	}
}

func TestGenerateForceOverwrites(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "existing.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := Generate(dir, Options{ID: "demo-force", Name: "X", Kind: KindBasic, Version: "0.0.1", Force: true})
	if err != nil {
		t.Fatalf("--force 生成失败：%v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "plugin.json")); err != nil {
		t.Fatalf("生成产物缺失：%v", err)
	}
}

func TestGenerateInvalidOptions(t *testing.T) {
	cases := []Options{
		{ID: "1bad", Name: "X", Kind: KindBasic},
		{ID: "good-id", Name: "", Kind: KindBasic},
		{ID: "good-id", Name: "X", Kind: "nope"},
		{ID: "good-id", Name: "X", Kind: KindBasic, Version: ""},
	}
	for i, opts := range cases {
		if err := Generate(filepath.Join(t.TempDir(), "p"), opts); err == nil {
			t.Errorf("用例 %d 应报错", i)
		}
	}
}
