# 更新日志

本插件遵循 [Keep a Changelog 1.1.0](https://keepachangelog.com/zh-CN/1.1.0/) 与 [SemVer 2.0.0](https://semver.org/lang/zh-CN/)。

## [0.0.1] - 2026-12-31

### 新增
- 新增 B 站收藏来源：自建收藏夹、收藏的收藏夹、订阅合集范围分页拉取；WBI 签名（mixinKey + w_rid）。
- 取消收藏（`/x/v3/fav/resource/batch-del`）；收藏的收藏夹 / 合集暂不支持在 Krss 取消。
- 公开 UP 主收藏夹：解析 space 链接 / UID，优先直连公开 API，失败回退 RSSHub 路由 `/bilibili/user/fav/:uid` 解析 feed；刷新昵称 / 头像。
- 扫码登录（passport 二维码 + 轮询）与 Cookie 清除；登录态接入宿主统一凭证库（站点 `bilibili`）。
- 结构化错误归类：信封码未登录 / 失效 `login_required`、风控 `risk_control`、不存在 `not_found`；传输层 412 / 403 归 `risk_control`、401 归 `login_required`、429 归 `rate_limited`；其余 `other`。公开 UP 主收藏夹不单列为独立 scope。
- 构建 SDK `0.2.0`，最低宿主 `1.4.9-dev.54`。
