// Package validate 实现 `krss-plugin validate`：读取插件目录下的 plugin.json 做静态校验。
//
// 设计说明：本包不依赖插件进程 / 宿主运行时，只看磁盘清单。能复用 SDK 同源判定的（权限词、
// 事件名、替换设施、结果种类、areas 归一化、图标写法、refresh 名单、cli-json 清单）一律直接调 sdk/plugin。
package validate

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

// Issue 一条校验问题。
type Issue struct {
	File   string
	Field  string
	Reason string
}

// Report 校验结果：Errors 阻断（退出码非 0），Warnings 不阻断。
type Report struct {
	File     string
	Errors   []Issue
	Warnings []Issue
}

// OK 没有错误（警告不阻断）。
func (r Report) OK() bool { return len(r.Errors) == 0 }

func (r *Report) addError(field, reason string) {
	r.Errors = append(r.Errors, Issue{Field: field, Reason: reason})
}

func (r *Report) addWarning(field, reason string) {
	r.Warnings = append(r.Warnings, Issue{Field: field, Reason: reason})
}

// manifest 磁盘清单镜像（只覆盖静态校验关心的字段；未知字段原样忽略，保持前向兼容）。
type manifest struct {
	ID             string                       `json:"id"`
	Name           string                       `json:"name"`
	Description    string                       `json:"description"`
	Version        string                       `json:"version"`
	Icon           string                       `json:"icon"`
	Transport      string                       `json:"transport"`
	Entrypoint     string                       `json:"entrypoint"`
	Capabilities   []string                     `json:"capabilities"`
	Provides       []string                     `json:"provides"`
	Permissions    []string                     `json:"permissions"`
	Replaces       []string                     `json:"replaces"`
	Contributions  []plugin.Contribution        `json:"contributions"`
	Views          []plugin.View                `json:"views"`
	Areas          []plugin.AreaContribution    `json:"areas"`
	Events         []string                     `json:"events"`
	I18n           map[string]map[string]string `json:"i18n"`
	SDKVersion     string                       `json:"sdkVersion"`
	MinHostVersion string                       `json:"minHostVersion"`
	Network        *plugin.NetworkConfig        `json:"network"`
	Dependencies   []plugin.PluginDependency    `json:"dependencies"`
	PublicRoutes   []plugin.PublicRoute         `json:"publicRoutes"`
	APIRoutes      []plugin.APIRoute            `json:"apiRoutes"`
	CLI            *plugin.CliJSONSpec          `json:"cli"`
}

// 插件 id 字符集（与宿主 / conformance 同一口径）。
var pluginIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// semverPattern 宽松 SemVer 2.0.0：MAJOR.MINOR.PATCH[-pre][+build]，不带 v 前缀。
var semverPattern = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)

// panelSurfaces 可承载沙箱页（page）或声明式面板（panel）的挂点。
var panelSurfaces = map[string]bool{
	"entry.detail.footer":  true,
	"feed.edit":            true,
	"folder.edit":          true,
	"add-feed.source":      true,
	"reader.sidebar":       true,
	"entry.detail.sidebar": true,
	"settings.section":     true,
}

// Validate 校验 dir 下的 plugin.json。fatal error 只表示清单读不出来（目录缺失 / JSON 语法错之外）；
// 规则问题都进 Report。
func Validate(dir string) (*Report, error) {
	report := &Report{}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	manifestPath := filepath.Join(dir, "plugin.json")

	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return report, fmt.Errorf("未找到清单文件 %s", manifestPath)
		}
		return report, err
	}

	var m manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		report.addError("plugin.json", "JSON 语法不合法："+err.Error())
		return report, nil
	}

	report.File = manifestPath
	report.checkRequired(&m, dir)
	report.checkID(&m, dir)
	report.checkVersions(&m)
	report.checkPermissions(&m)
	report.checkProvides(&m)
	report.checkEvents(&m)
	report.checkReplaces(&m)
	report.checkManifestIcon("icon", m.Icon, dir)
	report.checkEntrypoint(&m, dir)
	report.checkTransport(&m)
	report.checkContributions(&m, dir)
	report.checkViews(&m, dir)
	report.checkAreas(&m, dir)
	report.checkI18n(&m)
	report.checkNetwork(&m)
	report.checkDependencies(&m)
	report.checkRoutes(&m)
	return report, nil
}

