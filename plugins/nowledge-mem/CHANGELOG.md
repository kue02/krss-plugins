# 更新日志

本插件遵循 [Keep a Changelog 1.1.0](https://keepachangelog.com/zh-CN/1.1.0/) 与 [SemVer 2.0.0](https://semver.org/lang/zh-CN/)。

## [0.0.1] - 2027-01-01

### 新增
- 新增 Nowledge Mem 外部记忆官方插件：只读读取本机 Nowledge Mem 的 Focus Areas / Briefing 与最近记忆，作为推荐外部记忆 Provider（`memory.context`）。
- 支持自定义服务地址与 API Key、连接测试；未连接 / 超时 / 报错时静默降级。
- 推荐理由中标注 `Nowledge Mem`，仅对高置信匹配条目小幅情境加分。
- 构建 SDK `0.1.8`，最低宿主 `1.5.0-dev.1`。
