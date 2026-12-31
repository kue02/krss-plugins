# githubstars

GitHub 星标收藏（官方外部插件）。作为宿主收藏视图的 `favorite-source` 来源，拉取星标仓库与星标 Gist，支持取消星标；界面由宿主渲染，插件不自绘界面。

- 范围分页：两个 scope —— **星标仓库**（`GET /user/starred?per_page=100&page=N&sort=created`，`Accept: application/vnd.github.star+json` 取 `starred_at`）与 **星标 Gist**（`GET /gists/starred?per_page=100&page=N`）。
- 凭证：站点凭证库 `github.com`，字段 `token`（PAT：Starring 读 / Gists 读，只读）；无扫码登录。不带 token 无法拉取自己的 Star 与 Gist。
- 条目信息：
  - 仓库：全名、描述、作者、语言（内置常用语言色表）、星标数、License（`NOASSERTION` / 空不给）、`pushed_at`（缺则 `updated_at`）；收藏时间取 `starred_at`（`SavedAt`）。
  - Gist：描述（空则首文件名）、文件名列表 + 首文件语言、作者头像；无星标数 / License。
- 最新 release：`GET /repos/{owner}/{repo}/releases/latest` 经插件 KV（`release_cache`）增量缓存；新星标或 `pushed_at` 变化才查，每轮最多补 100 个、并发 12，剩余下次续补；限流耗尽（`X-RateLimit-Remaining: 0`）只停止本轮补充，保留已有缓存与条目。
- 平台识别：确定性加权——release 资产文件名命中平台权重 10，topics 权重 4，description 整词权重 2，主语言弱信号权重 2，总分 ≥4 入选；输出顺序 macos / windows / linux / ios / android / docker / web / cli；Gist 不识别平台。
- 正文：仓库 README（`GET /repos/{owner}/{repo}/readme`，`Accept: application/vnd.github.html+json`，无 README 返回空正文）；Gist 按文件名分节拼 HTML（代码块转义）。
- 取消收藏：仓库 `DELETE /user/starred/{owner}/{repo}`；Gist `DELETE /gists/{id}/star`。
- 错误归类：token 失效 / 未授权归 `login_required`；404 归 `not_found`；429 / 403 额度耗尽归 `rate_limited`（按 `Retry-After` 或 `X-RateLimit-Reset` 换算建议等待秒数，读不到保持 0）；其余归 `other`。
- 出网：经宿主 `krss.net` 代抓（域名白名单 + 逐域名授权 + 限速），插件不直连。

## 权限

- `network`：代抓 GitHub 接口（hosts：`api.github.com`、`github.com`、`gist.github.com`、`raw.githubusercontent.com`）。
- `favorites.sync`：声明收藏来源并响应范围分页拉取。
- `favorites.write`：响应取消星标请求。
- `settings`：读取插件设置。
- `credentials`：读取站点凭证库中 `github.com` 的 PAT。

## 兼容性

- 插件 SDK：`0.2.0`
- 最低宿主：`1.4.9-dev.54`
