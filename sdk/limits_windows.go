//go:build windows

package sdk

// applyProcessLimitsUnix Windows 无 POSIX rlimit；资源限制由 Job Object 等机制承接，
// 本轮未落地（残留边界见 docs/plugins/security.md）。
func applyProcessLimitsUnix(bool) {}
