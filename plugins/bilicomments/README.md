# bilicomments

B 站评论（官方外部插件）。作为 Krss 的评论来源，向宿主内置评论区提供 B 站视频评论数据。

- 形态：评论数据提供方（`comments.provider` 能力）。宿主内置评论区负责渲染（排序 / 分页 / 楼中楼 / 作者主页链接），本插件只拉取并归一化 B 站接口返回的评论。
- 命中：`bilibili.com`、`b23.tv`（子域自动匹配）。
- 排序：最热（hot，B 站 mode=3）/ 最新（new，mode=2）；游标分页，顶层用 `cursor.next` + `pagination_reply.next_offset`，楼中楼用页码。
- 出网：一律走宿主 Net 代抓（域名白名单 + 逐域名授权 + 限速 + 审计），插件自身不直接联网。
- 登录（可选）：评论匿名即可完整拉取；在设置页扫码登录或粘贴 Cookie（凭证站点 `bilibili`，字段 `cookie`）后可查看更完整的评论。Cookie 只保存在本机凭证库，仅随请求发往 bilibili.com。设置页保留「扫码登录 / 清除 Cookie」动作。
- 错误归类：网络/平台侧失败按 network / unavailable / risk（风控）/ unsupported（不支持的链接）归类，由宿主评论区展示对应重试 / 提示状态。

## 权限

| 权限 | 用途 |
| --- | --- |
| `network` | 经宿主代抓访问 B 站评论接口（白名单域名：`bilibili.com`、`b23.tv`、`api.bilibili.com`、`passport.bilibili.com`） |
| `comments.provider` | 声明并响应评论 / 楼中楼回复拉取 |
| `settings` | 读取插件自身设置（旧版 Cookie 回退键 `bili_cookie`） |
| `credentials` | 读取宿主凭证库里的 B 站登录态 |

## 调试钩子（仅本地预览 / 测试）

正常链路走宿主 Net 代抓。本地直连调试时，可设置环境变量 `KRSS_BILICOMMENTS_API_BASE` 指向一个替换 `https://api.bilibili.com` 前缀的 base（例如本地反代地址），插件将改用标准 `http.Client` 直连该 base；不设置时保持默认代抓链路。该变量不随插件发布给普通用户使用。

## 兼容性

- 插件 SDK：`0.1.7`
- 最低宿主：`1.4.9-dev.54`（对应 1.4.9 正式版；需要宿主内置评论区 `comments.provider`）
