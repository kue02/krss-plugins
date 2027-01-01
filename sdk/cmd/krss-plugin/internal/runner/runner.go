// Package runner 实现 `krss-plugin test`：在插件目录包装 `go test ./...`，
// 缺 go.mod / 缺 Go 工具链时给出作者引导。
package runner

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/kue02/krss/sdk/cmd/krss-plugin/internal/sdkpath"
)

// Test 在 dir 下执行 `go test ./...`，标准输出 / 错误透传；返回进程退出码。
// 返回的 error 只表示环境问题（找不到 go 工具链等）；测试本身失败走退出码。
func Test(dir string) (int, error) {
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		fmt.Fprintln(os.Stderr, "未找到 go.mod：先在插件目录执行 `go mod init <module>`，再 `go get github.com/kue02/krss/sdk` 引入 SDK。")
		return 1, nil
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		return 1, errors.New("找不到 go 工具链：请先安装 Go 并加入 PATH")
	}

	// 跑测试前确保依赖可解析：SDK 尚未发到代理，产物靠本地 replace 指向本机 sdk/ 目录；
	// 缺 replace / go.sum 时从定位到的 SDK 目录补齐，并 tidy 对齐间接依赖（离线缓存可满足）。
	if code, err := prepareDeps(dir, goBin); err != nil {
		return 1, err
	} else if code != 0 {
		return code, nil
	}

	cmd := exec.Command(goBin, "test", "./...")
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = os.Environ()

	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode(), nil
		}
		return 1, err
	}
	return 0, nil
}

// prepareDeps 在 `go test` 前补齐本地 SDK replace、go.sum，并跑 `go mod tidy` 对齐间接依赖。
// SDK 定位不到时不改动（交给 go test 自己按已发布版本 / 作者手写配置解析）。
// tidy 失败不阻断：交给后续 go test 报原始错误（作者可能需要联网补依赖）。
func prepareDeps(dir, goBin string) (int, error) {
	sdkDir, ok := sdkpath.Locate()
	if !ok {
		return 0, nil
	}

	modPath := filepath.Join(dir, "go.mod")
	raw, err := os.ReadFile(modPath)
	if err != nil {
		return 1, err
	}
	if !strings.Contains(string(raw), "replace github.com/kue02/krss/sdk") {
		block := fmt.Sprintf("\nreplace github.com/kue02/krss/sdk => %s\n", filepath.ToSlash(sdkDir))
		if err := os.WriteFile(modPath, append(raw, []byte(block)...), 0o644); err != nil {
			return 1, err
		}
	}

	sumPath := filepath.Join(dir, "go.sum")
	if _, err := os.Stat(sumPath); errors.Is(err, os.ErrNotExist) {
		if sumRaw, readErr := os.ReadFile(filepath.Join(sdkDir, "go.sum")); readErr == nil {
			_ = os.WriteFile(sumPath, sumRaw, 0o644)
		}
	}

	tidy := exec.Command(goBin, "mod", "tidy")
	tidy.Dir = dir
	tidy.Stdout = os.Stdout
	tidy.Stderr = os.Stderr
	tidy.Env = os.Environ()
	if err := tidy.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "提示：`go mod tidy` 未能对齐依赖（不影响继续跑测试）；若 go test 报缺依赖，请联网补依赖后重试。")
	}
	return 0, nil
}
