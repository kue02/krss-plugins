# rsshub

RSSHub 适配（官方外部插件）：把没有原生 RSS 的站点通过 RSSHub 路由变成可订阅源，并把 Krss 的 RSSHub 地址统一换到你的自有实例。

## 功能

- **抓取失败归类**：订阅指向 RSSHub 实例时，把实例错误页里的真实原因翻成可读提示（`rsshub route not found` / `rsshub upstream error` / `rsshub unreachable`）。
- **自有实例设置**：填写 `base_url`（例如 `https://rsshub.example.com`）与可选的 `access_key`；带 ACCESS_KEY 的地址自动拼出 `?key=` 参数。
- **地址改写**：宿主在添加订阅等链路调用 `url.rewrite`，把待提交的 RSSHub 地址换到你的实例；未配置、不匹配或替换后无变化时保持原地址。
- **一键切换**：设置页可预览受影响的订阅并「换到该实例」。

## 设置

| 字段 | 说明 |
| --- | --- |
| `base_url` | 自有 RSSHub 实例地址 |
| `access_key` | 可选访问密钥，密码框掩码保存 |

## 权限与网络

| 项 | 说明 |
| --- | --- |
| 权限 | `feeds:read`、`feeds:write`、`credentials`、`settings` |
| 出网 | 经宿主代抓访问实例地址（`network.hosts: *`，支持自填域名） |
| 凭据站点 | 由 `base_url` 推导（`credentialSiteFrom: base_url`） |

## 兼容性

- 插件 SDK：`0.1.7`
- 最低宿主：`1.4.9-dev.54`（对应 1.4.9 正式版）

## 开发

```bash
cd plugins/rsshub
go test ./...
```
