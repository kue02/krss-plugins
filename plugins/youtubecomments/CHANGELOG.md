# 更新日志

本插件遵循 [Keep a Changelog 1.1.0](https://keepachangelog.com/zh-CN/1.1.0/) 与 [SemVer 2.0.0](https://semver.org/lang/zh-CN/)。

## [0.0.2] - 2026-12-30

### 变更
- 迁移为宿主内置评论区数据源：以 `comments.provider` 能力提供评论数据，支持最热 / 最新排序、continuation 游标分页、楼中楼回复拉取与错误归类（网络 / 未知 / 不支持条目）。
- 移除自绘 iframe 面板与界面资源，权限去掉 `ui:custom`。
- 图标改为随包 SVG；构建 SDK `0.1.7`，最低宿主 `1.4.9-dev.54`。

## [0.0.1]
- 初版：在条目页展示 YouTube 视频评论。
