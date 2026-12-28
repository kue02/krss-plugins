package cf

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/kue02/krss/sdk/plugin"
)

// Options 装配 Manager 的可调项；测试可注入 fake runner 与日志收集。
type Options struct {
	Runner       Runner
	Logger       func(format string, args ...any)
	PollInterval time.Duration
	// RetryBase / RetryMax 普通故障（网络不可达等）异常退出后的重试退避基数与上限
	// （默认 5s / 60s，指数退避）。
	RetryBase time.Duration
	RetryMax  time.Duration
	// RateRetryBase / RateRetryMax 限流（429 / error code 1015）专用退避（默认 2min / 20min，
	// 指数退避）：1015 是边缘按出口 IP 限流，短时间反复 POST 会延长封禁窗口，必须把间隔拉长；
	// 只有配置变更 / 用户重新保存才立即重置重试。
	RateRetryBase time.Duration
	RateRetryMax  time.Duration
}

// Manager 后台管理器：轮询插件设置，配置变化时重启隧道；维护一份并发安全的状态快照，
// RemoteAccessProvider 只读这份快照（宿主单次调用 1–2s 超时，不能在接口里阻塞等待）。
type Manager struct {
	runner        Runner
	logf          func(format string, args ...any)
	poll          time.Duration
	retryBase     time.Duration
	retryMax      time.Duration
	rateRetryBase time.Duration
	rateRetryMax  time.Duration

	mu    sync.Mutex
	store plugin.SettingsStore

	status plugin.RemoteAccessStatus
	cfg    Config
	hasCfg bool
	// lastErrKind 最近一条日志行归类出的错误类别（如 429 / 1015 出口 IP 限流）：cloudflared 退出时
	// RunContext 返回的是底层 JSON/网络错误，onRunnerExit 优先用它给出人话中文文案。
	lastErrKind string
	// failCount / retryAt 异常退出后的指数退避重试（配置变更立即重置）。
	failCount int
	retryAt   time.Time

	cancel context.CancelFunc
	done   chan struct{}
}

// NewManager 造管理器。
func NewManager(opts Options) *Manager {
	if opts.Runner == nil {
		opts.Runner = NewCloudflaredRunner()
	}
	if opts.Logger == nil {
		opts.Logger = func(string, ...any) {}
	}
	if opts.PollInterval <= 0 {
		opts.PollInterval = 2 * time.Second
	}
	if opts.RetryBase <= 0 {
		opts.RetryBase = 5 * time.Second
	}
	if opts.RetryMax < opts.RetryBase {
		opts.RetryMax = 60 * time.Second
	}
	if opts.RateRetryBase <= 0 {
		opts.RateRetryBase = 2 * time.Minute
	}
	if opts.RateRetryMax < opts.RateRetryBase {
		opts.RateRetryMax = 20 * time.Minute
	}
	return &Manager{
		runner:        opts.Runner,
		logf:          opts.Logger,
		poll:          opts.PollInterval,
		retryBase:     opts.RetryBase,
		retryMax:      opts.RetryMax,
		rateRetryBase: opts.RateRetryBase,
		rateRetryMax:  opts.RateRetryMax,
	}
}

// SetStore 注入插件设置存储（实现 plugin.SettingsReceiver）。
func (m *Manager) SetStore(store plugin.SettingsStore) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.store = store
}

// Status 返回当前远程访问状态快照（只读、并发安全、不阻塞）。
func (m *Manager) Status() plugin.RemoteAccessStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.status
	if len(out.Endpoints) > 0 {
		out.Endpoints = append([]plugin.RemoteAccessEndpoint(nil), out.Endpoints...)
	}
	return out
}

// Run 驱动后台轮询与生命周期；阻塞到 ctx 取消。
func (m *Manager) Run(ctx context.Context) {
	ticker := time.NewTicker(m.poll)
	defer ticker.Stop()

	m.reconcile(ctx)
	for {
		select {
		case <-ctx.Done():
			m.stopCurrent()
			return
		case <-ticker.C:
			m.reconcile(ctx)
		}
	}
}

// reconcile 读设置并按配置对齐隧道：无变化跳过；有变化停旧启新。
func (m *Manager) reconcile(ctx context.Context) {
	m.mu.Lock()
	cfg := ReadConfig(ctx, m.store)
	if cfg.Equals(m.cfg) {
		// 配置没变：正在跑就跳过；异常退出后在退避窗口内等一等，窗口到了再重试。
		if m.hasCfg || time.Now().Before(m.retryAt) {
			m.mu.Unlock()
			return
		}
	} else {
		// 配置变了：清掉退避，立即按新配置对齐。
		m.failCount = 0
		m.retryAt = time.Time{}
	}
	m.mu.Unlock()

	m.stopCurrent()

	m.mu.Lock()
	m.cfg = cfg
	m.hasCfg = true
	m.retryAt = time.Time{}
	switch {
	case !cfg.Configured():
		m.status = unconfiguredStatus(cfg)
	default:
		child, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		runner := m.runner
		m.cancel = cancel
		m.done = done
		m.status = startingStatus(cfg)
		sink := &managerSink{m: m}
		// 闭包只引用局部快照（done/child/cfg/runner/sink），不碰 m.cancel/m.done/m.cfg：
		// stopCurrent 会把字段置 nil，闭包读字段就会数据竞态，极端情况下 close(nil) panic。
		go func() {
			defer close(done)
			m.onRunnerExit(cfg, runner.Run(child, cfg, sink))
		}()
	}
	m.mu.Unlock()
}

