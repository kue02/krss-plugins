package tailscale

import (
	"context"
	"log"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/kue02/krss/sdk/plugin"
)

var (
	// pollInterval 后台轮询设置文件的间隔；设置变更由宿主写 settings.json，SDK 注入的 store 同步可读。
	pollInterval = 1500 * time.Millisecond
	// debounceDelay 配置变化后的防抖等待：合并连续保存，避免一次输入多次重启后端。
	debounceDelay = 1000 * time.Millisecond
)

// Manager 后台状态机：读设置 → 起/停 tsnet 后端 → 维护远程访问状态快照。
//
// 并发口径：RemoteAccess 只持锁读内存快照，不做阻塞网络等待（宿主单次调用 1–2s 超时）；
// 真正的连接 / 监听在后台 goroutine 里跑，状态由 session 回写。
type Manager struct {
	pluginID string
	store    plugin.SettingsStore

	// factory 生产环境造 tsnet 后端；测试注入 fake Backend。
	factory func(cfg Config) (Backend, error)

	pluginDir string
	upstream  string

	mu      sync.Mutex
	status  plugin.RemoteAccessStatus
	session *session

	pending   Config
	pendingOK bool
	lastFinger string
}

// session 一次后端运行实例：后端、监听器与反代 http.Server 绑定在一起，关停时一起释放。
type session struct {
	backend  Backend
	cancel   context.CancelFunc
	listener net.Listener
	httpSrv  *http.Server
	done     chan struct{}
}

// NewManager 构造后台管理器。factory 为 nil 时用生产 tsnet 后端。
func NewManager(pluginID string, store plugin.SettingsStore, factory func(Config) (Backend, error), pluginDir, upstream string) *Manager {
	if factory == nil {
		factory = func(cfg Config) (Backend, error) {
			return NewTSnetBackend(pluginDir, cfg)
		}
	}
	return &Manager{
		pluginID: pluginID,
		store:    store,
		factory:  factory,
		pluginDir: pluginDir,
		upstream: upstream,
	}
}

// SetStore 注入 / 更新设置存储（SDK ConfigureSettings 回调时调用）。
func (m *Manager) SetStore(store plugin.SettingsStore) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.store = store
}

// Run 后台轮询设置并维护后端生命周期；ctx 取消时优雅关停。
func (m *Manager) Run(ctx context.Context) {
	defer m.shutdown()

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	var debounce <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			changed := m.queueConfigChange()
			if changed {
				if debounce == nil {
					t := time.NewTimer(debounceDelay)
					defer t.Stop()
					debounce = t.C
				}
			}
		case <-debounce:
			debounce = nil
			m.apply()
		}
	}
}

// queueConfigChange 读当前设置，与上一份指纹比较；变化则记下待应用配置并返回 true。
func (m *Manager) queueConfigChange() bool {
	cfg := m.readConfig()
	m.mu.Lock()
	defer m.mu.Unlock()
	fp := cfg.Fingerprint()
	if fp == m.lastFinger {
		return false
	}
	m.lastFinger = fp
	m.pending = cfg
	m.pendingOK = true
	return true
}

// apply 防抖到期后生效：停掉旧 session，按新配置起新 session。
func (m *Manager) apply() {
	m.mu.Lock()
	cfg := m.pending
	hasPending := m.pendingOK
	m.pendingOK = false
	old := m.session
	m.mu.Unlock()

	if old != nil {
		m.stopSession(old)
	}
	if !hasPending {
		return
	}
	m.startSession(cfg)
}

