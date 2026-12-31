# xfavorites

X（Twitter）书签收藏（官方外部插件）。作为宿主收藏视图的 `favorite-source` 来源，拉取 X 书签列表并支持取消书签；界面由宿主渲染，插件不自绘界面。

- 数据来源：X 网页端 GraphQL `Bookmarks` 接口（游标分页，每页 20 条，单轮安全上限 25 页 / 500 条）；达到上限置 `Truncated`，保留游标由下一轮续拉。
- 登录：无扫码登录。在来源卡片粘贴浏览器 Cookie，需同时包含 `auth_token` 与 `ct0`；凭证存本机宿主凭证库（站点 `x`），按账号读取。
- 取消书签：`DeleteBookmark` GraphQL 接口；条目定位优先用 ItemID，其次入库时保存的 `tweetId`，最后从链接解析。
- 错误归类：未登录 / Cookie 失效归 `login_required`；限流归 `rate_limited`；其余归 `other`。
- 出网：经宿主 `krss.net` 代抓（域名白名单 + 逐域名授权 + 限速），插件不直连。

## 权限

- `network`：代抓 X 接口（hosts：`x.com`、`api.x.com`、`pbs.twimg.com`；附加请求头：`authorization`、`x-csrf-token`、`x-twitter-auth-type`、`x-twitter-active-user`、`x-twitter-client-language`、`x-client-transaction-id`）。
- `favorites.sync`：声明收藏来源并响应书签分页拉取。
- `favorites.write`：响应取消书签请求。
- `settings`：读取插件设置。
- `credentials`：读取站点凭证库中 `x` 的登录态 Cookie。

## 限制

- 仅拉取书签（Bookmarks），不包含点赞、关注等其它时间线。
- 公开主页订阅不在本插件范围（X 收藏仅支持登录账号自身书签）。
- 翻译 / 总结由宿主收藏 AI 完成，插件只提供原文与正文。

## 兼容性

- 插件 SDK：`0.2.0`
- 最低宿主：`1.4.9-dev.54`
