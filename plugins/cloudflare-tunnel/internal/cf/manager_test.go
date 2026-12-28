package cf

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/kue02/krss/sdk/plugin"
)

// fakeRunner 记录启动次数，启动时回显预置日志行，然后阻塞到 ctx 取消。
type fakeRunner struct {
	mu     sync.Mutex
	runs   int
	emit   []string
	sink   LogSink
	runCtx context.Context
}

func (f *fakeRunner) Run(ctx context.Context, cfg Config, sink LogSink) error {
	f.mu.Lock()
	f.runs++
	f.sink = sink
	f.runCtx = ctx
	emit := f.emit
	f.mu.Unlock()

	for _, line := range emit {
		sink.Line(line)
	}
	<-ctx.Done()
	return ctx.Err()
}

func (f *fakeRunner) runCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.runs
}

func newTestManager(store plugin.SettingsStore, runner Runner, logBuf *strings.Builder) *Manager {
	return NewManager(Options{
		Runner:       runner,
		PollInterval: 30 * time.Millisecond,
		RetryBase:    50 * time.Millisecond,
		RetryMax:     200 * time.Millisecond,
		Logger:       func(format string, args ...any) { logBuf.WriteString(fmt.Sprintf(format, args...)) },
	})
}

func TestManager_QuickTunnelRunning(t *testing.T) {
	store := newStore(map[string]string{"plugin.cloudflare-tunnel.mode": "quick"})
	runner := &fakeRunner{emit: []string{"https://magic-pony-1234.trycloudflare.com"}}
	logBuf := &strings.Builder{}
	mgr := newTestManager(store, runner, logBuf)
	mgr.SetStore(store)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go mgr.Run(ctx)

	require.Eventually(t, func() bool {
		st := mgr.Status()
		return st.State == plugin.RemoteAccessStateRunning &&
			len(st.Endpoints) == 1 &&
			st.Endpoints[0].URL == "https://magic-pony-1234.trycloudflare.com"
	}, 2*time.Second, 20*time.Millisecond)

	st := mgr.Status()
	require.Equal(t, "临时隧道", st.Endpoints[0].Label)
	require.Equal(t, plugin.RemoteAccessKindPublic, st.Endpoints[0].Kind)
}

func TestManager_TokenRegisteredWithURL(t *testing.T) {
	store := newStore(map[string]string{
		"plugin.cloudflare-tunnel.mode":  "token",
		"plugin.cloudflare-tunnel.token": "t-abc-secret",
		"plugin.cloudflare-tunnel.url":   "https://krss.example.com",
	})
	runner := &fakeRunner{emit: []string{"Registered tunnel connection connIndex=0"}}
	logBuf := &strings.Builder{}
	mgr := newTestManager(store, runner, logBuf)
	mgr.SetStore(store)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go mgr.Run(ctx)

	require.Eventually(t, func() bool {
		st := mgr.Status()
		return st.State == plugin.RemoteAccessStateRunning &&
			len(st.Endpoints) == 1 &&
			st.Endpoints[0].URL == "https://krss.example.com"
	}, 2*time.Second, 20*time.Millisecond)

	st := mgr.Status()
	require.Equal(t, "自有域名", st.Endpoints[0].Label)
	require.Empty(t, st.Message)
}

func TestManager_TokenRegisteredEmptyURL(t *testing.T) {
	store := newStore(map[string]string{
		"plugin.cloudflare-tunnel.mode":  "token",
		"plugin.cloudflare-tunnel.token": "t-abc-secret",
	})
	runner := &fakeRunner{emit: []string{"Registered tunnel connection"}}
	logBuf := &strings.Builder{}
	mgr := newTestManager(store, runner, logBuf)
	mgr.SetStore(store)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go mgr.Run(ctx)

	require.Eventually(t, func() bool {
		st := mgr.Status()
		return st.State == plugin.RemoteAccessStateRunning && len(st.Endpoints) == 0
	}, 2*time.Second, 20*time.Millisecond)

	st := mgr.Status()
	require.Contains(t, st.Message, "访问地址")
}

