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
	pluginName     = "Google Reader API、Fever API 适配"
	pluginVersion  = "0.0.1"
	sdkVersion     = "0.1.7"
	minHostVersion = "1.4.9-dev.54"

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

// Config 是插件持久化配置；Google Reader API 与 Fever API 各自独立的用户名与密码，
// 均与 Krss 登录密码相互独立。Username/Password 仅用于读取并迁移旧版配置，保存时清空。
type Config struct {
	GReaderEnabled  bool   `json:"greaderEnabled"`
	FeverEnabled    bool   `json:"feverEnabled"`
	GReaderUsername string `json:"greaderUsername,omitempty"`
	GReaderPassword string `json:"greaderPassword,omitempty"`
	FeverUsername   string `json:"feverUsername,omitempty"`
	FeverPassword   string `json:"feverPassword,omitempty"`
	Username        string `json:"username,omitempty"`
	Password        string `json:"password,omitempty"`
}

func defaultConfig() Config {
	return Config{
		GReaderEnabled: true,
		FeverEnabled:   true,
	}
}

// Plugin Google Reader API、Fever API 适配插件本体。
type Plugin struct {
	host  Host
	store Store
	now   func() time.Time
	mu    sync.Mutex

	idMu       sync.Mutex
	feverNodes map[string]int64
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
		Icon:           "icon.svg",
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
		&action{p: p, id: "settingsPanel", label: "Google Reader API、Fever API 适配设置面板"},
		&action{p: p, id: "saveSettings", label: "保存 Google Reader API、Fever API 适配设置"},
		&action{p: p, id: "rotateGReaderPassword", label: "重新生成 Google Reader API 密码"},
		&action{p: p, id: "rotateFeverPassword", label: "重新生成 Fever API 密码"},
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
			Label:     "保存 Google Reader API、Fever API 适配设置",
			Selection: plugin.SelectionNone,
		},
		{
			ID:        "act-rotate-greader-password",
			Surface:   plugin.SurfaceSettingsSection,
			Action:    "rotateGReaderPassword",
			Label:     "重新生成 Google Reader API 密码",
			Selection: plugin.SelectionNone,
		},
		{
			ID:        "act-rotate-fever-password",
			Surface:   plugin.SurfaceSettingsSection,
			Action:    "rotateFeverPassword",
			Label:     "重新生成 Fever API 密码",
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
	return errors.New("Google Reader API、Fever API 适配动作请在「设置 → 插件」面板中使用")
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
		usernameErr := pick(req.Lang,
			"用户名只能包含字母、数字、点、下划线、@、加号和短横线（1–64 个字符）",
			"Username must be 1–64 characters of letters, digits, . _ @ + -")
		passwordErr := pick(req.Lang, "密码不能为空且不能超过 128 个字符", "Password must be 1–128 characters")
		readUsername := func(key string) (string, bool, error) {
			raw, present := paramString(req.Params, key)
			if !present {
				return "", false, nil
			}
			value := strings.TrimSpace(raw)
			if !usernameRE.MatchString(value) {
				return "", true, errors.New(usernameErr)
			}
			return value, true, nil
		}
		readPassword := func(key string) (string, bool, error) {
			raw, present := paramString(req.Params, key)
			if !present {
				return "", false, nil
			}
			if len(raw) == 0 || len(raw) > 128 || strings.ContainsAny(raw, "\r\n\x00") {
				return "", true, errors.New(passwordErr)
			}
			return raw, true, nil
		}
		gUser, hasGUser, err := readUsername("greaderUsername")
		if err != nil {
			return plugin.InvokeResult{}, err
		}
		gPass, hasGPass, err := readPassword("greaderPassword")
		if err != nil {
			return plugin.InvokeResult{}, err
		}
		fUser, hasFUser, err := readUsername("feverUsername")
		if err != nil {
			return plugin.InvokeResult{}, err
		}
		fPass, hasFPass, err := readPassword("feverPassword")
		if err != nil {
			return plugin.InvokeResult{}, err
		}
		if _, err := a.p.mutateConfig(ctx, func(c *Config) error {
			if hasGUser {
				c.GReaderUsername = gUser
			}
			if hasGPass {
				c.GReaderPassword = gPass
			}
			if hasFUser {
				c.FeverUsername = fUser
			}
			if hasFPass {
				c.FeverPassword = fPass
			}
			if v, ok := paramBool(req.Params, "greaderEnabled"); ok {
				c.GReaderEnabled = v
			}
			if v, ok := paramBool(req.Params, "feverEnabled"); ok {
				c.FeverEnabled = v
			}
			return nil
		}); err != nil {
			return plugin.InvokeResult{}, err
		}
		raw, _ := jsonPayload(map[string]any{"ok": true})
		return plugin.InvokeResult{
			Kind:    plugin.ResultKindData,
			Payload: raw,
			Message: pick(req.Lang, "设置已保存", "Settings saved"),
		}, nil
	case "rotateGReaderPassword":
		return a.rotateServicePassword(ctx, req, "greader")
	case "rotateFeverPassword":
		return a.rotateServicePassword(ctx, req, "fever")
	default:
		return plugin.InvokeResult{}, fmt.Errorf("未知动作：%s", a.id)
	}
}

