# 更新日志

本插件遵循 [Keep a Changelog 1.1.0](https://keepachangelog.com/zh-CN/1.1.0/) 与 [SemVer 2.0.0](https://semver.org/lang/zh-CN/)。

## [0.0.1] - 2026-12-31

### 新增
- 新增 GitHub 星标收藏来源：`/user/starred` 拉取自己 Star、`/users/:login/starred` 订阅公开用户星标，单页 100 条游标分页。
- 支持取消星标（DELETE `/user/starred/:owner/:repo`）。
- 公开主页账号解析 / 资料刷新 / 拉取（输入主页链接或用户名）。
- 登录态接入宿主统一凭证库（站点 `github`，字段 `token`，PAT 可选）；提供「测试连接」动作。
- 结构化错误归类：未授权 / 失效 `login_required`、不存在 `not_found`、限流 `rate_limited`、其余 `other`。
- 构建 SDK `0.2.0`，最低宿主 `1.4.9-dev.54`。
