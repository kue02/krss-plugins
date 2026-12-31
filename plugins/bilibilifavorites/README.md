# bilibilifavorites

B 站收藏（官方外部插件）。作为宿主收藏视图的 `favorite-source` 来源，拉取自建收藏夹、收藏的收藏夹与订阅合集，支持取消收藏；可订阅公开 UP 主收藏夹。界面由宿主渲染，插件不自绘界面。

- 数据来源：B 站收藏夹接口（`/x/v/fav/folder/created/list-all`、`/x/v3/fav/folder/collected/list`、`/x/v3/fav/resource/list`、`/x/polymer/web-space/seasons_archives_list`），单页 20 / 30 条游标分页。
- 范围分页：自建收藏夹、收藏的收藏夹、合集分别作为独立范围；合集条目在收藏夹页不二次展开。
- 登录：扫码登录或粘贴含 `SESSDATA` 的 Cookie；凭证存本机宿主凭证库（站点 `bilibili`），支持多账号按账号读取。
- 取消收藏：`/x/v3/fav/resource/batch-del`；收藏的收藏夹 / 合集暂不支持在 Krss 取消。
- 公开账号：解析 `space.bilibili.com/<uid>` 或数字 UID；优先直连公开 API，失败回退宿主 RSSHub 路由 `/bilibili/user/fav/:uid` 解析 feed。公开 UP 主收藏夹合并到公开账号下，不单列为独立 scope。
- 错误归类：信封码未登录 / 失效 `login_required`、风控 `risk_control`、不存在 `not_found`；传输层 412 / 403 归 `risk_control`、401 归 `login_required`、429 归 `rate_limited`；其余 `other`。
- 出网：经宿主 `krss.net` 代抓（域名白名单 + 逐域名授权 + 限速），插件不直连（扫码登录的 passport 请求除外）。

## 权限

- `network`：代抓 B 站接口（hosts：`api.bilibili.com`、`www.bilibili.com`、`space.bilibili.com`、`i0.hdslb.com`）。
- `favorites.sync`：声明收藏来源并响应分页拉取。
- `favorites.write`：响应取消收藏请求。
- `settings`：读取插件设置。
- `credentials`：读取站点凭证库中 `bilibili` 的 Cookie。

## 兼容性

- 插件 SDK：`0.2.0`
- 最低宿主：`1.4.9-dev.54`
