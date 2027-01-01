package plugin

import "testing"

func TestIsBuiltinCapabilityKey(t *testing.T) {
	builtin := []string{
		PermissionThemeWrite, PermissionSyncSource, PermissionTranslateText,
		PermissionCommentsProvider, CapabilityKeyEntryProcess, CapabilityKeyRenderDecorate,
	}
	for _, key := range builtin {
		if !IsBuiltinCapabilityKey(key) {
			t.Errorf("IsBuiltinCapabilityKey(%q) = false, want true", key)
		}
	}
	notBuiltin := []string{"", "bark.notify", "bark", "entry.process!", "themes.write"}
	for _, key := range notBuiltin {
		if IsBuiltinCapabilityKey(key) {
			t.Errorf("IsBuiltinCapabilityKey(%q) = true, want false", key)
		}
	}
}

type parseCustomCase struct {
	key      string
	pluginID string
	name     string
	wantOK   bool
}

func TestParseCustomCapabilityKey(t *testing.T) {
	cases := []parseCustomCase{
		{"bark.notify", "bark", "notify", true},
		{"bilibili.fetch-thread", "bilibili", "fetch-thread", true},
		{"a.b.c", "a", "b.c", true},
		{"  bark.notify ", "bark", "notify", true}, // 前后空白容忍
		{"", "", "", false},
		{"   ", "", "", false},
		{"bark", "", "", false},            // 没有分隔点
		{".notify", "", "", false},         // 空命名空间
		{"bark.", "", "", false},           // 空局部名
		{"bark.notify!", "", "", false},    // 非法字符
		{"bark/notify", "", "", false},    // 路径分隔符
		{"bark:notify", "", "", false},    // 冒号（内置词风格）
		{"theme.write", "", "", false},     // 内置词不得冒充自定义
		{"entry.process", "", "", false},   // 内部 key 不得冒充自定义
	}
	for _, tc := range cases {
		pluginID, name, ok := ParseCustomCapabilityKey(tc.key)
		if ok != tc.wantOK {
			t.Errorf("ParseCustomCapabilityKey(%q) ok = %v, want %v", tc.key, ok, tc.wantOK)
			continue
		}
		if tc.wantOK && (pluginID != tc.pluginID || name != tc.name) {
			t.Errorf("ParseCustomCapabilityKey(%q) = (%q, %q), want (%q, %q)",
				tc.key, pluginID, name, tc.pluginID, tc.name)
		}
	}
}

func TestIsCustomCapabilityKey(t *testing.T) {
	valid := []string{"bark.notify", "bark.fetch-thread", "x.y.z"}
	for _, key := range valid {
		if !IsCustomCapabilityKey(key) {
			t.Errorf("IsCustomCapabilityKey(%q) = false, want true", key)
		}
	}
	invalid := []string{"", "bark", "theme.write", "entry.process", "bark!", "bark/notify"}
	for _, key := range invalid {
		if IsCustomCapabilityKey(key) {
			t.Errorf("IsCustomCapabilityKey(%q) = true, want false", key)
		}
	}
}

func TestCustomCapabilityOwnedBy(t *testing.T) {
	if !CustomCapabilityOwnedBy("bark", "bark.notify") {
		t.Errorf("bark.notify 应归属 bark")
	}
	if CustomCapabilityOwnedBy("other", "bark.notify") {
		t.Errorf("bark.notify 不应归属 other")
	}
	if CustomCapabilityOwnedBy("bark", "theme.write") {
		t.Errorf("内置词不是自定义归属判定对象")
	}
}
