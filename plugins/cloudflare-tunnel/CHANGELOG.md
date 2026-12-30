# 更新日志

本插件遵循 [Keep a Changelog 1.1.0](https://keepachangelog.com/zh-CN/1.1.0/) 与 [SemVer 2.0.0](https://semver.org/lang/zh-CN/)。

## [0.0.2] - 2026-12-30

### 新增
- Tunnel token 接入宿主统一凭证库（凭证站点 `cloudflare.com`）。

### 变更
- 出网域名明确为 `cloudflare.com`、`trycloudflare.com`、`argotunnel.com`。
- 图标改为随包 SVG（不再与 Tailscale 共用网络图标）；构建 SDK `0.1.7`，最低宿主 `1.4.9-dev.54`。

## [0.0.1]
- 初版：通过 Cloudflare Tunnel 把本机 Krss 开放到外网（临时隧道或自有域名命名隧道）。