func (r *Report) checkRequired(m *manifest, dir string) {
	if strings.TrimSpace(m.ID) == "" {
		r.addError("id", "必填项缺失")
	}
	if strings.TrimSpace(m.Name) == "" {
		r.addError("name", "必填项缺失")
	}
	if strings.TrimSpace(m.Version) == "" {
		r.addError("version", "必填项缺失")
	}
	if strings.TrimSpace(m.Entrypoint) == "" {
		r.addError("entrypoint", "必填项缺失")
	}
}

func (r *Report) checkID(m *manifest, dir string) {
	if m.ID == "" {
		return
	}
	if !pluginIDPattern.MatchString(m.ID) {
		r.addError("id", "id 不合法：只允许字母数字与 . _ -，且以字母数字开头")
	}
	if base := filepath.Base(dir); base != m.ID {
		r.addError("id", fmt.Sprintf("id %q 与目录名 %q 不一致（宿主要求目录名等于 id）", m.ID, base))
	}
}

func (r *Report) checkVersions(m *manifest) {
	if m.Version != "" && !semverPattern.MatchString(m.Version) {
		r.addError("version", fmt.Sprintf("version %q 不是合法 SemVer（MAJOR.MINOR.PATCH[-pre][+build]）", m.Version))
	}
	if m.SDKVersion != "" && !semverPattern.MatchString(m.SDKVersion) {
		r.addError("sdkVersion", fmt.Sprintf("sdkVersion %q 不是合法 SemVer", m.SDKVersion))
	}
	if m.MinHostVersion != "" && !semverPattern.MatchString(m.MinHostVersion) {
		r.addError("minHostVersion", fmt.Sprintf("minHostVersion %q 不是合法 SemVer", m.MinHostVersion))
	}
}

func (r *Report) checkPermissions(m *manifest) {
	seen := make(map[string]bool, len(m.Permissions))
	for _, perm := range m.Permissions {
		word := strings.TrimSpace(perm)
		if word == "" {
			r.addError("permissions", "存在空白权限词")
			continue
		}
		if !plugin.IsValidPermission(word) {
			r.addError("permissions", fmt.Sprintf("权限词 %q 不是宿主能力词（词表：%s）", word, strings.Join(plugin.PermissionWords(), " / ")))
			continue
		}
		if seen[word] {
			r.addWarning("permissions", fmt.Sprintf("权限词 %q 重复声明", word))
		}
		seen[word] = true
	}
}

// checkProvides 校验 manifest.provides 声明的对外能力 key：内置词放行；
// 自定义 key（<pluginId>.<name>）必须格式合法且归属本插件命名空间。
// 判定口径与宿主 / conformance 的 checkProvides 同源（sdk/plugin）。
func (r *Report) checkProvides(m *manifest) {
	seen := make(map[string]bool, len(m.Provides))
	for _, raw := range m.Provides {
		key := strings.TrimSpace(raw)
		if key == "" {
			r.addError("provides", "存在空白能力 key")
			continue
		}
		if seen[key] {
			r.addWarning("provides", fmt.Sprintf("能力 key %q 重复声明", key))
		}
		seen[key] = true
		switch {
		case plugin.IsBuiltinCapabilityKey(key):
			// 内置词放行；是否在 permissions 里声明由权限规则那条轨检查。
		case plugin.IsCustomCapabilityKey(key):
			if !plugin.CustomCapabilityOwnedBy(m.ID, key) {
				r.addError("provides", fmt.Sprintf("自定义能力 key %q 不属于本插件命名空间 %q", key, m.ID))
			}
		default:
			r.addError("provides", fmt.Sprintf("能力 key %q 不是宿主内置词，也不是合法的自定义 key（<pluginId>.<name>）", key))
		}
	}
}

func (r *Report) checkEvents(m *manifest) {
	for _, ev := range m.Events {
		if !plugin.ValidEvent(ev) {
			r.addError("events", fmt.Sprintf("事件名 %q 不是已知宿主事件", ev))
		}
	}
}

