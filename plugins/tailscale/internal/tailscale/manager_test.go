package tailscale

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/kue02/krss/sdk/model"
	"github.com/kue02/krss/sdk/plugin"
	"github.com/stretchr/testify/require"
)

// ---- fake 设置存储 ----

type memStore struct {
	mu   sync.Mutex
	vals map[string]string
}

func (s *memStore) Get(_ context.Context, key string) (*model.Setting, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.vals[key]
	if !ok {
		return nil, nil
	}
	return &model.Setting{Key: key, Value: v}, nil
}

func (s *memStore) Set(_ context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vals == nil {
		s.vals = map[string]string{}
	}
	s.vals[key] = value
	return nil
}

func (s *memStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.vals, key)
	return nil
}

func (s *memStore) set(k, v string) {
	_ = s.Set(context.Background(), "plugin.tailscale."+k, v)
}

// ---- fake 后端 ----

type fakeBackend struct {
	mu sync.Mutex

	cfg        Config
	startErr   error
	upErr      error
	listenErr  error
	httpErr    error
	warmErr    error
	info       *UpInfo
	loginLink  func(string)
	upRelease  chan struct{}
	ln         net.Listener
	httpLn     net.Listener

	failUp    int // 前 N 次 Up 失败（模拟瞬时故障，用于退避重试测试）
	upAttempt int // Up 调用次数
	warmCalls int // WarmCertificate 调用次数

	started  bool
	upDone   bool
	tls      bool
	funnel   bool
	httpOpen bool
	closed   bool
}

func (b *fakeBackend) Start(_ context.Context, cfg Config, _ Logf, loginLink func(string)) error {
	b.mu.Lock()
	b.cfg = cfg
	b.loginLink = loginLink
	b.started = true
	b.mu.Unlock()
	return b.startErr
}

func (b *fakeBackend) Up(_ context.Context) (*UpInfo, error) {
	b.mu.Lock()
	b.upDone = true
	b.upAttempt++
	release := b.upRelease
	failUp := b.failUp
	upErr := b.upErr
	b.mu.Unlock()
	if release != nil {
		<-release
	}
	b.mu.Lock()
	if b.failUp > 0 {
		b.failUp--
	}
	b.mu.Unlock()
	if failUp > 0 {
		return nil, errors.New("transient up failure")
	}
	if upErr != nil {
		return nil, upErr
	}
	return b.info, nil
}

func (b *fakeBackend) ListenTLS(_ context.Context) (net.Listener, error) {
	b.mu.Lock()
	b.tls = true
	ln := b.ln
	b.mu.Unlock()
	return ln, b.listenErr
}

func (b *fakeBackend) ListenFunnel(_ context.Context) (net.Listener, error) {
	b.mu.Lock()
	b.funnel = true
	ln := b.ln
	b.mu.Unlock()
	return ln, b.listenErr
}

func (b *fakeBackend) WarmCertificate(_ context.Context, _ string) error {
	b.mu.Lock()
	b.warmCalls++
	err := b.warmErr
	b.mu.Unlock()
	return err
}

func (b *fakeBackend) ListenHTTP(_ context.Context) (net.Listener, error) {
	b.mu.Lock()
	b.httpOpen = true
	ln := b.httpLn
	err := b.httpErr
	b.mu.Unlock()
	return ln, err
}

func (b *fakeBackend) Close() error {
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
	return nil
}

func (b *fakeBackend) status() (started, upDone, tls, funnel, closed bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.started, b.upDone, b.tls, b.funnel, b.closed
}

func (b *fakeBackend) warmCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.warmCalls
}

// ---- 测试辅助 ----

func fastTimers() (restore func()) {
	oldPoll, oldDebounce := pollInterval, debounceDelay
	pollInterval, debounceDelay = 30*time.Millisecond, 20*time.Millisecond
	return func() { pollInterval, debounceDelay = oldPoll, oldDebounce }
}

func waitFor(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	require.Fail(t, msg)
}

func newTestManager(t *testing.T, store plugin.SettingsStore, factory func(Config) (Backend, error), upstream string) *Manager {
	m := NewManager("tailscale", store, factory, t.TempDir(), upstream)
	m.retryBase = 30 * time.Millisecond
	m.retryMax = 100 * time.Millisecond
	m.certWarmTimeout = 100 * time.Millisecond
	return m
}

