# githubstars

GitHub 星标收藏（官方外部插件）。作为宿主收藏视图的 `favorite-source` 来源，拉取星标仓库并支持取消星标；界面由宿主渲染，插件不自绘界面。

- 数据来源：GitHub REST `starred` 接口（`/user/starred` 自己的 Star，`/users/:login/starred` 公开用户的 Star），单页 100 条游标分页。
- 两种形态：
  - 登录账号：在来源卡片填 GitHub PAT（`public_repo` 只读），拉取自己 Star 并可取消星标。
  - 公开主页账号：不填 token，订阅任意公开用户的星标列表。
- 条目信息：仓库全名、描述、作者、语言、星标数、License、最近更新时间。
- 错误归类：token 失效 / 未授权归 `login_required`；404 归 `not_found`；限流归 `rate_limited`；其余归 `other`。
- 出网：经宿主 `krss.net` 代抓（域名白名单 + 逐域名授权 + 限速），插件不直连。

## 权限

- `network`：代抓 GitHub 接口（hosts：`api.github.com`、`github.com`、`avatars.githubusercontent.com`）。
- `favorites.sync`：声明收藏来源并响应星标分页拉取。
- `favorites.write`：响应取消星标请求。
- `settings`：读取插件设置。
- `credentials`：读取站点凭证库中 `github` 的 PAT。

## 兼容性

- 插件 SDK：`0.2.0`
- 最低宿主：`1.4.9-dev.54`