func (r *Report) checkReplaces(m *manifest) {
	seen := make(map[string]bool, len(m.Replaces))
	for _, target := range m.Replaces {
		word := strings.TrimSpace(target)
		if word == "" {
			r.addError("replaces", "存在空白替换设施词")
			continue
		}
		if !plugin.IsValidReplaceTarget(word) {
			r.addError("replaces", fmt.Sprintf("替换设施 %q 未知（已知：%s）", word, strings.Join(plugin.ReplaceTargets(), " / ")))
			continue
		}
		if seen[word] {
			r.addWarning("replaces", fmt.Sprintf("替换设施 %q 重复声明", word))
		}
		seen[word] = true
	}
}

// checkManifestIcon 校验 manifest.icon：允许 https:// 网址或包内相对路径资产（规则同源 SDK）。
func (r *Report) checkManifestIcon(field, value, dir string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	switch {
	case strings.HasPrefix(value, "https://"):
		return
	case strings.HasPrefix(value, "http://"),
		strings.HasPrefix(value, "data:"),
		strings.HasPrefix(value, "file:"),
		strings.HasPrefix(value, "javascript:"),
		strings.HasPrefix(value, "//"):
		r.addError(field, fmt.Sprintf("图标 %q 只接受 https:// 网址或包内相对路径", value))
		return
	}
	if !plugin.IsIconAssetPath(value) {
		r.addError(field, fmt.Sprintf("图标 %q 不是合法的包内相对路径（扩展名限 %s，拒绝绝对路径与 .. 穿越）", value, strings.Join(plugin.IconAssetExtensions, "/")))
		return
	}
	r.checkIconAssetFile(field, value, dir)
}

// checkContribIcon 校验贡献图标：内置图标名（宿主 lucide 白名单语法）或包内相对路径资产（同源 SDK）。
func (r *Report) checkContribIcon(field, value, dir string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	if plugin.IsBuiltinIconNameSyntax(value) {
		return
	}
	if plugin.IsIconAssetPath(value) {
		r.checkIconAssetFile(field, value, dir)
		return
	}
	r.addError(field, fmt.Sprintf("图标 %q 既不是内置图标名语法，也不是合法的包内相对路径资产", value))
}

func (r *Report) checkIconAssetFile(field, value, dir string) {
	resolved, ok := safeJoin(dir, value)
	if !ok {
		r.addError(field, fmt.Sprintf("图标 %q 越出插件目录", value))
		return
	}
	if info, err := os.Stat(resolved); err != nil || info.IsDir() {
		r.addWarning(field, fmt.Sprintf("包内图标资产 %q 不存在（宿主将回退默认图标）", value))
	}
}

func (r *Report) checkEntrypoint(m *manifest, dir string) {
	if m.Entrypoint == "" {
		return
	}
	if strings.HasPrefix(m.Entrypoint, "../") || strings.Contains(m.Entrypoint, "/../") || filepath.IsAbs(m.Entrypoint) {
		r.addError("entrypoint", "entrypoint 不能是绝对路径或含 .. 穿越")
		return
	}
	resolved, ok := safeJoin(dir, m.Entrypoint)
	if !ok {
		r.addError("entrypoint", "entrypoint 越出插件目录")
		return
	}
	info, err := os.Stat(resolved)
	if err != nil {
		// 脚手架刚生成时尚未编译，入口二进制缺失视为警告（宿主安装时仍会再校验）；路径穿越类问题才是错误。
		r.addWarning("entrypoint", fmt.Sprintf("入口文件 %q 尚不存在（先 go build 编译）", m.Entrypoint))
		return
	}
	if info.IsDir() {
		r.addError("entrypoint", fmt.Sprintf("entrypoint %q 是目录，不是可执行文件", m.Entrypoint))
	}
}

func (r *Report) checkTransport(m *manifest) {
	switch m.Transport {
	case "", "http", "builtin":
	case plugin.TransportCLIJSON:
		if m.CLI == nil {
			r.addError("cli", "transport=cli-json 必须声明 cli 段")
			return
		}
		if _, err := plugin.NormalizeCliJSONSpec(m.CLI); err != nil {
			r.addError("cli", err.Error())
		}
	default:
		r.addError("transport", fmt.Sprintf("transport %q 不合法（只允许 http / builtin / cli-json）", m.Transport))
	}
}