// stopCurrent 停掉当前隧道并等其 goroutine 退出；不持锁等待，避免 runner 回写状态时死锁。
func (m *Manager) stopCurrent() {
	m.mu.Lock()
	cancel := m.cancel
	done := m.done
	m.cancel = nil
	m.done = nil
	m.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

// onRunnerExit 隧道 goroutine 退出后的收尾：归类退出错误，刷新状态快照。
// 退出后标记配置“待重对齐”，下一轮轮询自动重连（崩溃不立即循环重启，留一个轮询间隔）。
func (m *Manager) onRunnerExit(cfg Config, runErr error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hasCfg = false
	lastKind := m.lastErrKind
	m.lastErrKind = ""

	switch {
	case runErr == nil || errors.Is(runErr, context.Canceled):
		// 主动取消（配置变更 / 进程退出）：不算错误，不刷错误状态。
		m.failCount = 0
		m.retryAt = time.Time{}
		m.status = plugin.RemoteAccessStatus{
			State:   plugin.RemoteAccessStateStopped,
			Message: "隧道已停止。",
		}
	default:
		kind := lastKind
		if kind == "" {
			kind = classifyLine(runErr.Error())
		}
		// 限流用更长的独立退避，避免反复 POST 延长 1015 封禁窗口；普通故障保持 5s→60s。
		base, max := m.retryBase, m.retryMax
		if kind == errKindRate {
			base, max = m.rateRetryBase, m.rateRetryMax
		}
		m.failCount++
		backoff := base << (m.failCount - 1)
		if backoff <= 0 || backoff > max {
			backoff = max
		}
		m.retryAt = time.Now().Add(backoff)
		if kind != "" {
			m.status = plugin.RemoteAccessStatus{State: plugin.RemoteAccessStateError, Message: errorMessage(kind)}
		} else {
			m.status = plugin.RemoteAccessStatus{
				State:   plugin.RemoteAccessStateError,
				Message: "隧道启动失败：" + truncate(runErr.Error(), 160),
			}
		}
		m.logf("cloudflared 退出：%s", m.redactLocked(runErr.Error()))
	}
}

// handleLine 处理一条隧道日志行：回写插件日志（脱敏），再按事件刷新状态。
func (m *Manager) handleLine(line string) {
	m.mu.Lock()
	m.logf("%s", m.redactLocked(line))
	ev := parseLine(line)
	switch {
	case ev.QuickURL != "" && m.cfg.Mode == ModeQuick:
		m.status = plugin.RemoteAccessStatus{
			State:   plugin.RemoteAccessStateRunning,
			Message: "临时隧道已运行；地址可能需要片刻才能访问。",
			Endpoints: []plugin.RemoteAccessEndpoint{{
				Label: "临时隧道",
				URL:   ev.QuickURL,
				Kind:  plugin.RemoteAccessKindPublic,
			}},
		}
	case ev.Registered && m.cfg.Mode == ModeToken:
		m.markRunningLocked()
	case ev.ErrorKind != "":
		m.lastErrKind = ev.ErrorKind
		m.status = plugin.RemoteAccessStatus{
			State:   plugin.RemoteAccessStateError,
			Message: errorMessage(ev.ErrorKind),
		}
	}
	m.mu.Unlock()
}

// markRunningLocked token 模式连上后的 running 状态：有访问地址就列 endpoint，没有就提示填写。
func (m *Manager) markRunningLocked() {
	st := plugin.RemoteAccessStatus{State: plugin.RemoteAccessStateRunning}
	if m.cfg.URL != "" {
		st.Endpoints = []plugin.RemoteAccessEndpoint{{
			Label: "自有域名",
			URL:   m.cfg.URL,
			Kind:  plugin.RemoteAccessKindPublic,
		}}
	} else {
		st.Message = "隧道已连接；请在设置里填写对外访问地址（如 https://krss.example.com）。"
	}
	m.status = st
}

// redactLocked 把日志里的 token 原值打码；调用方必须持锁。
func (m *Manager) redactLocked(line string) string {
	if m.cfg.Token == "" {
		return line
	}
	return strings.ReplaceAll(line, m.cfg.Token, "••••")
}

// unconfiguredStatus 未配置状态。
func unconfiguredStatus(cfg Config) plugin.RemoteAccessStatus {
	if cfg.Mode == ModeToken {
		return plugin.RemoteAccessStatus{
			State:   plugin.RemoteAccessStateUnconfigured,
			Message: "请填写命名隧道的 Tunnel token。",
		}
	}
	return plugin.RemoteAccessStatus{
		State:   plugin.RemoteAccessStateUnconfigured,
		Message: "尚未配置隧道。",
	}
}

// startingStatus 启动中状态。
func startingStatus(cfg Config) plugin.RemoteAccessStatus {
	if cfg.Mode == ModeToken {
		return plugin.RemoteAccessStatus{State: plugin.RemoteAccessStateStarting, Message: "正在连接命名隧道…"}
	}
	return plugin.RemoteAccessStatus{State: plugin.RemoteAccessStateStarting, Message: "正在创建临时隧道…地址分配后显示。"}
}

func truncate(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

// managerSink 把 runner 日志行转给 Manager。
type managerSink struct{ m *Manager }

func (s *managerSink) Line(line string) { s.m.handleLine(line) }
