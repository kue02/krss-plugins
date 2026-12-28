package sdk

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/kue02/krss/sdk/plugin"
)

// fakeRecv 最小可注入设置的插件桩。
type fakeRecv struct{ store plugin.SettingsStore }

func (f *fakeRecv) ConfigureSettings(s plugin.SettingsStore) { f.store = s }

func (f *fakeRecv) Meta() plugin.Meta                          { return plugin.Meta{ID: "demo"} }
func (f *fakeRecv) Actions() []plugin.Action                   { return nil }
func (f *fakeRecv) SettingsSections() []plugin.SettingsSection { return nil }
func (f *fakeRecv) EntryProcessors() []plugin.EntryProcessor   { return nil }
func (f *fakeRecv) FetchClassifiers() []plugin.FetchClassifier { return nil }

func newTestStore(t *testing.T) prefixStore {
	t.Helper()
	return newPrefixStore(newFileSettings(filepath.Join(t.TempDir(), "plugin.sock")))
}

func TestBareKey(t *testing.T) {
	cases := map[string]string{
		"plugin.rsshub.base_url": "base_url",
		"plugin.x.access_key":    "access_key",
		"base_url":               "base_url",
		"plugin.nodot":           "plugin.nodot", // 没有第二段点，原样
	}
	for in, want := range cases {
		if got := bareKey(in); got != want {
			t.Errorf("bareKey(%q)=%q want %q", in, got, want)
		}
	}
}

func TestPrefixStoreRoundTrip(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()

	if err := st.Set(ctx, "plugin.demo.base_url", "https://x"); err != nil {
		t.Fatalf("set: %v", err)
	}
	// 用完整键读得到（值落在裸键 base_url 上）
	got, err := st.Get(ctx, "plugin.demo.base_url")
	if err != nil || got == nil || got.Value != "https://x" {
		t.Fatalf("get full=%v err=%v", got, err)
	}
	// 裸键也能读到同一份
	raw, err := st.Get(ctx, "base_url")
	if err != nil || raw == nil || raw.Value != "https://x" {
		t.Fatalf("get bare=%v err=%v", raw, err)
	}
	// 删除后为空
	if err := st.Delete(ctx, "plugin.demo.base_url"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if again, _ := st.Get(ctx, "base_url"); again != nil {
		t.Fatalf("want nil after delete, got %v", again)
	}
	// 不存在的键 → (nil,nil)
	if none, err := st.Get(ctx, "missing"); err != nil || none != nil {
		t.Fatalf("missing: %v %v", none, err)
	}
}

func TestInjectSettings(t *testing.T) {
	fs := newFileSettings(filepath.Join(t.TempDir(), "plugin.sock"))
	p := &fakeRecv{}
	injectSettings(p, fs)
	if p.store == nil {
		t.Fatal("ConfigureSettings 未被调用")
	}
	// 经 plugin.Settings 的完整键路径读写，与内置轨代码一致
	s := plugin.Settings{PluginID: "demo", Store: p.store}
	if err := s.Set(context.Background(), "k", "v"); err != nil {
		t.Fatalf("set: %v", err)
	}
	if v := s.Get(context.Background(), "k"); v != "v" {
		t.Fatalf("Settings.Get=%q want v", v)
	}
}
