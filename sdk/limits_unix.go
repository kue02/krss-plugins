//go:build linux || darwin

package sdk

import "syscall"

// 插件进程自限的资源上限（保守值，避免误伤正常插件）。
const (
	// limitNoFile 打开文件描述符上限。
	limitNoFile uint64 = 1024
	// limitFileSize 单文件写入大小上限（64 MiB）。
	limitFileSize uint64 = 64 << 20
	// limitCPUSec 累计 CPU 时间上限（秒）。插件多为短任务，给宽松值。
	limitCPUSec uint64 = 300
	// limitAddressSpace 地址空间（虚拟内存）上限（2 GiB）。
	limitAddressSpace uint64 = 2 << 30
)

// applyProcessLimitsUnix 按 rlimit 收紧本进程资源；单项失败不阻断启动
// （受限环境下 rlimit 可能被宿主策略覆盖，记日志由宿主排障）。
func applyProcessLimitsUnix(remoteAccess bool) {
	_ = syscall.Setrlimit(syscall.RLIMIT_NOFILE, &syscall.Rlimit{Cur: limitNoFile, Max: limitNoFile})
	_ = syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: limitFileSize, Max: limitFileSize})
	if !remoteAccess {
		// 远程访问插件是长驻隧道进程：累计 CPU（300s）会把它误杀、地址空间（Linux 2 GiB）也不够嵌入
		// cloudflared / tsnet 用，这两项跳过；NOFILE / FSIZE / NPROC 仍收紧。
		_ = syscall.Setrlimit(syscall.RLIMIT_CPU, &syscall.Rlimit{Cur: limitCPUSec, Max: limitCPUSec})
		setAddressSpaceLimit()
	}
	setNprocLimit()
}
