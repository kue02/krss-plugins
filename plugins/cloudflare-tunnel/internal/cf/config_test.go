package cf

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/model"
	"github.com/kue02/krss/sdk/plugin"
)

type fakeStore struct {
	vals map[string]string
}

func (f *fakeStore) Get(_ context.Context, key string) (*model.Setting, error) {
	v, ok := f.vals[key]
	if !ok {
		return nil, nil
	}
	return &model.Setting{Key: key, Value: v}, nil
}

func (f *fakeStore) Set(_ context.Context, key, value string) error {
	f.vals[key] = value
	return nil
}

func (f *fakeStore) Delete(_ context.Context, key string) error {
	delete(f.vals, key)
	return nil
}

func newStore(vals map[string]string) *fakeStore {
	if vals == nil {
		vals = map[string]string{}
	}
	return &fakeStore{vals: vals}
}

func TestReadConfig_DefaultsQuick(t *testing.T) {
	cfg := ReadConfig(context.Background(), newStore(nil))
	require.Equal(t, ModeQuick, cfg.Mode)
	require.True(t, cfg.Configured())
}

func TestReadConfig_TokenModeRequiresToken(t *testing.T) {
	store := newStore(map[string]string{
		"plugin.cloudflare-tunnel.mode":  "token",
		"plugin.cloudflare-tunnel.token": "",
	})
	cfg := ReadConfig(context.Background(), store)
	require.Equal(t, ModeToken, cfg.Mode)
	require.False(t, cfg.Configured())

	store.vals["plugin.cloudflare-tunnel.token"] = "t-abc"
	cfg = ReadConfig(context.Background(), store)
	require.True(t, cfg.Configured())
	require.Equal(t, "t-abc", cfg.Token)
}

func TestConfig_Equals(t *testing.T) {
	a := Config{Mode: ModeQuick}
	b := Config{Mode: ModeToken, Token: "x", URL: "https://a.example.com"}
	require.True(t, a.Equals(Config{Mode: ModeQuick}))
	require.False(t, a.Equals(b))
	require.True(t, b.Equals(Config{Mode: ModeToken, Token: "x", URL: "https://a.example.com"}))
}

// 编译期确认 fakeStore 满足 plugin.SettingsStore。
var _ plugin.SettingsStore = (*fakeStore)(nil)
