# githubavatar

让 GitHub 订阅源显示作者头像与项目头像（`FeedIconProvider` + `FeedIconWithBadgeProvider`）。

## 头像来源

- **作者头像**：`https://avatars.githubusercontent.com/{owner}?s=120`。
- **项目头像**
  - 组织仓库：组织头像本身就是项目 / 品牌 Logo；
  - 个人仓库：通过宿主网络代抓读取 GitHub API 仓库信息与 README，过滤徽章、截图、赞助者头像 / 致谢 Logo 后，按 alt / 文件名关键字（logo / icon / brand…）、svg、位置打分选取项目 Logo；没有则退回仓库 `homepage` 的站点 favicon（Google S2）；仍没有则退回作者头像。
- 解析结果在插件进程内缓存（成功 24h、404 1h、GitHub API 限流 5m），网络错误不缓存、下次自动重试；GitHub API / 宿主导抓失败一律静默回退作者头像，不影响订阅正常显示。

## 设置：主头像

`settings.schema` 提供一个下拉项 `primary`：

| 取值 | 大头像（订阅图标） | 右下角小徽标 |
| --- | --- | --- |
| `project`（默认） | 项目头像 | 作者头像 |
| `author` | 作者头像 | 项目头像 |

只有两个头像都可用且不同才显示小徽标；项目头像不可用（组织以外但扫描不到 / 用户级 Atom）时只用作者大头像、无徽标。设置保存后宿主会重新询问本插件并刷新受管订阅的主图标和小徽标。

## 权限

- `feed-icon`（声明能力；SDK ≥ 0.1.7 起额外走 `FeedIconWithBadgeProvider` 返回小徽标）
- `settings`
- `network`：经宿主代抓访问 `api.github.com`（需在插件页完成网络权限与域名授权；新装插件首次使用需要放行 `api.github.com`）

## 兼容性

- 插件 SDK：`0.1.7`
- 最低宿主：`1.4.9-dev.54`（对应 1.4.9 正式版；需要订阅图标小徽标能力）

## 开发

```bash
go test ./...
```
