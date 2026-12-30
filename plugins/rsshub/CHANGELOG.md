# 更新日志

本插件遵循 [Keep a Changelog 1.1.0](https://keepachangelog.com/zh-CN/1.1.0/) 与 [SemVer 2.0.0](https://semver.org/lang/zh-CN/)。

## [0.0.2] - 2026-12-30

### 新增
- `access_key` 改为密码框并接入宿主统一凭证库（凭证站点由 `base_url` 推导，`credentialSiteFrom: base_url`）。

### 变更
- 图标改为随包 SVG；构建 SDK `0.1.7`，最低宿主 `1.4.9-dev.54`。

## [0.0.1]
- 初版：用 RSSHub 路由抓取没有原生 RSS 的站点，支持自有实例设置与错误归类。
