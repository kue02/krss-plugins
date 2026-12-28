//go:build linux

package sdk

import "syscall"

// rlimitNproc = Linux RLIMIT_NPROC（Go syscall 未导出该常量，取内核值 6）。
const rlimitNproc = 6

// limitNproc 进程 / 线程上限，与宿主侧 hostLimitNproc 对齐。
// RLIMIT_NPROC 按「真实 UID 名下全部进程」计费：压到 64 时共享 runner / 桌面用户已有
// 更多线程，Go 插件启动或建线程会 EAGAIN（newosproc fatal）；4096 保留粗上限同时避免误伤。
const limitNproc uint64 = 4096

// setNprocLimit 限制本进程可派生的进程数（Linux RLIMIT_NPROC）。
func setNprocLimit() {
	_ = syscall.Setrlimit(rlimitNproc, &syscall.Rlimit{Cur: limitNproc, Max: limitNproc})
}

// setAddressSpaceLimit 限制地址空间（Linux RLIMIT_AS，2 GiB）。
func setAddressSpaceLimit() {
	_ = syscall.Setrlimit(syscall.RLIMIT_AS, &syscall.Rlimit{Cur: limitAddressSpace, Max: limitAddressSpace})
}
