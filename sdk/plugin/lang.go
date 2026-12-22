package plugin

import "strings"

// 插件 i18n（K0 · F1）：宿主下发插件的 zh / en 字典，插件用同一套语言键。

// Langs 宿主支持的界面语言（插件字典按这两个键给；中英必须同步）。
var Langs = []string{"zh", "en"}

// IsLang 这个语言键宿主导不支持。
func IsLang(lang string) bool {
	for _, item := range Langs {
		if item == lang {
			return true
		}
	}
	return false
}

// NormalizeLang 把任意语言标记（zh-CN / en-US / EN …）归一成 zh / en；
// 认不出来回空串，由调用方自己决定回落（插件一般回落到自己的默认语言）。
func NormalizeLang(lang string) string {
	lang = strings.ToLower(strings.TrimSpace(lang))
	switch {
	case lang == "zh" || strings.HasPrefix(lang, "zh-"):
		return "zh"
	case lang == "en" || strings.HasPrefix(lang, "en-"):
		return "en"
	default:
		return ""
	}
}
