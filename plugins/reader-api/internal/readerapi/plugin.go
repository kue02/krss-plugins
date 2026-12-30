package readerapi

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/kue02/krss/sdk/plugin"
)

const (
	pluginID       = "reader-api"
	pluginName     = "阅读器 API"
	pluginVersion  = "0.0.1"
	sdkVersion     = "0.1.7"
	minHostVersion = "1.4.8"

	collectionConfig = "reader-api"
	keyConfig        = "config"

	defaultUsername = "krss"
)

var usernameRE = regexp.MustCompile(`^[A-Za-z0-9._@+-]{1,64}$`)

// Host 是插件依赖的宿主只读/写接口子集；测试用 fake 实现。
type Host interface {
	HostFeeds(ctx context.Context) ([]plugin.HostFeed, error)
	HostFolders(ctx context.Context) ([]plugin.HostFolder, error)
	HostEntriesPage(ctx context.Context, q plugin.HostEntriesQuery) (plugin.HostEntriesResponse, error)
	HostStats(ctx context.Context) (plugin.HostStats, error)
	HostEntryIDs(ctx context.Context, q plugin.HostEntryIDsQuery) ([]string, error)
	UpdateEntriesState(ctx context.Context, in plugin.HostEntryStateUpdate) (plugin.HostEntryStateResult, error)
	MarkAllRead(ctx context.Context, in plugin.HostMarkAllReadRequest) error
	CreateFeed(ctx context.Context, in plugin.HostFeedInput) (plugin.HostFeed, error)
	UpdateFeed(ctx context.Context, id string, in plugin.HostFeedUpdate) error
	DeleteFeed(ctx context.Context, id string) error
	CreateFolder(ctx context.Context, in plugin.HostFolderInput) (plugin.HostFolder, error)
	UpdateFolder(ctx context.Context, id string, in plugin.HostFolderUpdate) error
}

// Store 是插件自己的 KV 存储子集（生产环境由 sdk.Data 实现）。
type Store interface {
	Get(ctx context.Context, collection, key string) (string, bool, error)
	Put(ctx context.Context, collection, key, value string) error
}

// Config 是插件持久化配置；专用密码与 Krss 登录密码相互独立。
type Config struct {
	GReaderEnabled bool   `json:"greaderEnabled"`
	FeverEnabled   bool   `json:"feverEnabled"`
	Username       string `json:"username"`
	Password       string `json:"password"`
}

func defaultConfig() Config {
	return Config{GReaderEnabled: true, FeverEnabled: true, Username: defaultUsername}
}

// Plugin 阅读器 API 插件本体。
type Plugin struct {
	host  Host
	store Store
	now   func() time.Time
	mu    sync.Mutex
}

var (
	_ plugin.Plugin                = (*Plugin)(nil)
	_ plugin.ContributionsProvider = (*Plugin)(nil)
	_ plugin.APIHTTPProvider       = (*Plugin)(nil)
)

// New 构造插件；host / store 可为 nil（单测替换）。
func New(host Host, store Store) *Plugin {
	return &Plugin{host: host, store: store, now: time.Now}
}

func (p *Plugin) nowTime() time.Time {
	if p != nil && p.now != nil {
		return p.now()
	}
	return time.Now()
}

// Meta 与 plugin.json 保持一致。
func (p *Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:             pluginID,
		Name:           pluginName,
		Description:    "把 Krss 开放为 Google Reader API 与 Fever API 服务端，供 Reeder、NetNewsWire、ReadYou、Fluent Reader 等第三方阅读器连接。",
		Version:        pluginVersion,
		Icon:           "rss",
		SDKVersion:     sdkVersion,
		MinHostVersion: minHostVersion,
		Transport:      plugin.TransportHTTP,
		Permissions: []string{
			plugin.PermissionData,
			plugin.PermissionEntriesRead,
			plugin.PermissionEntriesFull,
			plugin.PermissionEntriesWrite,
			plugin.PermissionFeedsRead,
			plugin.PermissionFeedsWrite,
			plugin.PermissionFoldersWrite,
			plugin.PermissionAPIHTTP,
		},
		APIRoutes: []plugin.APIRoute{
			{Prefix: "/api/greader.php"},
			{Prefix: "/reader"},
			{Prefix: "/api/fever.php"},
			{Prefix: "/fever"},
		},
	}
}