// ---- 用例 ----

func TestManager_RunningTailnet(t *testing.T) {
	restoreTimers := fastTimers()
	defer restoreTimers()

	store := &memStore{}
	store.set("mode", ModeTailnet)
	store.set("hostname", "krss")

	fake := &fakeBackend{info: &UpInfo{DNSName: "krss.tailnet.ts.net", CertDomains: []string{"krss.tailnet.ts.net"}}}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	fake.ln = ln

	m := newTestManager(t, store, func(Config) (Backend, error) { return fake, nil }, "http://127.0.0.1:1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)

	waitFor(t, func() bool { return m.RemoteAccess(ctx).State == plugin.RemoteAccessStateRunning }, "应进入 running")

	st := m.RemoteAccess(ctx)
	require.Equal(t, plugin.RemoteAccessKindTailnet, st.Endpoints[0].Kind)
	require.Equal(t, "https://krss.tailnet.ts.net/", st.Endpoints[0].URL)
	require.Equal(t, "Tailnet", st.Endpoints[0].Label)

	started, upDone, tls, funnel, closed := fake.status()
	require.True(t, started && upDone && tls && !funnel && !closed)
}

func TestManager_RunningFunnel(t *testing.T) {
	restoreTimers := fastTimers()
	defer restoreTimers()

	store := &memStore{}
	store.set("mode", ModeFunnel)

	fake := &fakeBackend{info: &UpInfo{DNSName: "krss.tailnet.ts.net", CertDomains: []string{"krss.tailnet.ts.net"}}}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	fake.ln = ln

	m := newTestManager(t, store, func(Config) (Backend, error) { return fake, nil }, "http://127.0.0.1:1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)

	waitFor(t, func() bool { return m.RemoteAccess(ctx).State == plugin.RemoteAccessStateRunning }, "应进入 running")

	st := m.RemoteAccess(ctx)
	require.Equal(t, plugin.RemoteAccessKindPublic, st.Endpoints[0].Kind)
	require.Contains(t, st.Endpoints[0].Label, "Funnel")

	_, _, _, funnel, _ := fake.status()
	require.True(t, funnel)
}

func TestManager_NeedsLogin(t *testing.T) {
	restoreTimers := fastTimers()
	defer restoreTimers()

	store := &memStore{}
	store.set("mode", ModeTailnet)

	fake := &fakeBackend{
		info:      &UpInfo{DNSName: "krss.tailnet.ts.net", CertDomains: []string{"krss.tailnet.ts.net"}},
		upRelease: make(chan struct{}),
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	fake.ln = ln

	m := newTestManager(t, store, func(Config) (Backend, error) { return fake, nil }, "http://127.0.0.1:1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)

	waitFor(t, func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return fake.loginLink != nil
	}, "应捕获登录链接回调")

	fake.mu.Lock()
	fake.loginLink("https://login.tailscale.com/a/abc123")
	fake.mu.Unlock()

	waitFor(t, func() bool { return m.RemoteAccess(ctx).State == plugin.RemoteAccessStateNeedsLogin }, "应进入 needs_login")
	st := m.RemoteAccess(ctx)
	require.Len(t, st.Endpoints, 1)
	require.Equal(t, plugin.RemoteAccessKindLogin, st.Endpoints[0].Kind)
	require.Equal(t, "https://login.tailscale.com/a/abc123", st.Endpoints[0].URL)

	close(fake.upRelease)
	waitFor(t, func() bool { return m.RemoteAccess(ctx).State == plugin.RemoteAccessStateRunning }, "登录后应回到 running")
}

func TestManager_ErrorHTTPS(t *testing.T) {
	restoreTimers := fastTimers()
	defer restoreTimers()

	store := &memStore{}
	store.set("mode", ModeTailnet)

	fake := &fakeBackend{upErr: errors.New("tsnet: you must enable HTTPS in the admin panel to proceed")}

	m := newTestManager(t, store, func(Config) (Backend, error) { return fake, nil }, "http://127.0.0.1:1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)

	waitFor(t, func() bool { return m.RemoteAccess(ctx).State == plugin.RemoteAccessStateError }, "应进入 error")
	st := m.RemoteAccess(ctx)
	require.Contains(t, st.Message, "HTTPS")
	require.NotContains(t, st.Message, "tsnet:")
}

func TestManager_ErrorMapsKnownCauses(t *testing.T) {
	cases := map[string]string{
		"you must enable MagicDNS in the DNS page": "MagicDNS",
		`"funnel" node attribute not set`:          "funnel",
		"port 443 is not allowed for funnel":      "Funnel",
		"invalid auth key: unauthorized":           "Auth Key",
		"permission denied: state dir":             "目录",
	}
	for raw, want := range cases {
		require.Contains(t, classifyError(errors.New(raw), ""), want)
	}
}

func TestManager_RestartOnConfigChange(t *testing.T) {
	restoreTimers := fastTimers()
	defer restoreTimers()

	store := &memStore{}
	store.set("mode", ModeTailnet)

	var mu sync.Mutex
	var backends []*fakeBackend
	mk := func(cfg Config) (Backend, error) {
		b := &fakeBackend{info: &UpInfo{DNSName: "krss.tailnet.ts.net", CertDomains: []string{"krss.tailnet.ts.net"}}}
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		b.ln = ln
		mu.Lock()
		backends = append(backends, b)
		mu.Unlock()
		return b, nil
	}

	m := newTestManager(t, store, mk, "http://127.0.0.1:1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)

	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(backends) == 1
	}, "应创建第一个后端")
	waitFor(t, func() bool { return m.RemoteAccess(ctx).State == plugin.RemoteAccessStateRunning }, "首实例应 running")

	// 改模式 → 防抖后旧实例关闭、新实例起来。
	store.set("mode", ModeFunnel)
	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(backends) == 2 && backends[0].closed
	}, "应重启到第二个后端")

	waitFor(t, func() bool { return m.RemoteAccess(ctx).State == plugin.RemoteAccessStateRunning }, "新实例应 running")
	mu.Lock()
	require.True(t, backends[1].funnel)
	mu.Unlock()
}

func TestManager_AuthKeyNotLeaked(t *testing.T) {
	restoreTimers := fastTimers()
	defer restoreTimers()

	const secret = "tskey-secret-1234567890"
	store := &memStore{}
	store.set("mode", ModeTailnet)
	store.set("authKey", secret)

	fake := &fakeBackend{upErr: errors.New("control: invalid auth key")}

	m := newTestManager(t, store, func(Config) (Backend, error) { return fake, nil }, "http://127.0.0.1:1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)

	waitFor(t, func() bool { return m.RemoteAccess(ctx).State == plugin.RemoteAccessStateError }, "应进入 error")
	st := m.RemoteAccess(ctx)
	require.NotContains(t, st.Message, secret)
	for _, ep := range st.Endpoints {
		require.NotContains(t, ep.URL, secret)
	}
}

func TestManager_RetriesAfterTransientFailure(t *testing.T) {
	restoreTimers := fastTimers()
	defer restoreTimers()

	store := &memStore{}
	store.set("mode", ModeTailnet)

	fake := &fakeBackend{
		info:    &UpInfo{DNSName: "krss.tailnet.ts.net", CertDomains: []string{"krss.tailnet.ts.net"}},
		failUp:  1, // 第一次 Up 瞬时失败，退避后第二次成功
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	fake.ln = ln

	m := newTestManager(t, store, func(Config) (Backend, error) { return fake, nil }, "http://127.0.0.1:1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)

	waitFor(t, func() bool { return m.RemoteAccess(ctx).State == plugin.RemoteAccessStateRunning }, "退避重试后应回到 running")

	fake.mu.Lock()
	require.Equal(t, 2, fake.upAttempt, "应在重试后完成第二次 Up")
	fake.mu.Unlock()
}

func TestClassifyErrorScrubsSecrets(t *testing.T) {
	const secret = "tskey-secret-1234567890"

	// 原始错误直接带出了 Auth Key 值。
	msg := classifyError(errors.New("control: boom "+secret+" also tskey-auth-ABCdef123456789"), secret)
	require.NotContains(t, msg, secret)
	require.NotContains(t, msg, "tskey-auth-ABCdef123456789")

	// URL 敏感查询参数被掩掉。
	scrubbed := scrubSecrets("dial https://example.com/up?token=zzzz-secret&mode=tailnet", "")
	require.NotContains(t, scrubbed, "zzzz-secret")
	require.Contains(t, scrubbed, "mode=tailnet")

	// 已知类别映射不受脱敏影响。
	require.Contains(t, classifyError(errors.New("invalid auth key: unauthorized"), secret), "Auth Key")
}

func TestManager_WarmCertificateCalledBeforeRunning(t *testing.T) {
	restoreTimers := fastTimers()
	defer restoreTimers()

	store := &memStore{}
	store.set("mode", ModeTailnet)

	fake := &fakeBackend{info: &UpInfo{DNSName: "krss.tailnet.ts.net", CertDomains: []string{"krss.tailnet.ts.net"}}}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	fake.ln = ln

	m := newTestManager(t, store, func(Config) (Backend, error) { return fake, nil }, "http://127.0.0.1:1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)

	waitFor(t, func() bool { return m.RemoteAccess(ctx).State == plugin.RemoteAccessStateRunning }, "应进入 running")
	require.Equal(t, 1, fake.warmCount(), "宣布 running 前应先预热证书")
	fake.mu.Lock()
	require.True(t, fake.httpOpen, "应在 tailnet 内网开 :80 跳转监听")
	fake.mu.Unlock()
}

func TestManager_RedirectPreservesPathQuery(t *testing.T) {
	restoreTimers := fastTimers()
	defer restoreTimers()

	store := &memStore{}
	store.set("mode", ModeTailnet)

	fake := &fakeBackend{info: &UpInfo{DNSName: "krss.tailnet.ts.net", CertDomains: []string{"krss.tailnet.ts.net"}}}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	fake.ln = ln
	httpLn, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	fake.httpLn = httpLn

	m := newTestManager(t, store, func(Config) (Backend, error) { return fake, nil }, "http://127.0.0.1:1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)

	waitFor(t, func() bool { return m.RemoteAccess(ctx).State == plugin.RemoteAccessStateRunning }, "应进入 running")

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequest(http.MethodGet, "http://"+httpLn.Addr().String()+"/feed?x=1", nil)
	require.NoError(t, err)
	req.Host = "krss.tailnet.ts.net"
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, http.StatusMovedPermanently, resp.StatusCode)
	require.Equal(t, "https://krss.tailnet.ts.net/feed?x=1", resp.Header.Get("Location"))
}

func TestManager_WarmCertificateFails(t *testing.T) {
	restoreTimers := fastTimers()
	defer restoreTimers()

	store := &memStore{}
	store.set("mode", ModeTailnet)

	fake := &fakeBackend{
		info:    &UpInfo{DNSName: "krss.tailnet.ts.net", CertDomains: []string{"krss.tailnet.ts.net"}},
		warmErr: errors.New("control: cert issuance failed"),
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	fake.ln = ln

	m := newTestManager(t, store, func(Config) (Backend, error) { return fake, nil }, "http://127.0.0.1:1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)

	waitFor(t, func() bool { return m.RemoteAccess(ctx).State == plugin.RemoteAccessStateError }, "预热失败应进入 error")
	require.Contains(t, m.RemoteAccess(ctx).Message, "证书")
}

func TestManager_EmptyCertDomains(t *testing.T) {
	restoreTimers := fastTimers()
	defer restoreTimers()

	store := &memStore{}
	store.set("mode", ModeTailnet)

	fake := &fakeBackend{info: &UpInfo{DNSName: "krss.tailnet.ts.net"}}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	fake.ln = ln

	m := newTestManager(t, store, func(Config) (Backend, error) { return fake, nil }, "http://127.0.0.1:1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)

	waitFor(t, func() bool { return m.RemoteAccess(ctx).State == plugin.RemoteAccessStateError }, "CertDomains 为空应进入 error")
	require.Contains(t, m.RemoteAccess(ctx).Message, "HTTPS 证书域名")
}

func TestManager_UnconfiguredUpstream(t *testing.T) {
	restoreTimers := fastTimers()
	defer restoreTimers()

	m := newTestManager(t, &memStore{}, func(Config) (Backend, error) {
		return &fakeBackend{}, nil
	}, "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)

	waitFor(t, func() bool { return m.RemoteAccess(ctx).State == plugin.RemoteAccessStateError }, "缺上游地址应报错")
	require.Contains(t, m.RemoteAccess(ctx).Message, "KRSS_PLUGIN_API")
}

