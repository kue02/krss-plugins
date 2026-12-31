# zhihufavorites

知乎收藏（官方外部插件）。作为宿主收藏视图的 `favorite-source` 来源，拉取自建 / 关注的收藏夹、赞同与划线，支持取消收藏；可订阅公开用户的收藏夹。界面由宿主渲染，插件不自绘界面。

- 范围分页：收藏夹（自建 + 关注）、赞同动态、划线分别作为独立范围；游标 / offset 分页。
- 签名：请求带 `x-zse-93` / `x-zse-96`（本地 ZSE 算法，d_c0 参与签名）。
- 登录：扫码登录或粘贴含 `z_c0`、`d_c0` 的 Cookie；凭证存本机宿主凭证库（站点 `zhihu`），支持多账号按账号读取。
- 取消收藏：收藏夹条目 DELETE `/api/v4/collections/:id/items/:item`；赞同 POST `/api/v4/:resource/:id/voters`；划线暂不支持在 Krss 取消。
- 公开账号：主页 `/zhihu/people/activities/:token` 与收藏夹 `/zhihu/collection/:cid`；收藏夹优先直连 `/api/v4/people/:token/collections`，失败回退宿主 RSSHub 路由解析 feed；活动流走 RSSHub feed。活动流按动作识别，只入库「赞同 / 收藏 / 喜欢」（归入「公开赞同」「公开收藏」），回答、发布、关注、评论等动态跳过；公开匿名请求不带登录 Cookie（对齐旧实现 RSSHub 口径）。
- 错误归类：未登录 / 失效 `login_required`、风控 `risk_control`、其余 `other`。
- 出网：经宿主 `krss.net` 代抓（域名白名单 + 逐域名授权 + 限速），插件不直连（扫码登录会话的请求除外）。

## 权限

- `network`：代抓知乎接口（hosts：`www.zhihu.com`、`api.zhihu.com`、`zhuanlan.zhihu.com`、`pic1.zhimg.com`、`pic.zhimg.com`；附加请求头：`x-zse-93`、`x-zse-96`）。
- `favorites.sync`：声明收藏来源并响应分页拉取。
- `favorites.write`：响应取消收藏 / 取消赞同请求。
- `settings`：读取插件设置。
- `credentials`：读取站点凭证库中 `zhihu` 的 Cookie。

## 兼容性

- 插件 SDK：`0.2.0`
- 最低宿主：`1.4.9-dev.54`