func TestManager_UnconfiguredTokenMissing(t *testing.T) {
	store := newStore(map[string]string{
		"plugin.cloudflare-tunnel.mode": "token",
	})
	runner := &fakeRunner{}
	logBuf := &strings.Builder{}
	mgr := newTestManager(store, runner, logBuf)
	mgr.SetStore(store)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go mgr.Run(ctx)

	require.Eventually(t, func() bool {
		return mgr.Status().State == plugin.RemoteAccessStateUnconfigured
	}, 2*time.Second, 20*time.Millisecond)
	require.Equal(t, 0, runner.runCount())
}

func TestManager_RestartOnConfigChange(t *testing.T) {
	store := newStore(map[string]string{"plugin.cloudflare-tunnel.mode": "quick"})
	runner := &fakeRunner{}
	logBuf := &strings.Builder{}
	mgr := newTestManager(store, runner, logBuf)
	mgr.SetStore(store)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go mgr.Run(ctx)

	require.Eventually(t, func() bool { return runner.runCount() == 1 }, 2*time.Second, 20*time.Millisecond)

	_ = store.Set(context.Background(), "plugin.cloudflare-tunnel.mode", "token")
	_ = store.Set(context.Background(), "plugin.cloudflare-tunnel.token", "t-abc-secret")

	require.Eventually(t, func() bool { return runner.runCount() == 2 }, 2*time.Second, 20*time.Millisecond)
}

func TestManager_TokenNeverLeaked(t *testing.T) {
	const secret = "t-abc-secret-token"
	store := newStore(map[string]string{
		"plugin.cloudflare-tunnel.mode":  "token",
		"plugin.cloudflare-tunnel.token": secret,
	})
	runner := &fakeRunner{emit: []string{"connecting with token " + secret, "Registered tunnel connection"}}
	logBuf := &strings.Builder{}
	mgr := newTestManager(store, runner, logBuf)
	mgr.SetStore(store)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go mgr.Run(ctx)

	require.Eventually(t, func() bool {
		return mgr.Status().State == plugin.RemoteAccessStateRunning
	}, 2*time.Second, 20*time.Millisecond)

	// 日志与状态快照都不得包含 token 原值。
	require.NotContains(t, logBuf.String(), secret)
	st := mgr.Status()
	require.NotContains(t, st.Message, secret)
	for _, ep := range st.Endpoints {
		require.NotContains(t, ep.URL, secret)
	}
}

func TestManager_ErrorLineRateLimited(t *testing.T) {
	store := newStore(map[string]string{"plugin.cloudflare-tunnel.mode": "quick"})
	runner := &fakeRunner{emit: []string{"error: 429 Too Many Requests"}}
	logBuf := &strings.Builder{}
	mgr := newTestManager(store, runner, logBuf)
	mgr.SetStore(store)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go mgr.Run(ctx)

	require.Eventually(t, func() bool {
		st := mgr.Status()
		return st.State == plugin.RemoteAccessStateError
	}, 2*time.Second, 20*time.Millisecond)

	require.Contains(t, mgr.Status().Message, "429")
}

func TestManager_CancelStopsRunner(t *testing.T) {
	store := newStore(map[string]string{"plugin.cloudflare-tunnel.mode": "quick"})
	runner := &fakeRunner{}
	logBuf := &strings.Builder{}
	mgr := newTestManager(store, runner, logBuf)
	mgr.SetStore(store)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { mgr.Run(ctx); close(done) }()

	require.Eventually(t, func() bool { return runner.runCount() == 1 }, 2*time.Second, 20*time.Millisecond)
	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("ctx 取消后 Manager 未退出")
	}
}

