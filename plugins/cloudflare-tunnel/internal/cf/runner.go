package cf

import "context"

// LogSink 隧道日志行回传通道：manager 负责脱敏、状态更新与回写插件日志。
type LogSink interface {
	Line(line string)
}

// Runner 抽象一次隧道连接。Run 阻塞到 ctx 取消或隧道退出；返回非 nil 表示连接失败退出。
//
// 真实实现见 cloudflaredRunner（嵌入官方 cloudflared Go 模块）；单测注入 fake runner，
// 不启动真实外网连接。
type Runner interface {
	Run(ctx context.Context, cfg Config, sink LogSink) error
}
