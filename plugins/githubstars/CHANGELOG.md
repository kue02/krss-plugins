# 更新日志

本插件遵循 [Keep a Changelog 1.1.0](https://keepachangelog.com/zh-CN/1.1.0/) 与 [SemVer 2.0.0](https://semver.org/lang/zh-CN/)。

## [0.0.1] - 2026-12-31

### 新增
- 新增 GitHub 星标来源：星标仓库（`/user/starred`，star+json 取 `starred_at`）与星标 Gist（`/gists/starred`）两个范围分页。
- 凭证站点 `github.com`，字段 `token`（Starring 读 / Gists 读，只读）；提供「测试连接」动作。
- 仓库条目映射语言（内置色表）/ 星标数 / License / 更新时间；收藏时间取 `starred_at`（`SavedAt`）；Gist 映射文件名列表与首文件语言。
- 仓库与 Gist 条目主动声明内容形态 `kind=article`（宿主优先采用插件声明，不再落为「其他」）。
- 最新 release 经插件 KV（`release_cache`）增量缓存：每轮最多补 100 个、并发 12，限流耗尽只停止本轮补充；缓存含资产平台列表。
- 确定性平台识别：release 资产 / topics / description / 主语言加权（阈值 4），输出 macos / windows / linux / ios / android / docker / web / cli。
- 正文解析：仓库 README（html+json）；Gist 各文件按文件名分节拼 HTML。
- 取消收藏：仓库 `DELETE /user/starred/:owner/:repo`；Gist `DELETE /gists/:id/star`。
- 结构化错误归类：未授权 / 失效 `login_required`、不存在 `not_found`、限流 `rate_limited`（按 `Retry-After` / `X-RateLimit-Reset` 回填建议等待秒数）、其余 `other`。
- 构建 SDK `0.2.0`，最低宿主 `1.4.9-dev.54`。