// TestManager_RestartAndStopConcurrent 回归：热重启（stopCurrent 置 nil + 等旧 goroutine 收尾）
// 与状态读取、进程退出并发跑，不得出现数据竞态或 close(nil channel) panic。
func TestManager_RestartAndStopConcurrent(t *testing.T) {
	store := newStore(map[string]string{"plugin.cloudflare-tunnel.mode": "quick"})
	runner := &fakeRunner{}
	logBuf := &strings.Builder{}
	mgr := newTestManager(store, runner, logBuf)
	mgr.SetStore(store)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { mgr.Run(ctx); close(done) }()

	require.Eventually(t, func() bool { return runner.runCount() == 1 }, 2*time.Second, 20*time.Millisecond)

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	// 反复改配置触发热重启。
	go func() {
		defer wg.Done()
		i := 0
		for {
			select {
			case <-stop:
				return
			default:
				i++
				if i%2 == 0 {
					_ = store.Set(context.Background(), "plugin.cloudflare-tunnel.mode", "quick")
				} else {
					_ = store.Set(context.Background(), "plugin.cloudflare-tunnel.mode", "token")
					_ = store.Set(context.Background(), "plugin.cloudflare-tunnel.token", "t-abc-secret")
				}
				time.Sleep(5 * time.Millisecond)
			}
		}
	}()
	// 并发读状态快照。
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				_ = mgr.Status()
				time.Sleep(time.Millisecond)
			}
		}
	}()

	time.Sleep(300 * time.Millisecond)
	close(stop)
	wg.Wait()

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("ctx 取消后 Manager 未退出")
	}
}

func TestManager_StatusConcurrentSafe(t *testing.T) {
	store := newStore(map[string]string{"plugin.cloudflare-tunnel.mode": "quick"})
	runner := &fakeRunner{}
	logBuf := &strings.Builder{}
	mgr := newTestManager(store, runner, logBuf)
	mgr.SetStore(store)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go mgr.Run(ctx)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				_ = mgr.Status()
			}
		}()
	}
	wg.Wait()
}

// exitErrRunner 发完预置日志行后立即返回固定错误（模拟 cloudflared 在 429 限流时退出）。
type exitErrRunner struct {
	emit []string
	err  error
}

func (r exitErrRunner) Run(_ context.Context, _ Config, sink LogSink) error {
	for _, line := range r.emit {
		sink.Line(line)
	}
	return r.err
}

// TestManager_RunnerExitPrefersClassifiedLogError：日志行已归类为 429 限流时，退出错误
// 即使只是底层 JSON 解析错误，状态文案也应给人话中文限流提示，而不是把英文原始错误丢给用户。
func TestManager_RunnerExitPrefersClassifiedLogError(t *testing.T) {
	store := newStore(map[string]string{"plugin.cloudflare-tunnel.mode": "quick"})
	runner := exitErrRunner{
		emit: []string{
			`ERR Error unmarshaling QuickTunnel response: error code: 1015`,
			`error="invalid character 'e' looking for beginning of value" status_code="429 Too Many Requests"`,
		},
		err: fmt.Errorf("failed to unmarshal quick Tunnel: invalid character 'e' looking for beginning of value"),
	}
	logBuf := &strings.Builder{}
	mgr := newTestManager(store, runner, logBuf)
	mgr.SetStore(store)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go mgr.Run(ctx)

	require.Eventually(t, func() bool {
		st := mgr.Status()
		return st.State == plugin.RemoteAccessStateError && strings.Contains(st.Message, "429")
	}, 2*time.Second, 20*time.Millisecond)
	require.NotContains(t, mgr.Status().Message, "invalid character")
}

// TestManager_FailedExitBacksOff：runner 异常退出后不立刻重跑，退避窗口内保持 error 状态，
// 窗口过后才重试；配置变更则立即重置退避。
func TestManager_FailedExitBacksOff(t *testing.T) {
	store := newStore(map[string]string{"plugin.cloudflare-tunnel.mode": "quick"})
	runner := &countingFailRunner{fail: 2}
	logBuf := &strings.Builder{}
	mgr := NewManager(Options{
		Runner:       runner,
		PollInterval: 10 * time.Millisecond,
		RetryBase:    120 * time.Millisecond,
		RetryMax:     400 * time.Millisecond,
		Logger:       func(format string, args ...any) { logBuf.WriteString(fmt.Sprintf(format, args...)) },
	})
	mgr.SetStore(store)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	start := time.Now()
	go mgr.Run(ctx)

	// 首轮失败后进入退避：120ms 窗口内不应出现第二次尝试。
	require.Eventually(t, func() bool { return runner.count() >= 1 }, time.Second, 10*time.Millisecond)
	time.Sleep(60 * time.Millisecond)
	require.Equal(t, 1, runner.count(), "退避窗口内不应立刻重试")
	// 窗口过后第二次尝试（同样失败），第三次要等 240ms 退避。
	require.Eventually(t, func() bool { return runner.count() >= 2 }, time.Second, 10*time.Millisecond)
	require.GreaterOrEqual(t, time.Since(start), 100*time.Millisecond)
	st := mgr.Status()
	require.Equal(t, plugin.RemoteAccessStateError, st.State)
}

