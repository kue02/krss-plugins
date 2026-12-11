// 插件沙箱界面的静态资源通道（56-24 的插件侧，56-26 落到 SDK）。
//
// 宿主把 `/api/plugins/<id>/ui/<rest>` 原样代理到插件进程的 `GET /ui/<rest>`
// （见 sdk/plugin/remote.go 的 UIAsset）。插件不必自己写 HTTP handler：
// 实现 `plugin.UIAssets` 返回一个 FS（一般 `//go:embed ui`）即可。
//
// bridge.js 例外：**永远发 SDK 内嵌的那份**（sdk/ui/bridge.js），插件目录里放同名文件也不生效。
// 它是插件与宿主协议的唯一真相源 —— 让每个插件各拷一份 150 行的胶水，等于让协议随插件版本漂。
package sdk

import (
	_ "embed"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

//go:embed ui/bridge.js
var bridgeJS []byte

//go:embed ui/plugin-ui.css
var pluginUICSS []byte

const bridgeJSName = "bridge.js"

// pluginUICSSName 是可选的基础样式表（契约 v2 §6.4）：和 bridge.js 一样永远发 SDK 内嵌那份，
// 插件目录里放同名文件也不生效，保证所有插件看到同一套基础类与基线。
const pluginUICSSName = "plugin-ui.css"

// PluginUICSS 返回 SDK 内嵌的 plugin-ui.css 字节（内置插件分支可直接直出，与 BridgeJS 同口径）。
func PluginUICSS() []byte { return pluginUICSS }

// PluginUI 按文件名取 SDK 内嵌的沙箱界面资源：bridge.js / plugin-ui.css 命中返回 true 与对应字节，
// 其它名字返回 false。宿主（内置与外部两条轨都要）在转发 /ui/<rest> 前先查这里，保证「这两份永远发 SDK 那份」。
func PluginUI(name string) ([]byte, bool) {
	switch name {
	case bridgeJSName:
		return bridgeJS, true
	case pluginUICSSName:
		return pluginUICSS, true
	default:
		return nil, false
	}
}

// BridgeJS 返回 SDK 内嵌的 bridge.js 字节。
//
// 内置插件不走本包的 uiAsset 特判（宿主用 http.FileServer 直读插件 embed.FS），
// 所以「插件页 <script src="./bridge.js">」会 404 —— 宿主在 internal/handler/plugin_handler.go
// 的内置插件分支里调用本函数把 bridge.js 直出，保证「bridge.js 永远发 SDK 那份」这条原则
// 对内置 / 外部两条轨一致（插件目录里放同名 bridge.js 也不生效）。
func BridgeJS() []byte { return bridgeJS }

// 命名说明：插件进程的 /ui/<rest> 一律经 PluginUI 预检，bridge.js / plugin-ui.css 由 SDK 直出；
// 宿主侧的转发（external 插件）与内置插件直读 FS 两处也各自调用 PluginUI，口径统一。

// uiAsset 服务一块插件界面资源。目录根与 index.html 是同一份（宿主那边也这么折，
// 否则相对资源会在 301 之后按新目录解析）。
func (s *server) uiAsset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/ui/")
	if rest == "" || rest == "index.html" {
		rest = "index.html"
	}
	if body, ok := PluginUI(rest); ok {
		writeAsset(w, contentTypeOf(rest), body)
		return
	}
	// 折叠 .. 的写法（../secret、a/../../b）一律 404：fs.ReadFile 也拒绝，但先在这里断掉
	// 「清理后变成另一个合法路径」这种（path.Clean 会把 /ui/../secret 折成 secret）。
	if clean := strings.TrimPrefix(path.Clean("/"+rest), "/"); clean != rest || rest == "" {
		http.NotFound(w, r)
		return
	}

	assets, ok := s.plugin.(plugin.UIAssets)
	if !ok {
		http.NotFound(w, r)
		return
	}
	fsys := assets.UIAssets()
	if fsys == nil {
		http.NotFound(w, r)
		return
	}
	body, err := fs.ReadFile(fsys, rest)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	writeAsset(w, contentTypeOf(rest), body)
}

// contentTypeOf 按扩展名给类型；认不出的按二进制流（宿主那边已 nosniff）。
func contentTypeOf(name string) string {
	if ext := path.Ext(name); ext != "" {
		if value := mime.TypeByExtension(ext); value != "" {
			return value
		}
	}
	return "application/octet-stream"
}

// writeAsset 统一三个头：类型、禁缓存（插件升级后页面立刻换新）、不再额外加 CSP
// （沙箱的 CSP 由宿主统一发，插件侧再发一份会互相打架）。
func writeAsset(w http.ResponseWriter, contentType string, body []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}
