package sdkpath

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLocateFromWorkingDir(t *testing.T) {
	// go test 的 cwd 是本包目录，向上逐级找应命中当前仓库的 sdk/。
	dir, ok := Locate()
	if !ok {
		t.Skip("当前环境定位不到本机 SDK（离线 / 仓库外运行）")
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		t.Fatalf("定位到的 SDK 目录下没有 go.mod：%s", dir)
	}
	t.Logf("定位到 SDK 目录：%s", dir)
}

func TestLocateEnvOverrideStrict(t *testing.T) {
	sdkDir, ok := defaultLocate()
	if !ok {
		t.Skip("定位不到本机 SDK，跳过 env 覆盖正向用例")
	}

	// 环境变量指向合法 SDK 目录：优先命中它。
	t.Setenv(EnvVar, sdkDir)
	got, ok := Locate()
	if !ok || got != sdkDir {
		t.Fatalf("env 覆盖应命中 %s，得到 %s（ok=%v）", sdkDir, got, ok)
	}

	// 环境变量指向普通目录（go.mod 不是 SDK module）：严格失败，不回退。
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module other/thing\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvVar, tmp)
	if _, ok := Locate(); ok {
		t.Fatal("env 指向非 SDK 目录不应命中")
	}

	// 环境变量指向不存在的目录：严格失败。
	t.Setenv(EnvVar, filepath.Join(tmp, "no-such-dir"))
	if _, ok := Locate(); ok {
		t.Fatal("env 指向不存在目录不应命中")
	}
}

// defaultLocate 不走环境变量，直接从 cwd / 可执行文件位置找（用于夹具）。
func defaultLocate() (string, bool) {
	if wd, err := os.Getwd(); err == nil {
		if dir, ok := walkUp(wd); ok {
			return dir, true
		}
	}
	return "", false
}