// TestManager_RateBackoffLongerThanNormal：限流（429 / error code 1015）首轮退避显著长于
// 普通网络错误；两类故障各自走自己的指数退避与上限。
func TestManager_RateBackoffLongerThanNormal(t *testing.T) {
	logBuf := &strings.Builder{}
	mgr := NewManager(Options{
		Runner:        &fakeRunner{},
		PollInterval:  time.Second,
		RetryBase:     100 * time.Millisecond,
		RetryMax:      500 * time.Millisecond,
		RateRetryBase: 2 * time.Minute,
		RateRetryMax:  20 * time.Minute,
		Logger:        func(format string, args ...any) { logBuf.WriteString(fmt.Sprintf(format, args...)) },
	})

	// 普通网络错误：首轮退避 = RetryBase ≈ 100ms。
	mgr.onRunnerExit(Config{Mode: ModeQuick}, fmt.Errorf("dial tcp 192.0.2.1:443: connection refused"))
	mgr.mu.Lock()
	normalBackoff := time.Until(mgr.retryAt)
	mgr.mu.Unlock()
	require.Less(t, normalBackoff, 500*time.Millisecond)

	// 限流错误：首轮退避 = RateRetryBase ≈ 2min，明显大于普通故障。
	mgr.mu.Lock()
	mgr.failCount = 0
	mgr.mu.Unlock()
	mgr.onRunnerExit(Config{Mode: ModeQuick}, fmt.Errorf("error code: 1015"))
	mgr.mu.Lock()
	rateBackoff := time.Until(mgr.retryAt)
	mgr.mu.Unlock()
	require.GreaterOrEqual(t, rateBackoff, 2*time.Minute-500*time.Millisecond)
	require.Greater(t, rateBackoff, normalBackoff)
}

// TestManager_ConfigChangeResetsBackoff：故障进入退避窗口后，变更配置（用户重新保存）
// 应立即清掉退避并重连，而不是等到退避窗口结束。
func TestManager_ConfigChangeResetsBackoff(t *testing.T) {
	store := newStore(map[string]string{"plugin.cloudflare-tunnel.mode": "quick"})
	runner := &countingFailRunner{}
	logBuf := &strings.Builder{}
	mgr := NewManager(Options{
		Runner:       runner,
		PollInterval: 10 * time.Millisecond,
		RetryBase:    500 * time.Millisecond, // 长退避窗口，未重置时 300ms 内不会第二次尝试
		RetryMax:     time.Second,
		Logger:       func(format string, args ...any) { logBuf.WriteString(fmt.Sprintf(format, args...)) },
	})
	mgr.SetStore(store)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go mgr.Run(ctx)

	require.Eventually(t, func() bool { return runner.count() >= 1 }, time.Second, 10*time.Millisecond)

	// 仍在退避窗口内：改配置（quick → token）应立即触发第二次尝试。
	_ = store.Set(ctx, "plugin.cloudflare-tunnel.mode", "token")
	_ = store.Set(ctx, "plugin.cloudflare-tunnel.token", "t-abc-secret")
	require.Eventually(t, func() bool { return runner.count() >= 2 }, 300*time.Millisecond, 10*time.Millisecond)
}

type countingFailRunner struct {
	mu   sync.Mutex
	n    int
	fail int
}

func (r *countingFailRunner) Run(_ context.Context, _ Config, _ LogSink) error {
	r.mu.Lock()
	r.n++
	r.mu.Unlock()
	return fmt.Errorf("connect failed")
}

func (r *countingFailRunner) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.n
}
