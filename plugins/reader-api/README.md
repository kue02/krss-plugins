# 阅读器 API（reader-api）

把 Krss 开放为 **Google Reader API** 与 **Fever API** 服务端，供第三方 RSS 阅读器连接、同步订阅与条目、标记已读 / 星标、管理订阅。插件自带专用用户名与密码，与 Krss 登录密码相互独立。

## 支持的功能

| 能力 | Google Reader API | Fever API |
| --- | --- | --- |
| 订阅与文件夹列表 | `subscription/list`、`tag/list` | `feeds`、`groups`、`feeds_groups` |
| 未读计数 | `unread-count` | `unread_item_ids`、`saved_item_ids` |
| 拉取条目 | `stream/items/ids`、`stream/contents`、`stream/items/contents` | `items`（支持 `with_ids`、`max_id`、`since_id`、`feed_ids`、`group_ids`） |
| 搜索 | `search/items/ids` | — |
| 标记已读 / 未读 / 星标 | `edit-tag` | `mark=item` |
| 批量标为已读 | `mark-all-as-read`（全部 / 订阅 / 文件夹 + `ts`） | `mark=feed`、`mark=group`（+ `before`） |
| 订阅管理 | `subscription/edit`（订阅 / 取消 / 改名 / 移动 / 移出）、`subscription/quickadd`、`rename-tag` | 只读 |
| 客户端刷新抓源 | 由 Krss 自身定时抓取 | `refresh` 返回 `501 Not Implemented!` |

完整端点、参数和错误语义见 `sdk/plugin` 中 `api_http` 契约与实现。

## 支持的客户端

以下阅读器支持两种自建服务中的一种，均已在插件路由与协议层兼容：

- [Reeder](https://reederapp.com/)（Google Reader API）
- [NetNewsWire](https://netnewswire.com/)（Google Reader API / FreshRSS）
- [ReadYou](https://github.com/Ashinch/ReadYou)（Google Reader API / FreshRSS）
- [FeedMe](https://github.com/seazon/FeedMe)（Google Reader API / FreshRSS）
- [Fluent Reader](https://github.com/yang991178/fluent-reader)（Fever API）
- [Fiery Feeds](https://voidstern.net/fieryfeeds)（Fever API）
- [Unread](https://www.goldenhillsoftware.com/unread/)（Fever API）

## 设置步骤

1. 在 Krss「设置 → 插件」安装并启用「阅读器 API」，按提示授予权限（含「提供需鉴权的对外 API 路由」`api:http`）。
2. 打开插件设置面板，在「客户端接入」中复制服务器地址、用户名与专用密码。
   - 第一次打开面板时自动生成 32 位随机专用密码并保存。
   - 可随时点击「重新生成专用密码」，旧密码立即失效。
3. 按需在「访问设置」中开关 Google Reader API / Fever API，并修改用户名（1–64 位字母、数字、`.`、`_`、`@`、`+`、`-`）。
4. 在阅读器里选择自建服务并填入：
   - **Google Reader API / FreshRSS**：服务器地址 `http(s)://<host>/api/greader.php`（也兼容 `/reader` 前缀），用户名与专用密码。
   - **Fever API**：服务器地址 `http(s)://<host>/fever/`（也兼容 `/api/fever.php`），API Key 为 `MD5(用户名:专用密码)`；部分客户端直接填写用户名与专用密码时会自行计算。面板里已直接给出可复制的 API Key。

> 通过局域网或公网访问时，需确保 Krss 的远程访问 / 反向代理已开启并把插件的对外路由一并暴露；建议使用 HTTPS。

## 端点前缀

- GReader：`/api/greader.php`、`/reader`
  - 健康检查：`GET /reader`、`GET /reader/api/0` 返回 `200 OK`
  - 登录：`POST /accounts/ClientLogin`（`Email` / `Passwd`，`output=json` 可选）
  - 鉴权头：`Authorization: GoogleLogin auth=<Auth>`、`Basic`、`Bearer <actionToken>`；写请求支持 `T=<actionToken>`（兼容 Reeder/FeedMe 的空 `T` 或 `T=x`）
- Fever：`/api/fever.php`、`/fever`
  - `api_key` 接受 `MD5(用户名:专用密码)`（十六进制大小写均可）或专用密码
  - 鉴权失败返回 HTTP 200 `{"api_version":4,"auth":0}`

## Fever API Key 说明

Fever 客户端要求的 `api_key` 不是明文密码，而是 `MD5(username + ":" + password)`（小写十六进制）。插件设置面板的 Fever 分组直接显示该值。若客户端要求分别填写用户名与密码（由客户端自行计算 key），直接使用同一组用户名与专用密码即可。

## 已知限制

- 智能文件夹 / 过滤规则不会暴露为 GReader 标签或 Fever 分组；文件夹映射按真实文件夹层级展开。
- `disable-tag` 不实现破坏性删除，返回 `501`；`preference/list` 与 `preference/stream/list` 返回空结构以兼容客户端探测。
- Fever 的 `favicons` 与 `links` 返回空数组（暂不内联图标/热链）；GReader 的 `iconUrl` 走 Krss 公开图标路由。
- GReader 搜索支持全局或单订阅范围；文件夹 / 多订阅范围会退化为全局搜索。`r=o` 最旧优先按条目 ID 升序实现。
- Fever 的 `total_items` 始终是全库条目总数，不随 `feed_ids` / `group_ids` 过滤变化；`refresh` 由 Krss 自身调度抓取，返回 `501 Not Implemented!`。
- GReader `stream/items/contents` 的 `i` 以重复参数为主；长格式 ID（`tag:google.com,2005:reader/item/<hex>`）、16 位 hex（Reeder）和十进制（FreshRSS/Liferea）均可解析。

## 安全建议

- 始终通过 HTTPS 暴露服务；不要把 `/api/greader.php`、`/reader`、`/api/fever.php`、`/fever` 直接暴露到公网明文 HTTP。
- 为本插件使用专用密码，不要复用 Krss 登录密码；怀疑泄露时立即在面板重新生成。
- 插件路由本身带有宿主侧限流（按插件与来源地址令牌桶）与请求/响应大小限制；如对外网开放，建议再叠加反向代理限流与访问控制。
- 专用密码仅保存在插件自己的 KV 存储中，不会写入日志；所有凭据比较均使用常量时间比较。

## 开发与测试

```bash
cd plugins/reader-api
go test ./...
go vet ./...
go build ./...
```

协议行为参考 [FreshRSS Google Reader API 文档](https://freshrss.github.io/FreshRSS/en/developers/06_GoogleReader_API.html) 与 [FreshRSS Fever API 文档](https://freshrss.github.io/FreshRSS/en/developers/06_Fever_API.html)，并对照 Miniflux / FreshRSS 实现取长补短。
