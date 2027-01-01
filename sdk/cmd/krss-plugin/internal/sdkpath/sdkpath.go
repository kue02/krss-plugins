// Package sdkpath 定位本机 SDK 模块目录。
//
// SDK 尚未发布到 Go 代理时，脚手架生成的插件无法通过 `go get` 解析 SDK；
// init 与 test 包装据此给生成的 go.mod 写本地 `replace`、并复制 SDK 的 go.sum，
// 让产物在本机离线跑通 `go test ./...`。
package sdkpath

import (
	"os"
	"path/filepath"
	"strings"
)

// ModuleName SDK 模块路径（与 sdk/go.mod 的 module 指令一致）。
const ModuleName = "github.com/kue02/krss/sdk"

// EnvVar 指定 SDK 目录的环境变量名；优先级最高，便于 CI / 自定义目录布局。
const EnvVar = "KRSS_SDK_PATH"

// Locate 定位本机 SDK 目录，返回绝对路径。
//
// 查找优先级：环境变量 KRSS_SDK_PATH（一旦设置即严格生效，指向无效目录视为定位失败，
// 不再回退）→ 从当前工作目录向上逐级查找 → 从可执行文件位置向上逐级查找
// （`go run` 时可执行文件在临时目录，此路通常落空）。
// 找不到或目录下 go.mod 的 module 名与 SDK 不一致时返回 ("", false)。
func Locate() (string, bool) {
	if p := strings.TrimSpace(os.Getenv(EnvVar)); p != "" {
		if dir, ok := asSDKDir(p); ok {
			return dir, true
		}
		return "", false
	}
	if wd, err := os.Getwd(); err == nil {
		if dir, ok := walkUp(wd); ok {
			return dir, true
		}
	}
	if exe, err := os.Executable(); err == nil {
		if dir, ok := walkUp(filepath.Dir(exe)); ok {
			return dir, true
		}
	}
	return "", false
}

// walkUp 从 start 起逐级向上，找到第一个 go.mod module 名为 SDK 的目录。
func walkUp(start string) (string, bool) {
	dir := start
	for {
		if resolved, ok := asSDKDir(dir); ok {
			return resolved, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", false
}

// asSDKDir 校验 dir 下 go.mod 的 module 名等于 SDK 模块名；返回绝对路径。
func asSDKDir(dir string) (string, bool) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	raw, err := os.ReadFile(filepath.Join(abs, "go.mod"))
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "module ") {
			mod := strings.TrimSpace(strings.TrimPrefix(line, "module "))
			return abs, mod == ModuleName
		}
	}
	return "", false
}
