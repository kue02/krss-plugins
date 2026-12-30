# 更新日志

本插件遵循 [Keep a Changelog 1.1.0](https://keepachangelog.com/zh-CN/1.1.0/) 与 [SemVer 2.0.0](https://semver.org/lang/zh-CN/)。

## [0.0.3] - 2026-12-30

### 变更
- 评论区改为宿主内置渲染：插件不再自绘 iframe 面板，改为通过 `comments.provider` 能力提供 B 站评论数据，支持最热 / 最新排序、游标分页、楼中楼回复与错误归类（网络 / 不可用 / 风控 / 不支持链接）。
- 登录态接入宿主统一凭证库（站点 `bilibili`，字段 `cookie`），保留扫码登录与清除 Cookie，旧版 Cookie 设置自动回退。
- 移除自绘界面资源与 `ui:custom` 权限，权限收敛为 `network`、`comments.provider`、`settings`、`credentials`。
- 图标改为随包 SVG；构建 SDK `0.1.7`，最低宿主 `1.4.9-dev.54`。

## [0.0.2]
- 历史版本：在条目页展示 B 站视频评论。
