# 更新日志

本插件遵循 [Keep a Changelog 1.1.0](https://keepachangelog.com/zh-CN/1.1.0/) 与 [SemVer 2.0.0](https://semver.org/lang/zh-CN/)。

## [0.1.1] - 2026-12-30

### 变更
- 图标改为随包内置的 GitHub SVG。
- 清单与 SDK 声明对齐 SDK `0.1.7`，最低宿主 `1.4.9-dev.54`；主头像与小徽标能力对齐当前 SDK。

## [0.1.0] - 2026-12-29

### 新增
- 扫描仓库项目头像：通过 GitHub API 与 README 关键词（logo / icon / brand 等）打分选取项目 Logo，过滤徽章、截图与赞助者 Logo；扫不到时回退仓库 homepage favicon 或作者头像。
- 新增「主头像」设置（项目 / 作者）与订阅图标右下角小徽标：两个头像可用且不同时才显示徽标。

### 变更
- GitHub API / 宿主导抓失败时静默回退作者头像；解析结果分级缓存（成功 24h、404 1h、限流 5m）。

## [0.0.1]
- 初版：为 GitHub 订阅源显示作者头像。
