//go:build !windows && !linux && !darwin

package sdk

// 非 Windows / Linux / Darwin 的其余平台：rlimit 常量与行为差异未逐一验证，
// 本批不设资源上限（残留边界见 docs/plugins/security.md）。
func applyProcessLimitsUnix(bool) {}
func setNprocLimit()           {}
func setAddressSpaceLimit()   {}
