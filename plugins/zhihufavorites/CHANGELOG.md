# 更新日志

本插件遵循 [Keep a Changelog 1.1.0](https://keepachangelog.com/zh-CN/1.1.0/) 与 [SemVer 2.0.0](https://semver.org/lang/zh-CN/)。

## [0.0.1] - 2027-01-01

### 新增
- 新增知乎收藏来源：自建 / 关注收藏夹、赞同动态、划线范围分页拉取。
- 支持扫码登录、Cookie 粘贴与多账号按账号读取。
- 支持取消收藏夹条目、取消赞同；划线暂不在 Krss 内取消。
- 支持公开主页动态与收藏夹：收藏夹直连后回退 RSSHub 路由 `/zhihu/people/activities/:token`、`/zhihu/collection/:cid` 解析 feed；活动流走 RSSHub，按动作识别只入库赞同 / 收藏（喜欢），回答、发布、关注、评论等动态跳过；公开匿名请求不带登录 Cookie。
- 经宿主 `krss.net` 代抓，ZSE 签名本地生成。
- 构建 SDK `0.1.8`，最低宿主 `1.5.0-dev.1`。
