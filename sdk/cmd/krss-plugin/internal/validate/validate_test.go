package validate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const validManifest = `{
  "id": "demo-valid",
  "name": "演示插件",
  "version": "0.0.1",
  "transport": "http",
  "entrypoint": "./demo-valid",
  "sdkVersion": "0.1.8",
  "permissions": ["entries:read"],
  "contributions": [
    {"id": "hi", "surface": "entry.contextmenu", "action": "hi", "label": "打招呼", "selection": "single"}
  ]
}`

func makePlugin(t *testing.T, manifestJSON string, extraFiles map[string]string) *Report {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "demo-valid")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifestJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	// 入口默认给一个占位文件，避免 entrypoint 存在性报错干扰用例。
	if err := os.WriteFile(filepath.Join(dir, "demo-valid"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range extraFiles {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	report, err := Validate(dir)
	if err != nil {
		t.Fatalf("Validate 返回 fatal 错误：%v", err)
	}
	return report
}

func (r *Report) hasError(field, reasonContains string) bool {
	for _, e := range r.Errors {
		if e.Field == field && strings.Contains(e.Reason, reasonContains) {
			return true
		}
	}
	return false
}

func (r *Report) hasWarning(reasonContains string) bool {
	for _, w := range r.Warnings {
		if strings.Contains(w.Reason, reasonContains) {
			return true
		}
	}
	return false
}

func TestValidManifest(t *testing.T) {
	report := makePlugin(t, validManifest, nil)
	if !report.OK() {
		t.Fatalf("合法清单不应有错误：%+v", report.Errors)
	}
}

func TestMissingRequired(t *testing.T) {
	manifest := `{"id":"demo-valid","transport":"http","entrypoint":"./demo-valid"}`
	report := makePlugin(t, manifest, nil)
	for _, field := range []string{"name", "version"} {
		if !report.hasError(field, "必填项缺失") {
			t.Errorf("缺 %s 应报错", field)
		}
	}
}

func TestBadSemver(t *testing.T) {
	manifest := `{"id":"demo-valid","name":"X","version":"v1.2","entrypoint":"./demo-valid","sdkVersion":"latest"}`
	report := makePlugin(t, manifest, nil)
	if !report.hasError("version", "SemVer") {
		t.Errorf("version 非法应报错：%+v", report.Errors)
	}
	if !report.hasError("sdkVersion", "SemVer") {
		t.Errorf("sdkVersion 非法应报错：%+v", report.Errors)
	}
}

func TestIDMismatchDir(t *testing.T) {
	// 目录名固定为 demo-valid，清单 id 写成别的。
	manifest := `{"id":"other-id","name":"X","version":"0.0.1","entrypoint":"./demo-valid"}`
	report := makePlugin(t, manifest, nil)
	if !report.hasError("id", "目录名") {
		t.Errorf("id 与目录名不一致应报错：%+v", report.Errors)
	}
}

func TestPermissionWords(t *testing.T) {
	manifest := `{
		"id": "demo-valid", "name": "X", "version": "0.0.1", "entrypoint": "./demo-valid",
		"permissions": ["entries:read", "fly:away", "entries:read"]
	}`
	report := makePlugin(t, manifest, nil)
	if !report.hasError("permissions", "fly:away") {
		t.Errorf("未知权限词应报错：%+v", report.Errors)
	}
	if !report.hasWarning("entries:read") {
		t.Errorf("重复权限词应给警告：%+v", report.Warnings)
	}
}

func TestEvents(t *testing.T) {
	manifest := `{
		"id": "demo-valid", "name": "X", "version": "0.0.1", "entrypoint": "./demo-valid",
		"events": ["entry.created", "entry.destroyed"]
	}`
	report := makePlugin(t, manifest, nil)
	if !report.hasError("events", "entry.destroyed") {
		t.Errorf("未知事件名应报错：%+v", report.Errors)
	}
}

func TestReplaces(t *testing.T) {
	manifest := `{
		"id": "demo-valid", "name": "X", "version": "0.0.1", "entrypoint": "./demo-valid",
		"replaces": ["core.readability", "core.timeline"]
	}`
	report := makePlugin(t, manifest, nil)
	if !report.hasError("replaces", "core.timeline") {
		t.Errorf("未知替换设施应报错：%+v", report.Errors)
	}
}

func TestIconRules(t *testing.T) {
	// https 外链放行。
	report := makePlugin(t, `{"id":"demo-valid","name":"X","version":"0.0.1","entrypoint":"./demo-valid","icon":"https://example.com/a.svg"}`, nil)
	if !report.OK() {
		t.Errorf("https 图标不应报错：%+v", report.Errors)
	}
	// 本地资产缺失 → 警告。
	report = makePlugin(t, `{"id":"demo-valid","name":"X","version":"0.0.1","entrypoint":"./demo-valid","icon":"assets/logo.png"}`, nil)
	if !report.hasWarning("assets/logo.png") {
		t.Errorf("缺失本地图标应给警告：%+v", report.Warnings)
	}
	// 穿越 / 坏 scheme / 坏扩展名 → 错误。
	for _, icon := range []string{"../secret.svg", "http://example.com/a.svg", "logo.exe", "data:x"} {
		report = makePlugin(t, `{"id":"demo-valid","name":"X","version":"0.0.1","entrypoint":"./demo-valid","icon":"`+icon+`"}`, nil)
		if !report.hasError("icon", icon) && !report.hasError("icon", "图标") {
			t.Errorf("图标 %q 应报错：%+v", icon, report.Errors)
		}
	}
}

func TestEntrypointMissing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "demo-valid")
	_ = os.MkdirAll(dir, 0o755)
	manifest := `{"id":"demo-valid","name":"X","version":"0.0.1","entrypoint":"./nope"}`
	_ = os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644)
	report, err := Validate(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !report.hasWarning("nope") {
		t.Errorf("缺失入口应给警告：%+v", report.Warnings)
	}
}

