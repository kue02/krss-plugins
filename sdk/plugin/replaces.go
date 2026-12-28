package plugin

import "strings"

// 插件可替换（接管）的宿主核心设施词表。
//
// 「替换」指插件实现宿主原本自带的某条处理链路（如正文抽取），宿主在该链路的接管点把
// 调用权交给插件。声明 ≠ 授权：插件在 plugin.json / Meta 里 Replaces 只是申请，
// 必须用户在授权页显式同意（grant kind=replace）后才生效；未授权的声明不接管任何设施。
// 未声明 Replaces 的既有插件沿用旧行为，不被门禁拦。

// CoreReadability 正文抽取链路：插件实现 ReadabilityExtractor（MatchReadability / ExtractReadable），
// 宿主阅读模式抽取正文时按注册表顺序询问该插件。
const CoreReadability = "core.readability"

// replaceTargetSet 已知可替换设施的词表（内部用，对外通过 ReplaceTargets / IsValidReplaceTarget 暴露）。
var replaceTargetSet = map[string]bool{
	CoreReadability: true,
}

// ReplaceTargets 全部已知可替换的核心设施词表（排序无关，调用方需要排序自行处理）。
func ReplaceTargets() []string {
	out := make([]string, 0, len(replaceTargetSet))
	for target := range replaceTargetSet {
		out = append(out, target)
	}
	return out
}

// IsValidReplaceTarget target 是否是已知可替换设施词（先裁空白再判；空串 / 未知词返回 false）。
func IsValidReplaceTarget(target string) bool {
	return replaceTargetSet[strings.TrimSpace(target)]
}

// NormalizeReplaces 归一化声明的替换设施词：逐项裁空白、丢空串、按声明顺序去重。
// 未知词不会被剔除 —— 调用方需要用 IsValidReplaceTarget 自行拆成「已知 / 未知」两组，
// 未知词只在面板上提示，不可授权。
func NormalizeReplaces(raw []string) []string {
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, item := range raw {
		target := strings.TrimSpace(item)
		if target == "" || seen[target] {
			continue
		}
		seen[target] = true
		out = append(out, target)
	}
	return out
}

// SplitReplaces 把归一化后的声明拆成「已知可替换设施」与「未知词」两组，顺序保持声明顺序。
func SplitReplaces(raw []string) (valid, unknown []string) {
	for _, target := range NormalizeReplaces(raw) {
		if IsValidReplaceTarget(target) {
			valid = append(valid, target)
		} else {
			unknown = append(unknown, target)
		}
	}
	return valid, unknown
}
