package sdk

// applyProcessLimits 在插件进程启动期自限资源（Unix rlimit，见 limits_unix.go）。
//
// 背景：Go 标准库 os/exec 不提供子进程 rlimit 钩子，宿主在不引入额外包装二进制 / CGO
// 的前提下无法对「任意第三方插件」强制资源上限；因此由 SDK 在进程启动时自限。
// 用本 SDK 编译的插件生效；基于旧版 SDK 编译的插件不受此限制，属残留边界（见
// docs/plugins/security.md）。
//
// remoteAccess = true（远程访问插件：实现 plugin.RemoteAccessProvider 或宿主注入
// KRSS_PLUGIN_REMOTE_ACCESS=1）时跳过累计 CPU 与地址空间两项自限 —— 长驻隧道进程会被
// RLIMIT_CPU 累计时间杀死，嵌入 cloudflared / tsnet 的大二进制虚拟内存也会超 2 GiB。
// NOFILE / FSIZE / NPROC 照旧收紧。
func applyProcessLimits(remoteAccess bool) {
	applyProcessLimitsUnix(remoteAccess)
}
