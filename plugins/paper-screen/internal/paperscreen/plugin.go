// Package paperscreen 纸感屏幕插件：复刻 Papiro（https://github.com/jpdominguez/papiro）
// Screen 面板的色调语义，通过宿主通用整页效果能力 screen.write，把纸质观感应用到整个 Krss 界面。
package paperscreen

import (
	"embed"
	"encoding/json"
	"io/fs"

	"github.com/kue02/krss/sdk/plugin"
)

// PermissionScreenWrite 宿主整页效果权限词（screen.write）。
// SDK 权限词表尚未发版，先用字面量 + 注释；与宿主授权链路按字符串精确匹配。
const PermissionScreenWrite = "screen.write"

//go:embed all:ui
var uiFS embed.FS

// Manifest 与 plugin.json 对齐的形状。磁盘清单是外部插件的信任边界，这里只回显同一份。
type Manifest struct {
	ID             string                       `json:"id"`
	Name           string                       `json:"name"`
	Title          json.RawMessage              `json:"title"`
	Description    string                       `json:"description"`
	Version        string                       `json:"version"`
	Icon           string                       `json:"icon"`
	Transport      string                       `json:"transport"`
	Entrypoint     string                       `json:"entrypoint"`
	Autostart      bool                         `json:"autostart"`
	Capabilities   []string                     `json:"capabilities"`
	Permissions    []string                     `json:"permissions"`
	SDKVersion     string                       `json:"sdkVersion"`
	MinHostVersion string                       `json:"minHostVersion"`
	Areas          []plugin.AreaContribution    `json:"areas"`
	Contributions  []plugin.Contribution        `json:"contributions"`
	I18n           map[string]map[string]string `json:"i18n"`
	Publish        *bool                        `json:"publish"`
}

// New 从 plugin.json 字节构造插件实例；解析失败属于打包错误，直接 panic 早暴露。
func New(raw []byte) Plugin {
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		panic("paper-screen: plugin.json 解析失败: " + err.Error())
	}
	return Plugin{manifest: m}
}

// Plugin 纸感屏幕插件。
type Plugin struct {
	manifest Manifest
}

// 编译期断言：扩展点都在。
var (
	_ plugin.Plugin                    = Plugin{}
	_ plugin.AreaContributionsProvider = Plugin{}
	_ plugin.ContributionsProvider     = Plugin{}
	_ plugin.UIAssets                  = Plugin{}
	_ plugin.Invoker                   = openAction{}
)

// Meta 插件元信息，与 plugin.json 保持一致。
func (p Plugin) Meta() plugin.Meta {
	m := p.manifest
	return plugin.Meta{
		ID:             m.ID,
		Name:           m.Name,
		Title:          m.Title,
		Description:    m.Description,
		Version:        m.Version,
		Icon:           m.Icon,
		SDKVersion:     m.SDKVersion,
		MinHostVersion: m.MinHostVersion,
		Transport:      plugin.TransportHTTP,
		Permissions:    m.Permissions,
		I18n:           m.I18n,
	}
}

// Actions 开放纸感屏幕面板的动作。
func (p Plugin) Actions() []plugin.Action {
	return []plugin.Action{openAction{p: p}}
}

// SettingsSections 无（设置页内容走 settings.section 的沙箱面板贡献）。
func (p Plugin) SettingsSections() []plugin.SettingsSection { return nil }

// EntryProcessors 无。
func (p Plugin) EntryProcessors() []plugin.EntryProcessor { return nil }

// FetchClassifiers 无。
func (p Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// AreaContributions 外观页入口（回显 manifest 的 areas 声明）。
func (p Plugin) AreaContributions() []plugin.AreaContribution { return p.manifest.Areas }

// Contributions 设置插件卡片内的沙箱富面板（回显 manifest 的 contributions 声明）。
func (p Plugin) Contributions() []plugin.Contribution { return p.manifest.Contributions }

// UIAssets 返回去掉 ui/ 前缀的页面资源 FS（index.html / app.js / style.css）。
func (p Plugin) UIAssets() fs.FS {
	sub, err := fs.Sub(uiFS, "ui")
	if err != nil {
		// ui 目录是编译期 embed 的固定结构，Sub 失败只可能是代码写错，直接 panic 早暴露。
		panic("paper-screen: fs.Sub(ui): " + err.Error())
	}
	return sub
}

// text 查插件字典：当前语言 → zh → 键名本身。
func (p Plugin) text(lang, key string) string {
	return lookupT(p.manifest.I18n, lang, key)
}

// lookupT 字典查询的自由函数（测试与动作共用）。
func lookupT(dict map[string]map[string]string, lang, key string) string {
	if l := plugin.NormalizeLang(lang); l != "" {
		if d, ok := dict[l]; ok {
			if v, ok := d[key]; ok {
				return v
			}
		}
	}
	if d, ok := dict["zh"]; ok {
		if v, ok := d[key]; ok {
			return v
		}
	}
	return key
}
