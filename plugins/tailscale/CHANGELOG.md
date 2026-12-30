# 更新日志

本插件遵循 [Keep a Changelog 1.1.0](https://keepachangelog.com/zh-CN/1.1.0/) 与 [SemVer 2.0.0](https://semver.org/lang/zh-CN/)。

## [0.0.2] - 2026-12-30

### 新增
- Auth Key 接入宿主统一凭证库（凭证站点 `tailscale.com`），补齐 `tailscale.com` 出网声明。

### 变更
- 图标改为随包 SVG（不再与 Cloudflare 隧道共用网络图标）；构建 SDK `0.1.7`，最低宿主 `1.4.9-dev.54`。

## [0.0.1]
- 初版：通过 Tailscale 内网 HTTPS 或 Funnel 公网访问 Krss。