// Actions 返回界面桥 / 面板可调用的动作。
func (p *Plugin) Actions() []plugin.Action {
	return []plugin.Action{
		&action{p: p, id: "settingsPanel", label: "阅读器 API 设置面板"},
		&action{p: p, id: "saveSettings", label: "保存阅读器 API 设置"},
		&action{p: p, id: "rotatePassword", label: "重新生成阅读器 API 专用密码"},
	}
}

// Contributions 与 plugin.json 的 contributions 逐条一致。
func (p *Plugin) Contributions() []plugin.Contribution {
	return []plugin.Contribution{
		{
			ID:        "panel",
			Surface:   plugin.SurfaceSettingsSection,
			Action:    "settingsPanel",
			Panel:     true,
			Label:     "",
			Icon:      "rss",
			Selection: plugin.SelectionNone,
		},
		{
			ID:        "act-save-settings",
			Surface:   plugin.SurfaceSettingsSection,
			Action:    "saveSettings",
			Label:     "保存阅读器 API 设置",
			Selection: plugin.SelectionNone,
		},
		{
			ID:        "act-rotate-password",
			Surface:   plugin.SurfaceSettingsSection,
			Action:    "rotatePassword",
			Label:     "重新生成阅读器 API 专用密码",
			Selection: plugin.SelectionNone,
		},
	}
}

func (p *Plugin) SettingsSections() []plugin.SettingsSection { return nil }
func (p *Plugin) EntryProcessors() []plugin.EntryProcessor   { return nil }
func (p *Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

type action struct {
	p     *Plugin
	id    string
	label string
}

var (
	_ plugin.Action  = (*action)(nil)
	_ plugin.Invoker = (*action)(nil)
)

func (a *action) ID() string             { return a.id }
func (a *action) Label() string          { return a.label }
func (a *action) Fields() []plugin.Field { return nil }

func (a *action) Execute(context.Context, plugin.ActionRequest) error {
	return errors.New("阅读器 API 动作请在「设置 → 插件」面板中使用")
}

func jsonPayload(v any) (json.RawMessage, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

func (a *action) Invoke(ctx context.Context, req plugin.InvokeRequest) (plugin.InvokeResult, error) {
	switch a.id {
	case "settingsPanel":
		cfg, err := a.p.ensureConfig(ctx)
		if err != nil {
			return plugin.InvokeResult{}, err
		}
		panel := buildSettingsPanel(cfg, req.BaseURL, req.Lang)
		raw, err := jsonPayload(panel)
		if err != nil {
			return plugin.InvokeResult{}, err
		}
		return plugin.InvokeResult{Kind: plugin.ResultKindPanel, Payload: raw}, nil
	case "saveSettings":
		username, _ := paramString(req.Params, "username")
		username = strings.TrimSpace(username)
		if !usernameRE.MatchString(username) {
			return plugin.InvokeResult{}, errors.New(pick(req.Lang,
				"用户名只能包含字母、数字、点、下划线、@、加号和短横线（1–64 个字符）",
				"Username must be 1–64 characters of letters, digits, . _ @ + -"))
		}
		cfg, err := a.p.mutateConfig(ctx, func(c *Config) error {
			c.Username = username
			if v, ok := paramBool(req.Params, "greaderEnabled"); ok {
				c.GReaderEnabled = v
			}
			if v, ok := paramBool(req.Params, "feverEnabled"); ok {
				c.FeverEnabled = v
			}
			return nil
		})
		if err != nil {
			return plugin.InvokeResult{}, err
		}
		_ = cfg
		raw, _ := jsonPayload(map[string]any{"ok": true})
		return plugin.InvokeResult{
			Kind:    plugin.ResultKindData,
			Payload: raw,
			Message: pick(req.Lang, "设置已保存", "Settings saved"),
		}, nil
	case "rotatePassword":
		if _, err := a.p.mutateConfig(ctx, func(c *Config) error {
			password, err := generatePassword()
			if err != nil {
				return err
			}
			c.Password = password
			return nil
		}); err != nil {
			return plugin.InvokeResult{}, err
		}
		raw, _ := jsonPayload(map[string]any{"ok": true})
		return plugin.InvokeResult{
			Kind:    plugin.ResultKindData,
			Payload: raw,
			Message: pick(req.Lang, "已生成新密码，请更新已连接的客户端", "New password generated; update connected clients"),
		}, nil
	default:
		return plugin.InvokeResult{}, fmt.Errorf("未知动作：%s", a.id)
	}
}

// ServeAPI 按声明前缀把请求分发给 Google Reader API / Fever API。
func (p *Plugin) ServeAPI(ctx context.Context, req plugin.APIHTTPRequest) (plugin.APIHTTPResponse, error) {
	cfg, err := p.loadConfig(ctx)
	if err != nil {
		return errorResp(500, "failed to load reader-api settings"), nil
	}
	prefix := strings.TrimSpace(req.Prefix)
	if prefix == "/api/fever.php" || prefix == "/fever" {
		return p.serveFever(ctx, cfg, req)
	}
	return p.serveGReader(ctx, cfg, req)
}

func generatePassword() (string, error) {
	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("生成专用密码失败：%w", err)
	}
	enc := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf)
	return strings.ToLower(enc), nil
}

