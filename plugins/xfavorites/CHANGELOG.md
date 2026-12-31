# 更新日志

本插件遵循 [Keep a Changelog 1.1.0](https://keepachangelog.com/zh-CN/1.1.0/) 与 [SemVer 2.0.0](https://semver.org/lang/zh-CN/)。

## [0.0.1] - 2026-12-31

### 新增
- 新增 X（Twitter）书签收藏来源：GraphQL `Bookmarks` 游标分页拉取、`DeleteBookmark` 取消书签；每页 20 条，单轮上限 25 页 / 500 条，达到上限置 `Truncated` 并保留游标续拉。
- 登录态接入宿主统一凭证库（站点 `x`，字段 `cookie`，需含 `auth_token` 与 `ct0`），支持多账号按账号读取。
- 结构化错误归类：未登录 / 失效 `login_required`、限流 `rate_limited`、其余 `other`。
- 构建 SDK `0.2.0`，最低宿主 `1.4.9-dev.54`。
