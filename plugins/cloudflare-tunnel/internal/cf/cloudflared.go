package cf

import (
	"bufio"
	"context"
	"os"
	"strings"

	"github.com/cloudflare/cloudflared/cmd/cloudflared/cliutil"
	"github.com/cloudflare/cloudflared/cmd/cloudflared/tunnel"
	"github.com/urfave/cli/v2"
)

// cloudflaredVersion 嵌入的 cloudflared 版本（对应 tag 2026.3.0 的 pseudo-version）。
const cloudflaredVersion = "2026.3.0"

// NewCloudflaredRunner 造真实 runner：把官方 cloudflared 嵌进本进程，不派生子进程。
func NewCloudflaredRunner() Runner { return cloudflaredRunner{} }

type cloudflaredRunner struct{}

// Run 按简报验证过的最小装配复刻 cloudflared 官方 main：
//
//	cliutil.GetBuildInfo → tunnel.Init → cli.App{Flags, Commands} → RunContext
//
// stderr 通过 os.Pipe 接管：cloudflared 的 zerolog console writer 在 logger 构造时取
// os.Stderr（logger/create.go），所以在 RunContext 之前替换即可抓到全部日志行。
func (cloudflaredRunner) Run(ctx context.Context, cfg Config, sink LogSink) error {
	// 与 cloudflared 官方 main 一致：禁用 QUIC ECN 探测。
	os.Setenv("QUIC_GO_DISABLE_ECN", "1")

	bInfo := cliutil.GetBuildInfo("", cloudflaredVersion)
	graceShutdownC := make(chan struct{})
	tunnel.Init(bInfo, graceShutdownC)

	app := &cli.App{
		Name:     "cloudflared",
		Version:  cloudflaredVersion,
		Flags:    tunnel.Flags(),
		Commands: tunnel.Commands(),
	}

	args := buildArgs(cfg)

	reader, writer, err := os.Pipe()
	if err != nil {
		return err
	}
	oldStderr := os.Stderr
	os.Stderr = writer

	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		scanner := bufio.NewScanner(reader)
		// 日志行可能较长（banner / 配置 dump），放大扫描缓冲。
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)
		for scanner.Scan() {
			sink.Line(scanner.Text())
		}
	}()

	// 无论正常退出还是出错，都回收 pipe 并恢复原 stderr，避免日志串到下一次启动。
	defer func() {
		_ = writer.Close()
		<-readDone
		os.Stderr = oldStderr
	}()

	return app.RunContext(ctx, args)
}

// buildArgs 拼命令行参数。origin 取宿主注入的 KRSS_PLUGIN_API（形如 http://127.0.0.1:8090）。
func buildArgs(cfg Config) []string {
	common := []string{
		"cloudflared", "tunnel",
		"--no-autoupdate",
		"--protocol", "http2",
		"--metrics", "127.0.0.1:0", // 端口 0 = 随机空闲端口，避免固定端口冲突
	}
	if cfg.Mode == ModeToken {
		return append(common, "run", "--token", cfg.Token)
	}
	origin := strings.TrimSpace(os.Getenv("KRSS_PLUGIN_API"))
	return append(common, "--url", origin)
}