func TestContributionRules(t *testing.T) {
	manifest := `{
		"id": "demo-valid", "name": "X", "version": "0.0.1", "entrypoint": "./demo-valid",
		"contributions": [
			{"id": "bad-surface", "surface": "some.where", "action": "hi"},
			{"id": "bad-refresh", "surface": "entry.contextmenu", "action": "hi", "refresh": ["settings"]},
			{"id": "no-action", "surface": "entry.contextmenu"}
		]
	}`
	report := makePlugin(t, manifest, nil)
	if !report.hasError("contributions[0].surface", "some.where") {
		t.Errorf("未知挂点应报错：%+v", report.Errors)
	}
	if !report.hasError("contributions[1].refresh", "settings") {
		t.Errorf("未知 refresh 应报错：%+v", report.Errors)
	}
	if !report.hasError("contributions[2].action", "action") {
		t.Errorf("缺 action 应报错：%+v", report.Errors)
	}
}

func TestPageRequiresUICustom(t *testing.T) {
	manifest := `{
		"id": "demo-valid", "name": "X", "version": "0.0.1", "entrypoint": "./demo-valid",
		"contributions": [
			{"id": "panel", "surface": "entry.detail.footer", "page": "index.html"}
		]
	}`
	report := makePlugin(t, manifest, map[string]string{"ui/index.html": "<html></html>"})
	if !report.hasError("contributions[0].page", "ui:custom") {
		t.Errorf("page 缺 ui:custom 应报错：%+v", report.Errors)
	}
}

func TestViewRules(t *testing.T) {
	manifest := `{
		"id": "demo-valid", "name": "X", "version": "0.0.1", "entrypoint": "./demo-valid",
		"permissions": ["ui:custom"],
		"views": [
			{"id": "v1", "label": "自绘", "kind": "custom", "entry": "index.html"},
			{"id": "v2", "label": "坏种类", "kind": "iframe"}
		]
	}`
	report := makePlugin(t, manifest, map[string]string{"ui/index.html": "<html></html>"})
	if !report.hasError("views[1].kind", "iframe") {
		t.Errorf("未知 kind 应报错：%+v", report.Errors)
	}

	// custom 视图缺 ui:custom。
	manifest = `{
		"id": "demo-valid", "name": "X", "version": "0.0.1", "entrypoint": "./demo-valid",
		"views": [{"id": "v1", "label": "自绘", "kind": "custom", "entry": "index.html"}]
	}`
	report = makePlugin(t, manifest, nil)
	if !report.hasError("views[0].kind", "ui:custom") {
		t.Errorf("custom 视图缺 ui:custom 应报错：%+v", report.Errors)
	}
}

func TestAreaDropped(t *testing.T) {
	manifest := `{
		"id": "demo-valid", "name": "X", "version": "0.0.1", "entrypoint": "./demo-valid",
		"areas": [
			{"id": "a1", "area": "entry.contextmenu", "action": "hi", "title": "入口"}
		]
	}`
	report := makePlugin(t, manifest, nil)
	if len(report.Errors) == 0 {
		t.Errorf("缺 requirePermissions 的统一形状贡献应被报为会被丢弃：%+v", report.Errors)
	}
}

