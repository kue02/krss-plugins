//go:build !windows

package sdk

import (
	"runtime"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

// getRlimit 读回指定资源的 rlimit（封装平台签名）。
func getRlimit(t *testing.T, res int) syscall.Rlimit {
	t.Helper()
	var lim syscall.Rlimit
	require.NoError(t, syscall.Getrlimit(res, &lim))
	return lim
}

// TestApplyProcessLimits_ConstrainsResources 启动期自限真的生效：读回 rlimit Cur，
// 确认被收紧到 SDK 常量以内；测完恢复原值，避免影响同进程其它用例。
func TestApplyProcessLimits_ConstrainsResources(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 无 POSIX rlimit")
	}

	resources := []int{
		syscall.RLIMIT_NOFILE,
		syscall.RLIMIT_FSIZE,
		syscall.RLIMIT_CPU,
		syscall.RLIMIT_AS,
	}
	old := make(map[int]syscall.Rlimit, len(resources))
	for _, r := range resources {
		old[r] = getRlimit(t, r)
		defer func(r int, lim syscall.Rlimit) { _ = syscall.Setrlimit(r, &lim) }(r, old[r])
	}

	applyProcessLimits(false)

	noFile := getRlimit(t, syscall.RLIMIT_NOFILE)
	require.LessOrEqual(t, noFile.Cur, limitNoFile, "打开文件数收紧到 %d", limitNoFile)

	fileSize := getRlimit(t, syscall.RLIMIT_FSIZE)
	require.LessOrEqual(t, fileSize.Cur, limitFileSize, "单文件大小收紧到 %d", limitFileSize)

	cpu := getRlimit(t, syscall.RLIMIT_CPU)
	require.LessOrEqual(t, cpu.Cur, limitCPUSec, "CPU 时间收紧到 %d", limitCPUSec)

	if runtime.GOOS == "linux" {
		addrSpace := getRlimit(t, syscall.RLIMIT_AS)
		require.LessOrEqual(t, addrSpace.Cur, limitAddressSpace, "地址空间收紧到 %d", limitAddressSpace)
	}
}
