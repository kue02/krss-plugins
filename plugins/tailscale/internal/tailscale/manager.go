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

	// 失败重试退避：首次间隔 retryBase，指数退避到 retryMax 封顶。
	retryBase time.Duration
	retryMax  time.Duration
	// certWarmTimeout 预热 HTTPS 证书的最长等待（首次 ACME 签发约 30–60 秒）。
	certWarmTimeout time.Duration

	mu      sync.Mutex
	status  plugin.RemoteAccessStatus
	session *session

	pending   Config
	pendingOK bool
	lastFinger string
}

// session 一次后端运行实例：后端、监听器与反代 http.Server 绑定在一起，关停时一起释放。
// mu 保护可变字段读写；once 保证关停逻辑只执行一次，避免双重关闭与并发写竞争。
type session struct {
	mu       sync.Mutex
	once     sync.Once
	cancel   context.CancelFunc
	backend  Backend
	listener net.Listener
	httpSrv  *http.Server
	httpLn   net.Listener
	redirect *http.Server
	done     chan struct{}
}

func (s *session) setBackend(b Backend) {
	s.mu.Lock()
	s.backend = b
	s.mu.Unlock()
}

func (s *session) setListener(ln net.Listener) {
	s.mu.Lock()
	s.listener = ln
	s.mu.Unlock()
}

func (s *session) setHTTP(h *http.Server) {
	s.mu.Lock()
	s.httpSrv = h
	s.mu.Unlock()
}

func (s *session) setRedirect(ln net.Listener, h *http.Server) {
	s.mu.Lock()
	s.httpLn = ln
	s.redirect = h
	s.mu.Unlock()
}

