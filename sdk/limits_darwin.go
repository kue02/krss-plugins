//go:build darwin

package sdk

// Darwin（macOS arm64）rlimit 实测结论（本机实验）：
//
//	RLIMIT_AS(5)     Setrlimit 返回 EINVAL，不可设；
//	RLIMIT_DATA(2)   Setrlimit 返回 EINVAL，不可设；
//	RLIMIT_RSS(6)    可设但内核不强制执行（限到 16 MiB 后继续分配 64 MiB 不被杀）；
//	RLIMIT_NPROC(7)  可设，但计数按「真实 UID 名下全部进程」系统统计：桌面用户已有数百
//	                  进程，Cur 压到 64 后第一次 fork 即 EAGAIN，等于禁用插件派生子进程，
//	                  误伤诚实插件，故不收紧。
//	RLIMIT_NOFILE / FSIZE / CPU 可设且生效。
//
// 地址空间 / 内存上限在 Darwin 不走 rlimit；宿主侧另有 RSS 采样 watchdog 兜底，残留边界
// 见 docs/plugins/security.md §2.4。

// setNprocLimit Darwin 的 RLIMIT_NPROC 按系统 UID 进程数计费，低 Cur 会立刻 EAGAIN，跳过。
func setNprocLimit() {}

// setAddressSpaceLimit Darwin 不可设 RLIMIT_AS/DATA，RSS 限幅也不被内核强制执行，跳过。
func setAddressSpaceLimit() {}
