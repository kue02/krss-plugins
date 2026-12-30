# 更新日志

本插件遵循 [Keep a Changelog 1.1.0](https://keepachangelog.com/zh-CN/1.1.0/) 与 [SemVer 2.0.0](https://semver.org/lang/zh-CN/)。

## [0.1.0] - 2026-12-30

### 新增
- 设置 → 外观提供「从 VS Code 商店导入主题」入口：搜索 VS Code Marketplace 配色主题并一键导入 Krss 主题库。
- 只导入配色（不含语法高亮），自动过滤图标类主题与依赖 `include` 的主题。
- 出网统一走宿主代抓（`marketplace.visualstudio.com`、`gallerycdn.vsassets.io`），导入通过宿主 `theme.write` 执行器落库与提示，单次导入预算 5 分钟。
- 兼容性：构建 SDK `0.1.7`，最低宿主 `1.4.9-dev.54`。