// NewManager 构造后台管理器。factory 为 nil 时用生产 tsnet 后端。
func NewManager(pluginID string, store plugin.SettingsStore, factory func(Config) (Backend, error), pluginDir, upstream string) *Manager {
	if factory == nil {
		factory = func(cfg Config) (Backend, error) {
			return NewTSnetBackend(pluginDir, cfg)
		}
	}
	return &Manager{
		pluginID:  pluginID,
		store:     store,
		factory:   factory,
		pluginDir: pluginDir,
		upstream:  upstream,
		retryBase:       2 * time.Second,
		retryMax:        30 * time.Second,
		certWarmTimeout: 90 * time.Second,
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

// startSession 起后台 goroutine 跑后端生命周期；失败按指数退避重试，配置变更或关停时退出。
func (m *Manager) startSession(cfg Config) {
	if m.upstream == "" {
		m.setStatus(plugin.RemoteAccessStateError, "宿主未注入 Krss 本机地址（KRSS_PLUGIN_API），无法反代。", nil)
		return
	}

	sctx, cancel := context.WithCancel(context.Background())
	sess := &session{cancel: cancel, done: make(chan struct{})}

	m.mu.Lock()
	m.session = sess
	m.mu.Unlock()

	go func() {
		defer close(sess.done)
		defer m.stopSession(sess)
		m.lifecycle(sess, sctx, cfg)
	}()
}

// lifecycle 一次 session 的重试主循环：每个尝试新建后端，失败后退避等待再试，直到上线或被取消。
func (m *Manager) lifecycle(sess *session, sctx context.Context, cfg Config) {
	attempt := 0
	for {
		if sctx.Err() != nil {
			return
		}

		backend, err := m.factory(cfg)
		if err != nil {
			m.setStatus(plugin.RemoteAccessStateError, classifyError(err, cfg.AuthKey), nil)
			if !m.waitRetry(sctx, sess, attempt) {
				return
			}
			attempt++
			continue
		}
		sess.setBackend(backend)

		m.setStatus(plugin.RemoteAccessStateStarting, "正在连接 Tailscale…", nil)
		if err := backend.Start(sctx, cfg, m.logf, m.onLoginLink); err != nil {
			m.setStatus(plugin.RemoteAccessStateError, classifyError(err, cfg.AuthKey), nil)
			m.releaseBackend(sess, backend)
			if !m.waitRetry(sctx, sess, attempt) {
				return
			}
			attempt++
			continue
		}

		info, err := backend.Up(sctx)
		if err != nil {
			m.setStatus(plugin.RemoteAccessStateError, classifyError(err, cfg.AuthKey), nil)
			m.releaseBackend(sess, backend)
			if !m.waitRetry(sctx, sess, attempt) {
				return
			}
			attempt++
			continue
		}

		if len(info.CertDomains) == 0 {
			m.setStatus(plugin.RemoteAccessStateError,
				"HTTPS 证书域名未开放：请确认 Tailscale 管理后台已启用 MagicDNS 与 HTTPS 证书（CertDomains）后重试。", nil)
			m.releaseBackend(sess, backend)
			if !m.waitRetry(sctx, sess, attempt) {
				return
			}
			attempt++
			continue
		}

		// 预热 HTTPS 证书：把首访触发的 ACME 签发等待提前到后台，避免浏览器先超时。
		m.setStatus(plugin.RemoteAccessStateStarting, "Tailscale 已连接，正在签发 HTTPS 证书（首次约需 30–60 秒）…", nil)
		warmCtx, warmCancel := context.WithTimeout(sctx, m.certWarmTimeout)
		if err := backend.WarmCertificate(warmCtx, info.DNSName); err != nil {
			warmCancel()
			m.setStatus(plugin.RemoteAccessStateError, classifyWarmError(err, cfg.AuthKey), nil)
			m.releaseBackend(sess, backend)
			if !m.waitRetry(sctx, sess, attempt) {
				return
			}
			attempt++
			continue
		}
		warmCancel()

		var ln net.Listener
		switch cfg.Mode {
		case ModeFunnel:
			ln, err = backend.ListenFunnel(sctx)
		default:
			ln, err = backend.ListenTLS(sctx)
		}
		if err != nil {
			m.setStatus(plugin.RemoteAccessStateError, classifyError(err, cfg.AuthKey), nil)
			m.releaseBackend(sess, backend)
			if !m.waitRetry(sctx, sess, attempt) {
				return
			}
			attempt++
			continue
		}
		sess.setListener(ln)

		// tailnet 内网 :80 http→https 跳转；Funnel 模式同样不在公网开 80。
		httpLn, err := backend.ListenHTTP(sctx)
		if err != nil {
			m.setStatus(plugin.RemoteAccessStateError, classifyError(err, cfg.AuthKey), nil)
			m.releaseBackend(sess, backend)
			if !m.waitRetry(sctx, sess, attempt) {
				return
			}
			attempt++
			continue
		}
		if httpLn != nil {
			redirectSrv := &http.Server{Handler: httpsRedirectHandler()}
			sess.setRedirect(httpLn, redirectSrv)
			go func() { _ = redirectSrv.Serve(httpLn) }()
		}

		proxy, err := newProxy(m.upstream)
		if err != nil {
			m.setStatus(plugin.RemoteAccessStateError, "反代上游地址无效："+
				truncateForUser(scrubSecrets(err.Error(), cfg.AuthKey)), nil)
			m.releaseBackend(sess, backend)
			if !m.waitRetry(sctx, sess, attempt) {
				return
			}
			attempt++
			continue
		}
		srv := &http.Server{Handler: proxy}
		sess.setHTTP(srv)
		go func() { _ = srv.Serve(ln) }()

		m.setRunning(info, cfg.Mode)
		<-sctx.Done()
	}
}

// releaseBackend 关闭本次尝试的后端并清出 session 字段，便于下次重试复用字段。
func (m *Manager) releaseBackend(sess *session, b Backend) {
	_ = b.Close()
	sess.mu.Lock()
	if sess.backend == b {
		sess.backend = nil
	}
	sess.mu.Unlock()
}

// waitRetry 退避等待：被取消、session 关停或到退避时间时返回。
func (m *Manager) waitRetry(sctx context.Context, sess *session, attempt int) bool {
	t := time.NewTimer(m.retryDelay(attempt))
	defer t.Stop()
	select {
	case <-sctx.Done():
		return false
	case <-sess.done:
		return false
	case <-t.C:
		return true
	}
}

func (m *Manager) retryDelay(attempt int) time.Duration {
	d := m.retryBase << attempt
	if d > m.retryMax {
		d = m.retryMax
	}
	if d <= 0 {
		d = m.retryBase
	}
	return d
}

// stopSession 优雅关停一个 session：取消 ctx、关监听器与 http.Server、关后端。
// once 保证重复调用（goroutine 退出、配置变更、整体关停）只关闭一次。
func (m *Manager) stopSession(sess *session) {
	if sess == nil {
		return
	}
	sess.once.Do(func() {
		sess.cancel()

		sess.mu.Lock()
		backend, ln, srv, httpLn, redirect := sess.backend, sess.listener, sess.httpSrv, sess.httpLn, sess.redirect
		sess.mu.Unlock()

		if redirect != nil {
			_ = redirect.Close()
		}
		if httpLn != nil {
			_ = httpLn.Close()
		}
		if srv != nil {
			_ = srv.Close()
		}
		if ln != nil {
			_ = ln.Close()
		}
		if backend != nil {
			_ = backend.Close()
		}

		m.mu.Lock()
		if m.session == sess {
			m.session = nil
		}
		m.mu.Unlock()
	})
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
	m.setStatus(plugin.RemoteAccessStateRunning,
		"Tailscale 已连接，请用 https:// 访问；直接输域名走 http 会自动跳转 https。",
		[]plugin.RemoteAccessEndpoint{{Label: label, URL: url, Kind: kind}})
}

// httpsRedirectHandler :80 跳转：保留原始 Host、路径与查询串，301 到 https。
func httpsRedirectHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target := "https://" + r.Host + r.URL.RequestURI()
		w.Header().Set("Location", target)
		w.WriteHeader(http.StatusMovedPermanently)
	})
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
