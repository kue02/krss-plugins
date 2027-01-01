package plugin

import (
	"regexp"
	"strings"
)

// 自定义命名空间能力 key（H 批：能力派发正式化）。
//
// 内置能力词（theme.write / sync.source / …）按**宿主设施**命名，词表由宿主维护；
// 插件自己实现的、宿主没有对应设施的能力，用自己的命名空间对外派发，形如：
//
//	<pluginId>.<localName>   例：bark.notify、bilibili.fetch-thread
//
// 两条轨共存、互不冲突：派发入口先认内置词，认不出再按自定义 key 解析命名空间。

// customCapabilityKeyMaxLength 自定义 key 总长上限（含命名空间分隔点）。
const customCapabilityKeyMaxLength = 64

// customCapabilityNamePattern 局部名允许的字符集：字母数字开头，可含 . _ -。
// 与插件 id 的字符集同源（conformance.pluginIDPattern），不允许冒号、空格、斜杠、控制字符。
var customCapabilityNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// customCapabilityKeyPattern 整条自定义 key：两段式，两段字符集同上。
var customCapabilityKeyPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*\.[A-Za-z0-9][A-Za-z0-9._-]*$`)

// IsBuiltinCapabilityKey 是不是宿主内置能力词（含可派发的 13 词与两个内部固定时机 key）。
// 内部 key（entry.process / render.decorate）由宿主在固定时机调用，不经通用派发入口；
// 这里单列出来是为了避免它们被误判成自定义命名空间 key。
func IsBuiltinCapabilityKey(key string) bool {
	if IsCapabilityWord(key) {
		return true
	}
	switch key {
	case CapabilityKeyEntryProcess, CapabilityKeyRenderDecorate:
		return true
	}
	return false
}

// IsCustomCapabilityKey 是不是一个格式合法的自定义能力 key（不校验归属哪个插件）。
func IsCustomCapabilityKey(key string) bool {
	pluginID, name, ok := ParseCustomCapabilityKey(key)
	if !ok {
		return false
	}
	return pluginID != "" && name != ""
}

// ParseCustomCapabilityKey 把自定义 key 拆成插件 id 与局部名。
// 分隔点取**第一个** "."：插件 id 在前，局部名在后（局部名内部允许再含 . _ -）。
// 格式不合法（空串 / 无分隔点 / 非法字符 / 超长 / 内置词冲突）时 ok=false。
func ParseCustomCapabilityKey(key string) (pluginID, name string, ok bool) {
	key = strings.TrimSpace(key)
	if key == "" || len(key) > customCapabilityKeyMaxLength {
		return "", "", false
	}
	if IsBuiltinCapabilityKey(key) {
		return "", "", false
	}
	if !customCapabilityKeyPattern.MatchString(key) {
		return "", "", false
	}
	dot := strings.IndexByte(key, '.')
	if dot <= 0 || dot == len(key)-1 {
		return "", "", false
	}
	pluginID = key[:dot]
	name = key[dot+1:]
	if !customCapabilityNamePattern.MatchString(pluginID) || !customCapabilityNamePattern.MatchString(name) {
		return "", "", false
	}
	return pluginID, name, true
}

// CustomCapabilityOwnedBy 判断这个自定义 key 是否归属于 pluginID 的命名空间。
// 非合法自定义 key ⇒ false（调用方仍应走内置词判定，别把内置词误判给自定义轨）。
func CustomCapabilityOwnedBy(pluginID, key string) bool {
	owner, _, ok := ParseCustomCapabilityKey(key)
	if !ok {
		return false
	}
	return owner == strings.TrimSpace(pluginID)
}