func (r *Report) checkContributions(m *manifest, dir string) {
	surfaces := make(map[string]bool, len(plugin.Surfaces))
	for _, s := range plugin.Surfaces {
		surfaces[string(s)] = true
	}
	hasUICustom := hasPermission(m, plugin.PermissionUICustom)

	for i, c := range m.Contributions {
		field := fmt.Sprintf("contributions[%d]", i)
		if strings.TrimSpace(c.ID) == "" {
			r.addError(field+".id", "贡献 id 为空")
		}
		if !surfaces[string(c.Surface)] {
			r.addError(field+".surface", fmt.Sprintf("挂点 %q 不是已知界面位置", c.Surface))
		}
		for _, name := range c.Refresh {
			if !plugin.ValidRefreshTarget(name) {
				r.addError(field+".refresh", fmt.Sprintf("refresh 名 %q 不是已知缓存语义名（已知：%s）", name, strings.Join(plugin.RefreshTargets, " / ")))
			}
		}
		if c.Icon != "" {
			r.checkContribIcon(field+".icon", c.Icon, dir)
		}
		if c.Page != "" {
			if !panelSurfaces[string(c.Surface)] {
				r.addError(field+".page", fmt.Sprintf("page 富面板不能挂在 %q 挂点", c.Surface))
			}
			if !hasUICustom {
				r.addError(field+".page", "带 page 富面板必须声明 ui:custom 权限")
			}
			r.checkUIAsset(field+".page", c.Page, dir)
		} else if c.Panel {
			if strings.TrimSpace(c.Action) == "" {
				r.addError(field+".panel", "声明式面板贡献必须带 action")
			}
		} else if strings.TrimSpace(c.Action) == "" {
			r.addError(field+".action", "按钮类贡献必须带 action")
		}
	}
}

func (r *Report) checkViews(m *manifest, dir string) {
	hasUICustom := hasPermission(m, plugin.PermissionUICustom)
	for i, v := range m.Views {
		field := fmt.Sprintf("views[%d]", i)
		if strings.TrimSpace(v.ID) == "" {
			r.addError(field+".id", "视图 id 为空")
		}
		if strings.TrimSpace(v.Label) == "" {
			r.addError(field+".label", "视图 label 为空")
		}
		switch v.Kind {
		case plugin.ViewKindDeclarative, "":
		case plugin.ViewKindCustom:
			if !hasUICustom {
				r.addError(field+".kind", "kind=custom 视图必须声明 ui:custom 权限")
			}
		default:
			r.addError(field+".kind", fmt.Sprintf("视图 kind %q 不合法（declarative / custom）", v.Kind))
		}
		if v.Entry != "" {
			r.checkUIAsset(field+".entry", v.Entry, dir)
		}
	}
}

func (r *Report) checkAreas(m *manifest, dir string) {
	if len(m.Areas) == 0 {
		return
	}
	normalized := plugin.NormalizeAreaContributions(m.ID, m.Areas, m.Permissions)
	kept := make(map[string]bool, len(normalized))
	for _, item := range normalized {
		kept[plugin.AreaContributionID(m.ID, item.ID)] = true
	}
	for i, item := range m.Areas {
		field := fmt.Sprintf("areas[%d]", i)
		if !kept[plugin.AreaContributionID(m.ID, item.ID)] {
			r.addError(field, "该贡献会被宿主丢弃："+plugin.AreaContributionProblem(item))
		}
		for _, name := range item.Refresh {
			if !plugin.ValidRefreshTarget(name) {
				r.addError(field+".refresh", fmt.Sprintf("refresh 名 %q 不是已知缓存语义名（已知：%s）", name, strings.Join(plugin.RefreshTargets, " / ")))
			}
		}
		if item.Icon != "" {
			r.checkContribIcon(field+".icon", item.Icon, dir)
		}
	}
}

func (r *Report) checkI18n(m *manifest) {
	if m.I18n == nil {
		return
	}
	for _, lang := range plugin.Langs {
		if len(m.I18n[lang]) == 0 {
			r.addError("i18n", fmt.Sprintf("字典缺 %s 语言（中英必须同步）", lang))
		}
	}
	base := m.I18n["zh"]
	for lang, entries := range m.I18n {
		if lang == "zh" {
			continue
		}
		for key := range base {
			if _, ok := entries[key]; !ok {
				r.addError("i18n", fmt.Sprintf("字典 %s 缺键 %q（zh 有）", lang, key))
			}
		}
		for key := range entries {
			if _, ok := base[key]; !ok {
				r.addError("i18n", fmt.Sprintf("字典 zh 缺键 %q（%s 有）", key, lang))
			}
		}
	}
}