func (p *Plugin) configStoreKey() (string, string) { return collectionConfig, keyConfig }

// loadConfig 读取配置；缺省值合并为默认值，不生成密码（读请求不写库）。
func (p *Plugin) loadConfig(ctx context.Context) (Config, error) {
	cfg := defaultConfig()
	if p.store == nil {
		return cfg, errors.New("插件数据通道不可用")
	}
	raw, ok, err := p.store.Get(ctx, collectionConfig, keyConfig)
	if err != nil {
		return Config{}, err
	}
	if ok && strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			return Config{}, fmt.Errorf("读取配置失败：%w", err)
		}
	}
	if strings.TrimSpace(cfg.Username) == "" {
		cfg.Username = defaultUsername
	}
	return cfg, nil
}

func (p *Plugin) saveConfig(ctx context.Context, cfg Config) error {
	if p.store == nil {
		return errors.New("插件数据通道不可用")
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return p.store.Put(ctx, collectionConfig, keyConfig, string(raw))
}

// ensureConfig 确保首次访问已生成专用密码并落库。
func (p *Plugin) ensureConfig(ctx context.Context) (Config, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	cfg, err := p.loadConfig(ctx)
	if err != nil {
		return Config{}, err
	}
	if cfg.Password == "" {
		password, err := generatePassword()
		if err != nil {
			return Config{}, err
		}
		cfg.Password = password
		if err := p.saveConfig(ctx, cfg); err != nil {
			return Config{}, err
		}
	}
	return cfg, nil
}

// mutateConfig 互斥地读-改-写配置（保存设置 / 重新生成密码）。
func (p *Plugin) mutateConfig(ctx context.Context, mutate func(*Config) error) (Config, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	cfg, err := p.loadConfig(ctx)
	if err != nil {
		return Config{}, err
	}
	if err := mutate(&cfg); err != nil {
		return Config{}, err
	}
	if strings.TrimSpace(cfg.Username) == "" {
		cfg.Username = defaultUsername
	}
	if err := p.saveConfig(ctx, cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// 兼容测试与共享辅助：参数读取允许 bool 直接或字符串。
func paramString(params map[string]any, key string) (string, bool) {
	if params == nil {
		return "", false
	}
	v, ok := params[key]
	if !ok || v == nil {
		return "", false
	}
	switch s := v.(type) {
	case string:
		return s, true
	case fmt.Stringer:
		return s.String(), true
	default:
		return "", false
	}
}

func paramBool(params map[string]any, key string) (bool, bool) {
	if params == nil {
		return false, false
	}
	v, ok := params[key]
	if !ok || v == nil {
		return false, false
	}
	switch b := v.(type) {
	case bool:
		return b, true
	case string:
		switch strings.ToLower(strings.TrimSpace(b)) {
		case "true", "1", "on", "yes":
			return true, true
		case "false", "0", "off", "no":
			return false, true
		}
	}
	return false, false
}

func pick(lang, zh, en string) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "en") {
		return en
	}
	return zh
}

func textOf(lang, zh, en string) plugin.Text {
	return plugin.Plain(pick(lang, zh, en))
}
