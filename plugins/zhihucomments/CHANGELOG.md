# 更新日志

本插件遵循 [Keep a Changelog 1.1.0](https://keepachangelog.com/zh-CN/1.1.0/) 与 [SemVer 2.0.0](https://semver.org/lang/zh-CN/)。

## [0.0.3] - 2026-12-30

### 变更
- 迁移为宿主内置评论区的 `comments.provider` 数据源：支持最热 / 最新排序、游标分页、楼中楼回复与错误归类（未登录 / 登录态失效、风控、网络不可用、不支持条目）。
- 登录态接入宿主统一凭证库（站点 `zhihu`），兼容旧版 `zhihu_cookie` 设置回退。
- 移除自绘界面资源与 `ui:custom` 权限 / `contributions` 清单。
- 图标改为随包 SVG；构建 SDK `0.1.7`，最低宿主 `1.4.9-dev.54`。

## [0.0.2]
- 历史版本：在条目页展示知乎回答评论。