func (a *action) rotateServicePassword(ctx context.Context, req plugin.InvokeRequest, service string) (plugin.InvokeResult, error) {
	if _, err := a.p.mutateConfig(ctx, func(c *Config) error {
		password, err := generatePassword()
		if err != nil {
			return err
		}
		if service == "greader" {
			c.GReaderPassword = password
		} else {
			c.FeverPassword = password
		}
		return nil
	}); err != nil {
		return plugin.InvokeResult{}, err
	}
	raw, _ := jsonPayload(map[string]any{"ok": true})
	if service == "greader" {
		return plugin.InvokeResult{
			Kind:    plugin.ResultKindData,
			Payload: raw,
			Message: pick(req.Lang, "已生成新的 Google Reader API 密码，请更新已连接的 Google Reader 客户端", "New Google Reader API password generated; update connected Google Reader clients"),
		}, nil
	}
	return plugin.InvokeResult{
		Kind:    plugin.ResultKindData,
		Payload: raw,
		Message: pick(req.Lang, "已生成新的 Fever API 密码，请更新已连接的 Fever 客户端", "New Fever API password generated; update connected Fever clients"),
	}, nil
}

// ServeAPI 按声明前缀把请求分发给 Google Reader API / Fever API。
func (p *Plugin) ServeAPI(ctx context.Context, req plugin.APIHTTPRequest) (plugin.APIHTTPResponse, error) {
	cfg, err := p.ensureConfig(ctx)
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

// normalizeConfig 把旧版单一 username/password 迁移到两种服务各自的凭据，并清空旧字段。
// 返回 true 表示内存中的配置与持久化内容不同（需要回写）。
func normalizeConfig(cfg *Config) bool {
	changed := false
	legacyUser := strings.TrimSpace(cfg.Username)
	legacyPass := cfg.Password
	if strings.TrimSpace(cfg.GReaderUsername) == "" {
		cfg.GReaderUsername = legacyUser
		if cfg.GReaderUsername == "" {
			cfg.GReaderUsername = defaultUsername
		}
		changed = true
	} else {
		cfg.GReaderUsername = strings.TrimSpace(cfg.GReaderUsername)
	}
	if strings.TrimSpace(cfg.FeverUsername) == "" {
		cfg.FeverUsername = legacyUser
		if cfg.FeverUsername == "" {
			cfg.FeverUsername = defaultUsername
		}
		changed = true
	} else {
		cfg.FeverUsername = strings.TrimSpace(cfg.FeverUsername)
	}
	if cfg.GReaderPassword == "" && legacyPass != "" {
		cfg.GReaderPassword = legacyPass
		changed = true
	}
	if cfg.FeverPassword == "" && legacyPass != "" {
		cfg.FeverPassword = legacyPass
		changed = true
	}
	if cfg.Username != "" {
		cfg.Username = ""
		changed = true
	}
	if cfg.Password != "" {
		cfg.Password = ""
		changed = true
	}
	return changed
}

// loadConfigState 读取配置并迁移旧配置；changed 表示需要落库（旧字段迁移或补默认用户名）。
func (p *Plugin) loadConfigState(ctx context.Context) (Config, bool, error) {
	cfg := defaultConfig()
	if p.store == nil {
		return cfg, false, errors.New("插件数据通道不可用")
	}
	raw, ok, err := p.store.Get(ctx, collectionConfig, keyConfig)
	if err != nil {
		return Config{}, false, err
	}
	hadLegacy := false
	if ok && strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			return Config{}, false, fmt.Errorf("读取配置失败：%w", err)
		}
		hadLegacy = cfg.Username != "" || cfg.Password != ""
	}
	changed := normalizeConfig(&cfg) || hadLegacy
	return cfg, changed, nil
}

// loadConfig 读取配置（含旧配置兼容迁移，但不落库；由 ensureConfig/mutateConfig 负责写回）。
func (p *Plugin) loadConfig(ctx context.Context) (Config, error) {
	cfg, _, err := p.loadConfigState(ctx)
	return cfg, err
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

// ensureConfig 确保首次访问已为两种服务各生成密码、迁移旧配置并落库。
func (p *Plugin) ensureConfig(ctx context.Context) (Config, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	cfg, changed, err := p.loadConfigState(ctx)
	if err != nil {
		return Config{}, err
	}
	needSave := changed
	if cfg.GReaderPassword == "" {
		password, err := generatePassword()
		if err != nil {
			return Config{}, err
		}
		cfg.GReaderPassword = password
		needSave = true
	}
	if cfg.FeverPassword == "" {
		password, err := generatePassword()
		if err != nil {
			return Config{}, err
		}
		cfg.FeverPassword = password
		needSave = true
	}
	if needSave {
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
	cfg, _, err := p.loadConfigState(ctx)
	if err != nil {
		return Config{}, err
	}
	if err := mutate(&cfg); err != nil {
		return Config{}, err
	}
	normalizeConfig(&cfg)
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