func TestI18n(t *testing.T) {
	manifest := `{
		"id": "demo-valid", "name": "X", "version": "0.0.1", "entrypoint": "./demo-valid",
		"i18n": {"zh": {"a": "甲"}, "en": {}}
	}`
	report := makePlugin(t, manifest, nil)
	if !report.hasError("i18n", "en") {
		t.Errorf("缺 en 字典应报错：%+v", report.Errors)
	}
}

func TestDependencies(t *testing.T) {
	manifest := `{
		"id": "demo-valid", "name": "X", "version": "0.0.1", "entrypoint": "./demo-valid",
		"dependencies": [
			{"id": "demo-valid", "minVersion": "1.2.0"},
			{"id": "other", "minVersion": "latest"}
		]
	}`
	report := makePlugin(t, manifest, nil)
	if !report.hasError("dependencies.demo-valid", "自己") {
		t.Errorf("自依赖应报错：%+v", report.Errors)
	}
	if !report.hasError("dependencies.other.minVersion", "SemVer") {
		t.Errorf("坏 minVersion 应报错：%+v", report.Errors)
	}
}

func TestProvidesRules(t *testing.T) {
	// 内置词 + 本插件命名空间的自定义 key：合规。
	report := makePlugin(t, `{
		"id": "demo-valid", "name": "X", "version": "0.0.1", "entrypoint": "./demo-valid",
		"provides": ["theme.write", "demo-valid.notify"]
	}`, nil)
	if !report.OK() {
		t.Errorf("内置词 + 本插件命名空间自定义 key 不应报错：%+v", report.Errors)
	}

	// 别的插件命名空间的自定义 key：报错。
	report = makePlugin(t, `{
		"id": "demo-valid", "name": "X", "version": "0.0.1", "entrypoint": "./demo-valid",
		"provides": ["other.notify"]
	}`, nil)
	if !report.hasError("provides", "命名空间") {
		t.Errorf("跨命名空间自定义 key 应报错：%+v", report.Errors)
	}

	// 既不是内置词、也不符合自定义 key 格式：报错。
	report = makePlugin(t, `{
		"id": "demo-valid", "name": "X", "version": "0.0.1", "entrypoint": "./demo-valid",
		"provides": ["theme.write!", "bark/notify"]
	}`, nil)
	if !report.hasError("provides", "自定义 key") {
		t.Errorf("非法能力 key 应报错：%+v", report.Errors)
	}

	// 空白 key 报错；重复声明给警告。
	report = makePlugin(t, `{
		"id": "demo-valid", "name": "X", "version": "0.0.1", "entrypoint": "./demo-valid",
		"provides": ["", "demo-valid.a", "demo-valid.a"]
	}`, nil)
	if !report.hasError("provides", "空白") {
		t.Errorf("空白能力 key 应报错：%+v", report.Errors)
	}
	if !report.hasWarning("demo-valid.a") {
		t.Errorf("重复能力 key 应给警告：%+v", report.Warnings)
	}
}

func TestRoutes(t *testing.T) {
	manifest := `{
		"id": "demo-valid", "name": "X", "version": "0.0.1", "entrypoint": "./demo-valid",
		"publicRoutes": [{"prefix": "/share"}],
		"apiRoutes": [{"prefix": "/api/x"}]
	}`
	report := makePlugin(t, manifest, nil)
	if !report.hasError("publicRoutes[0].prefix", "public:http") {
		t.Errorf("publicRoutes 缺 public:http 应报错：%+v", report.Errors)
	}
	if !report.hasError("apiRoutes[0].prefix", "api:http") {
		t.Errorf("apiRoutes 缺 api:http 应报错：%+v", report.Errors)
	}

	manifest = `{
		"id": "demo-valid", "name": "X", "version": "0.0.1", "entrypoint": "./demo-valid",
		"permissions": ["public:http"],
		"publicRoutes": [{"prefix": "share"}, {"prefix": "/"}]
	}`
	report = makePlugin(t, manifest, nil)
	if !report.hasError("publicRoutes[0].prefix", "不合法") {
		t.Errorf("坏前缀应报错：%+v", report.Errors)
	}
	if !report.hasError("publicRoutes[1].prefix", "不合法") {
		t.Errorf("根前缀应报错：%+v", report.Errors)
	}
}
