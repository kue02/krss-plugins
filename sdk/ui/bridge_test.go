package ui

import (
	_ "embed"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// bridge.js 是插件页面**唯一**的运行时依赖（不给插件塞构建链），也是 SDK 与宿主协议的唯一真相源。
// 它是 .js 不是 .go —— 没有编译器看着，误删/改坏只会在用户打开插件视图时才炸。
// 所以这里用 go:embed 钉住三条：文件在、入口在、还是发给 window.parent。
//
//go:embed bridge.js
var bridgeJS string

// TestBridgeScript_Exists 文件必须真的在磁盘上，且不是空壳（注释 + API 一起 >1KB）。
// embed 只能证明「构建时在」，os.Stat 另外防「有人把它改成 0 字节」。
func TestBridgeScript_Exists(t *testing.T) {
	info, err := os.Stat("bridge.js")
	if err != nil {
		t.Fatalf("bridge.js 必须放在 sdk/ui/ 下（插件页面靠 ./bridge.js 引）：%v", err)
	}
	if info.Size() == 0 {
		t.Fatal("bridge.js 是空文件")
	}
	if len(bridgeJS) < 1000 {
		t.Fatalf("bridge.js 只有 %d 字节，像是被截断了（完整版约 150 行）", len(bridgeJS))
	}
}

// TestBridgeScript_ExposesWindowKrss 插件页面只认 `window.krss` 这个入口；
// 改名等于把所有插件页一并改坏。
func TestBridgeScript_ExposesWindowKrss(t *testing.T) {
	if !strings.Contains(bridgeJS, "window.krss") {
		t.Fatal(`bridge.js 必须挂在 window.krss 上（插件页面按这个入口调用）`)
	}
	for _, name := range []string{"onInit", "onEvent", "ready", "theme", "close"} {
		if !strings.Contains(bridgeJS, name) {
			t.Fatalf("bridge.js 缺入口 %s（见 sdk/ui/bridge.js 的对外契约）", name)
		}
	}
}

// TestBridgeScript_PostsToParentWithWildcard 沙箱 iframe 的 origin 是 opaque，
// 宿主认不出来、也没法给出具体 origin，所以目标只能是 "*"；且必须只发 window.parent
// （发 top / 广播等于把插件数据递给别的窗口）。
func TestBridgeScript_PostsToParentWithWildcard(t *testing.T) {
	if !strings.Contains(bridgeJS, "window.parent.postMessage(") {
		t.Fatal(`bridge.js 必须用 window.parent.postMessage( 发消息（不是 top、不是广播）`)
	}
	if !strings.Contains(bridgeJS, `"*"`) {
		t.Fatal(`bridge.js 的 postMessage 目标 origin 必须是 "*"（opaque origin 下唯一可行值）`)
	}
	if strings.Contains(bridgeJS, "top.postMessage") {
		t.Fatal("bridge.js 不许往 top 发（宿主可能是被嵌的）")
	}
}

// TestBridgeScript_PageModalCloseAndContext 页面模态框：插件可请求宿主关闭，host:init 文档口径带 context。
func TestBridgeScript_PageModalCloseAndContext(t *testing.T) {
	for _, token := range []string{
		"plugin:ui.close",
		"close: function",
		"host:init                         {version, pluginId, permissions, locale, theme, entry?, feed?, view?, context?}",
	} {
		if !strings.Contains(bridgeJS, token) {
			t.Fatalf("bridge.js 的页面模态框支持缺 %q", token)
		}
	}
}

// TestBridgeScript_CredentialsNamespace 站点共享凭证的桥接协议（契约 v2）：
// 插件发 plugin:credentials.get|set，宿主回 host:credentials.result，入口是 krss.credentials。
func TestBridgeScript_CredentialsNamespace(t *testing.T) {
	for _, token := range []string{
		"plugin:credentials.get",
		"plugin:credentials.set",
		"host:credentials.result",
		"credentials:",
	} {
		if !strings.Contains(bridgeJS, token) {
			t.Fatalf("bridge.js 的站点凭证桥接缺 %q", token)
		}
	}
}

// TestBridgeScript_IsVersion2 bridge v2 与宿主 BRIDGE_VERSION 对齐；版本号写在源里，
// 两边靠人对齐，测试钉住「别悄悄退回 1」。
func TestBridgeScript_IsVersion2(t *testing.T) {
	if !strings.Contains(bridgeJS, "var VERSION = 2") {
		t.Fatal("bridge.js 的协议版本必须是 2（与宿主 BRIDGE_VERSION 对齐）")
	}
}

// TestBridgeScript_AppliesTheme 契约 v2 §6.3：host:init / host:theme 的 theme 要逐项
// document.documentElement.style.setProperty 落到插件页上，并支持 onTheme 回调。
// 这条钉住「已确认缺陷」：早期版本收了 theme 只存不发，插件页拿不到宿主配色。
func TestBridgeScript_AppliesTheme(t *testing.T) {
	for _, token := range []string{
		"document.documentElement",
		"style.setProperty(",
		"host:theme",
		"onTheme",
	} {
		if !strings.Contains(bridgeJS, token) {
			t.Fatalf("bridge.js 缺少主题注入相关 token %q（契约 v2 §6.3）", token)
		}
	}
}

// TestBridgeScript_QueryNamespaces 契约 v2 §6.5 新增的四个只读/动作方法及其回执通道。
func TestBridgeScript_QueryNamespaces(t *testing.T) {
	for _, token := range []string{
		"plugin:entries.query",
		"host:entries.query.result",
		"plugin:feeds.list",
		"host:feeds.result",
		"plugin:panels.list",
		"host:panels.result",
		"plugin:actions.invoke",
		"host:actions.result",
		"entries:",
		"feeds:",
		"panels:",
		"actions:",
	} {
		if !strings.Contains(bridgeJS, token) {
			t.Fatalf("bridge.js 缺 %q（契约 v2 §6.5 的方法面）", token)
		}
	}
}

// TestBridgeScript_EntryStateWriteTokens 条目状态写入桥接：setRead / setStarred（entries:write），
// 回执复用既有 host:data.result 通道；navigate 的 settings 目标（打开宿主设置弹窗）。
func TestBridgeScript_EntryStateWriteTokens(t *testing.T) {
	for _, token := range []string{
		"plugin:entries.setRead",
		"plugin:entries.setStarred",
		"setRead: function",
		"setStarred: function",
		"options.settings === true",
	} {
		if !strings.Contains(bridgeJS, token) {
			t.Fatalf("bridge.js 缺条目状态写入 / 设置跳转 token %q", token)
		}
	}
}

// TestBridgeScript_CredentialsSiteTypeCheck 凭证的 site 必须是非空字符串：
// 非字符串在插件侧就本地抛错，不能 String() 化成 "[object Object]" 再发给宿主。
func TestBridgeScript_CredentialsSiteTypeCheck(t *testing.T) {
	for _, token := range []string{"requireSite", "site 必须是字符串"} {
		if !strings.Contains(bridgeJS, token) {
			t.Fatalf("bridge.js 缺 site 类型校验 %q", token)
		}
	}
}

// TestBridgeScript_LoginVerifyTokens 内嵌安全验证桥接：创建会话 / 续扫 / 回执通道。
func TestBridgeScript_LoginVerifyTokens(t *testing.T) {
	for _, token := range []string{
		"plugin:loginVerify.createSession",
		"plugin:loginVerify.resume",
		"host:loginVerify.result",
		"loginVerify:",
	} {
		if !strings.Contains(bridgeJS, token) {
			t.Fatalf("bridge.js 缺内嵌登录验证 token %q", token)
		}
	}
}

// TestBridgeScript_HostEffectsTokens 钉住宿主效果通用通道（apply/read）的命名空间与协议 token。
func TestBridgeScript_HostEffectsTokens(t *testing.T) {
	for _, token := range []string{
		"hostEffects:",
		"plugin:hostEffects.apply",
		"plugin:hostEffects.read",
		"host:hostEffects.result",
	} {
		if !strings.Contains(bridgeJS, token) {
			t.Fatalf("bridge.js 缺宿主效果 token %q", token)
		}
	}
}

// TestBridgeScript_HostEventThemeTokens 静态钉住 host:event 的主题分支：
// type==="theme" 时走共享的主题刷新（applyAndNotifyTheme），而不是只派发 eventHandlers。
func TestBridgeScript_HostEventThemeTokens(t *testing.T) {
	for _, token := range []string{
		`payload.type === "theme"`,
		"applyAndNotifyTheme",
		"host:event",
	} {
		if !strings.Contains(bridgeJS, token) {
			t.Fatalf("bridge.js 缺 host:event 主题刷新相关 token %q", token)
		}
	}
}

// bridgeHarnessJS 是 TestBridgeScript_BehavioralThemeFlow 跑的 JS 行为用例：在桩出来的
// window/document 环境里真加载 bridge.js，模拟宿主消息，断言主题与订阅者行为。
const bridgeHarnessJS = `
'use strict';
const fs = require('fs');
const assert = require('assert');
const code = fs.readFileSync(process.argv[2], 'utf8');

function makeEnv() {
  const listeners = {};
  const sent = [];
  const styleProps = {};
  const style = { setProperty: function (k, v) { styleProps[k] = v; } };
  const window = {
    parent: { postMessage: function (msg) { sent.push(msg); } },
    console: console,
    addEventListener: function (type, fn) { listeners[type] = fn; },
  };
  const document = { documentElement: { style: style } };
  const fn = new Function('window', 'document', 'console', code);
  fn(window, document, console);
  const krss = window.krss;
  function post(type, payload) {
    listeners.message({ source: window.parent, data: { type: type, payload: payload } });
  }
  return { krss: krss, post: post, sent: sent, styleProps: styleProps };
}

// A: host:event(theme) 刷新 themeValue/theme()、落 CSS 变量、回调 onTheme，并照常派发 onEvent
(function testHostEventTheme() {
  const env = makeEnv();
  const themeCalls = [];
  const eventCalls = [];
  env.krss.onEvent(function (p) { eventCalls.push(p); });
  env.post('host:init', { version: 2, theme: { '--a': '1' } });
  env.krss.onTheme(function (t) { themeCalls.push(t); });
  env.post('host:event', { type: 'theme', theme: { '--b': '2' }, locale: 'zh' });
  assert.deepStrictEqual(env.krss.theme(), { '--b': '2' });
  assert.strictEqual(env.styleProps['--b'], '2');
  assert.strictEqual(themeCalls.length, 2);
  assert.deepStrictEqual(themeCalls[1], { '--b': '2' });
  assert.strictEqual(eventCalls.length, 1);
  assert.strictEqual(eventCalls[0].type, 'theme');
})();

// B: 初始化后晚注册的 onTheme：先立即回调一次，后续主题变化也收得到
(function testLateOnTheme() {
  const env = makeEnv();
  env.post('host:init', { version: 2, theme: { '--x': '1' } });
  const aCalls = [];
  const bCalls = [];
  env.krss.onTheme(function (t) { aCalls.push(t); });
  assert.strictEqual(aCalls.length, 1);
  env.post('host:event', { type: 'theme', theme: { '--x': '2' } });
  assert.strictEqual(aCalls.length, 2);
  assert.deepStrictEqual(aCalls[1], { '--x': '2' });
  env.krss.onTheme(function (t) { bCalls.push(t); });
  assert.strictEqual(bCalls.length, 1);
  assert.deepStrictEqual(bCalls[0], { '--x': '2' });
  env.post('host:event', { type: 'theme', theme: { '--x': '3' } });
  assert.strictEqual(bCalls.length, 2);
  assert.deepStrictEqual(bCalls[1], { '--x': '3' });
  assert.strictEqual(aCalls.length, 3);
})();

// C: 非 theme 事件只走 eventHandlers，主题状态不变、onTheme 不被打扰
(function testNonThemeEvent() {
  const env = makeEnv();
  env.post('host:init', { version: 2, theme: { '--z': '1' } });
  const themeCalls = [];
  const eventCalls = [];
  env.krss.onTheme(function (t) { themeCalls.push(t); });
  env.krss.onEvent(function (p) { eventCalls.push(p); });
  env.post('host:event', { type: 'selection', entryId: 'e1' });
  assert.strictEqual(themeCalls.length, 1);
  assert.strictEqual(eventCalls.length, 1);
  assert.deepStrictEqual(eventCalls[0], { type: 'selection', entryId: 'e1' });
  assert.deepStrictEqual(env.krss.theme(), { '--z': '1' });
})();

// D: 旧 host:theme 路径不回归（{theme:{…}} 与直接 {变量名:值} 两种形状）
(function testLegacyHostTheme() {
  const env = makeEnv();
  env.post('host:init', { version: 2, theme: { '--p': '1' } });
  const calls = [];
  env.krss.onTheme(function (t) { calls.push(t); });
  env.post('host:theme', { theme: { '--p': '2' } });
  assert.deepStrictEqual(env.krss.theme(), { '--p': '2' });
  assert.strictEqual(calls.length, 2);
  env.post('host:theme', { '--p': '3' });
  assert.deepStrictEqual(env.krss.theme(), { '--p': '3' });
  assert.strictEqual(calls.length, 3);
})();

console.log('ALL OK');
`

// TestBridgeScript_BehavioralThemeFlow 用可用的 JS 运行时（node/bun）真跑一遍 bridge.js：
// 覆盖 host:event 主题刷新、onTheme 晚注册后续可达、非 theme 事件只走 eventHandlers、旧 host:theme 回归。
// 环境没有 node/bun 时跳过（不阻塞无 JS 运行时的环境）。
func TestBridgeScript_BehavioralThemeFlow(t *testing.T) {
	runtime, err := findJSRuntime()
	if err != nil {
		t.Skipf("未找到 JS 运行时（node/bun），跳过行为测试：%v", err)
	}

	harness := filepath.Join(t.TempDir(), "bridge_harness.js")
	if err := os.WriteFile(harness, []byte(bridgeHarnessJS), 0o644); err != nil {
		t.Fatalf("写出 JS 测试桩失败：%v", err)
	}
	bridgePath, err := filepath.Abs("bridge.js")
	if err != nil {
		t.Fatalf("定位 bridge.js 失败：%v", err)
	}

	cmd := exec.Command(runtime, harness, bridgePath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("JS 行为测试失败：%v\n%s", err, out)
	}
	if !strings.Contains(string(out), "ALL OK") {
		t.Fatalf("JS 行为测试未通过：\n%s", out)
	}
}

// findJSRuntime 在 PATH 里找可用的 JS 运行时，优先 node、其次 bun。
func findJSRuntime() (string, error) {
	for _, name := range []string{"node", "bun"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}
	return "", errors.New("node 或 bun 均不在 PATH")
}
