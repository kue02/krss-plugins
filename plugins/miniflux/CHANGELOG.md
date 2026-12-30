# 更新日志

本插件遵循 [Keep a Changelog 1.1.0](https://keepachangelog.com/zh-CN/1.1.0/) 与 [SemVer 2.0.0](https://semver.org/lang/zh-CN/)。

## [0.0.2] - 2026-12-30

### 新增
- API Token 接入宿主统一凭证库（凭证站点由 `serverUrl` 推导，`credentialSiteFrom: serverUrl`）。

### 变更
- 图标改为随包 SVG；构建 SDK `0.1.7`，最低宿主 `1.4.9-dev.54`。

## [0.0.1]
- 初版：Miniflux 订阅与条目双向同步（拉取 / 回写已读与星标 / 新建、修改、删除订阅 / 七项规则直通 / 轻量订阅元数据同步）。
