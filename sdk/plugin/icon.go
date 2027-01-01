package plugin

import (
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// 图标引用的两种写法（契约单一出处，后端校验 / 前端渲染 / 契约测试同源）：
//  1. 内置图标名：lucide 名单语法（小写字母数字开头，允许连字符）；具体名字是否在宿主白名单
//     由前端渲染层回退，SDK 不做白名单判定；
//  2. 插件包内相对路径图片：如 "icons/bilibili.svg" / "assets/logo.png"，扩展名限下表集合，
//     拒绝外链 URL、绝对路径、`..` 穿越与反斜杠路径。

// IconAssetExtensions 包内资产图标允许的扩展名（顺序与后端 pluginIconContentTypes 一致）。
var IconAssetExtensions = []string{".svg", ".png", ".jpg", ".jpeg", ".webp", ".gif", ".ico", ".avif"}

// maxIconAssetPathLength 包内资产路径长度上限（字符数；含扩展名）。
const maxIconAssetPathLength = 512

var builtinIconNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// IsIconAssetPath 判断 raw 是否为合法的插件包内相对路径图标资产：
//   - 去空白后非空、长度 ≤ 512；
//   - 不含 `://`、不以 `/` 或 `\` 开头、不含反斜杠；
//   - 不含空白与控制字符；
//   - 扩展名（小写）在 IconAssetExtensions；
//   - 按 `/` 切分后没有空段与 `..` 段（`.` 段按 Clean 等价规则放行）。
func IsIconAssetPath(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxIconAssetPathLength {
		return false
	}
	if strings.Contains(raw, "://") {
		return false
	}
	if strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "\\") {
		return false
	}
	if strings.Contains(raw, "\\") {
		return false
	}
	if strings.ContainsAny(raw, " \t\r\n") {
		return false
	}
	for _, r := range raw {
		if unicode.IsControl(r) {
			return false
		}
	}
	ext := strings.ToLower(filepath.Ext(raw))
	if ext == "" {
		return false
	}
	extOK := false
	for _, allowed := range IconAssetExtensions {
		if ext == allowed {
			extOK = true
			break
		}
	}
	if !extOK {
		return false
	}
	for _, part := range strings.Split(raw, "/") {
		if part == "" || part == ".." {
			return false
		}
	}
	return true
}

// IsBuiltinIconNameSyntax 判断 raw 是否为合法的内置图标名语法（lucide 名单语法；
// 未知名字由前端渲染层回退，不在此判定白名单）。
func IsBuiltinIconNameSyntax(raw string) bool {
	return builtinIconNamePattern.MatchString(strings.TrimSpace(raw))
}

// IsValidIconReference 判断 raw 是不是合法的图标引用写法（包内资产路径或内置图标名）。
func IsValidIconReference(raw string) bool {
	return IsIconAssetPath(raw) || IsBuiltinIconNameSyntax(raw)
}