func (r *Report) checkNetwork(m *manifest) {
	if !hasPermission(m, plugin.PermissionNetwork) {
		return
	}
	if m.Network == nil || len(m.Network.Hosts) == 0 {
		r.addWarning("network", "声明了 network 权限，却没声明可代抓的域名（network.hosts）")
	}
}

func (r *Report) checkDependencies(m *manifest) {
	seen := make(map[string]bool, len(m.Dependencies))
	for _, dep := range m.Dependencies {
		field := "dependencies." + dep.ID
		if !pluginIDPattern.MatchString(dep.ID) {
			r.addError(field, "依赖 id 不合法")
		}
		if dep.ID == m.ID {
			r.addError(field, "插件不能依赖自己")
		}
		if seen[dep.ID] {
			r.addWarning(field, "依赖重复声明")
		}
		seen[dep.ID] = true
		if dep.MinVersion != "" && !semverPattern.MatchString(dep.MinVersion) {
			r.addError(field+".minVersion", fmt.Sprintf("minVersion %q 不是合法 SemVer", dep.MinVersion))
		}
	}
}

func (r *Report) checkRoutes(m *manifest) {
	for i, route := range m.PublicRoutes {
		field := fmt.Sprintf("publicRoutes[%d].prefix", i)
		if !validRoutePrefix(route.Prefix) {
			r.addError(field, fmt.Sprintf("路由前缀 %q 不合法", route.Prefix))
		}
		if !hasPermission(m, plugin.PermissionPublicHTTP) {
			r.addError(field, "声明 publicRoutes 必须授予 public:http 权限")
		}
	}
	for i, route := range m.APIRoutes {
		field := fmt.Sprintf("apiRoutes[%d].prefix", i)
		if !validRoutePrefix(route.Prefix) {
			r.addError(field, fmt.Sprintf("路由前缀 %q 不合法", route.Prefix))
		}
		if !hasPermission(m, plugin.PermissionAPIHTTP) {
			r.addError(field, "声明 apiRoutes 必须授予 api:http 权限")
		}
	}
}

// checkUIAsset 校验沙箱页 / 视图入口资产：相对插件 ui/ 目录的路径与存在性。
func (r *Report) checkUIAsset(field, value, dir string) {
	r.checkAsset(field, value, filepath.Join(dir, "ui"))
}

// checkAsset 校验包内资产路径：写法与存在性。
func (r *Report) checkAsset(field, value, root string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	if filepath.IsAbs(value) || strings.HasPrefix(value, "../") || strings.Contains(value, "/../") {
		r.addError(field, fmt.Sprintf("资产路径 %q 不能是绝对路径或含 .. 穿越", value))
		return
	}
	resolved, ok := safeJoin(root, value)
	if !ok {
		r.addError(field, fmt.Sprintf("资产路径 %q 越出插件目录", value))
		return
	}
	if info, err := os.Stat(resolved); err != nil || info.IsDir() {
		r.addError(field, fmt.Sprintf("资产文件 %q 不存在", value))
	}
}

func hasPermission(m *manifest, word string) bool {
	for _, perm := range m.Permissions {
		if strings.TrimSpace(perm) == word {
			return true
		}
	}
	return false
}

// validRoutePrefix 路由前缀基础语法校验（与宿主注册校验同口径的子集）。
func validRoutePrefix(prefix string) bool {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" || prefix == "/" || !strings.HasPrefix(prefix, "/") {
		return false
	}
	if strings.HasSuffix(prefix, "/") || strings.Contains(prefix, "//") {
		return false
	}
	for _, seg := range strings.Split(strings.TrimPrefix(prefix, "/"), "/") {
		if seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

// safeJoin 把 rel 拼到 dir 下并清洗；越出 dir 时 ok=false。
func safeJoin(dir, rel string) (string, bool) {
	clean := filepath.Clean(filepath.Join(dir, rel))
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	absClean, err := filepath.Abs(clean)
	if err != nil {
		return "", false
	}
	if absClean != absDir && !strings.HasPrefix(absClean, absDir+string(os.PathSeparator)) {
		return "", false
	}
	return absClean, true
}
