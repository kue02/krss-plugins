# 更新日志

本插件遵循 [Keep a Changelog 1.1.0](https://keepachangelog.com/zh-CN/1.1.0/) 与 [SemVer 2.0.0](https://semver.org/lang/zh-CN/)。

## [0.0.2] - 2026-12-30

### 新增
- 支持视图、文件夹、智能文件夹与多订阅组合的只读分享，生成匿名网页（可选）、JSON 与 Atom 链接，可设置过期时间。
- 设置 → 插件声明式管理面板（创建 / 查看 / 撤销链接，显示目标名称与失效状态），文件夹与智能文件夹右键菜单提供「分享」配置弹框。
- 权限收敛为 `data`、`entries:full`、`feeds:read`、`filters:read`、`public:http`，公开路由前缀 `/share`。
- 图标改为随包 SVG；构建 SDK `0.1.7`，最低宿主 `1.4.9-dev.54`。

## [0.0.1]
- 内部初版（未单独发布，功能并入 0.0.2）。
