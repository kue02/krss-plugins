# 更新日志

本插件遵循 [Keep a Changelog 1.1.0](https://keepachangelog.com/zh-CN/1.1.0/) 与 [SemVer 2.0.0](https://semver.org/lang/zh-CN/)。


## [0.0.2] - 2026-12-29

### 变更
- 图标改为插件包内内置 SVG，不再依赖宿主内置图标名。
- 清单与 SDK 声明对齐 SDK 0.1.7。
- 迁移为宿主内置评论区数据源：以 `comments.provider` 能力提供评论数据，评论区由宿主内置组件渲染；支持最热 / 最新排序、continuation 游标分页、楼中楼回复拉取与错误归类（网络 / 未知 / 不支持条目）。
- 移除自绘 iframe 面板与界面资源（`ui/` 目录、embed / UIAssets / Contributions），权限去掉 `ui:custom`。

## [0.0.1]
### 历史版本
- 更早版本：在条目页展示 YouTube 视频评论。
- 具体提交记录见仓库历史。