// startSession 起后台 goroutine 跑一次后端生命周期。
func (m *Manager) startSession(cfg Config) {
	if m.upstream == "" {
		m.setStatus(plugin.RemoteAccessStateError, "宿主未注入 Krss 本机地址（KRSS_PLUGIN_API），无法反代。", nil)
		return
	}

	backend, err := m.factory(cfg)
	if err != nil {
		m.setStatus(plugin.RemoteAccessStateError, classifyError(err), nil)
		return
	}

	sctx, cancel := context.WithCancel(context.Background())
	sess := &session{backend: backend, cancel: cancel, done: make(chan struct{})}

	m.mu.Lock()
	m.session = sess
	m.mu.Unlock()

	go func() {
		defer close(sess.done)
		defer m.stopSession(sess)

		m.setStatus(plugin.RemoteAccessStateStarting, "正在连接 Tailscale…", nil)

		loginLink := func(u string) { m.onLoginLink(u) }
		if err := backend.Start(sctx, cfg, m.logf, loginLink); err != nil {
			m.setStatus(plugin.RemoteAccessStateError, classifyError(err), nil)
			return
		}

		info, err := backend.Up(sctx)
		if err != nil {
			m.setStatus(plugin.RemoteAccessStateError, classifyError(err), nil)
			return
		}

		var ln net.Listener
		switch cfg.Mode {
		case ModeFunnel:
			ln, err = backend.ListenFunnel(sctx)
		default:
			ln, err = backend.ListenTLS(sctx)
		}
		if err != nil {
			m.setStatus(plugin.RemoteAccessStateError, classifyError(err), nil)
			return
		}
		sess.listener = ln

		proxy, err := newProxy(m.upstream)
		if err != nil {
			m.setStatus(plugin.RemoteAccessStateError, "反代上游地址无效："+truncateForUser(err.Error()), nil)
			return
		}
		sess.httpSrv = &http.Server{Handler: proxy}
		go func() { _ = sess.httpSrv.Serve(ln) }()

		m.setRunning(info, cfg.Mode)

		<-sctx.Done()
	}()
}

// stopSession 优雅关停一个 session：取消 ctx、关监听器与 http.Server、关后端。
func (m *Manager) stopSession(sess *session) {
	if sess == nil {
		return
	}
	sess.cancel()
	if sess.httpSrv != nil {
		_ = sess.httpSrv.Close()
	}
	if sess.listener != nil {
		_ = sess.listener.Close()
	}
	_ = sess.backend.Close()

	m.mu.Lock()
	if m.session == sess {
		m.session = nil
	}
	m.mu.Unlock()
}

// shutdown 关停全部 session 并置 stopped。
func (m *Manager) shutdown() {
	m.mu.Lock()
	sess := m.session
	m.session = nil
	m.mu.Unlock()
	if sess != nil {
		m.stopSession(sess)
	}
	m.setStatus(plugin.RemoteAccessStateStopped, "插件已停止。", nil)
}

// RemoteAccess 只读内存快照（并发安全、不阻塞）。
func (m *Manager) RemoteAccess(_ context.Context) plugin.RemoteAccessStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

// ---- 状态回写 ----

func (m *Manager) setStatus(state, message string, endpoints []plugin.RemoteAccessEndpoint) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.status.State = state
	m.status.Message = message
	m.status.Endpoints = endpoints
}

func (m *Manager) setRunning(info *UpInfo, mode string) {
	if info == nil || info.DNSName == "" {
		m.setStatus(plugin.RemoteAccessStateError, "节点已上线，但没有可用的 DNS 名称。", nil)
		return
	}
	url := "https://" + info.DNSName + "/"
	var label, kind string
	switch mode {
	case ModeFunnel:
		label, kind = "公网访问（Funnel）", plugin.RemoteAccessKindPublic
	default:
		label, kind = "Tailnet", plugin.RemoteAccessKindTailnet
	}
	m.setStatus(plugin.RemoteAccessStateRunning, "Tailscale 已连接，Krss 可通过以下地址访问。",
		[]plugin.RemoteAccessEndpoint{{Label: label, URL: url, Kind: kind}})
}

func (m *Manager) onLoginLink(rawURL string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// 已经在运行就不被重复登录链接覆盖。
	if m.status.State == plugin.RemoteAccessStateRunning {
		return
	}
	m.status.State = plugin.RemoteAccessStateNeedsLogin
	m.status.Message = "等待在浏览器完成 Tailscale 登录。"
	m.status.Endpoints = []plugin.RemoteAccessEndpoint{{
		Label: "登录 Tailscale",
		URL:   rawURL,
		Kind:  plugin.RemoteAccessKindLogin,
	}}
}

// readConfig 从设置存储读当前配置。
func (m *Manager) readConfig() Config {
	m.mu.Lock()
	store := m.store
	m.mu.Unlock()
	if store == nil {
		return NormalizeConfig("", "", "")
	}
	settings := plugin.Settings{PluginID: m.pluginID, Store: store}
	ctx := context.Background()
	return NormalizeConfig(
		settings.Get(ctx, "mode"),
		settings.Get(ctx, "authKey"),
		settings.Get(ctx, "hostname"),
	)
}

// logf 后端日志转发到标准日志；UserLogf 日志行不含 authKey，凭据不进日志。
func (m *Manager) logf(format string, args ...any) {
	log.Printf("[tailscale] "+format, args...)
}
