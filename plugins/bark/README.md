# bark

Bark 推送（官方外部插件）：把订阅条目推送到 iPhone / iPad / Mac 上的 Bark 客户端。

## 功能

- **规则推送**：命中自动化规则时通过 `notify` 动作发送 Bark 通知。
- **手动推送**：条目右键菜单 / 订阅右键菜单 / 工具栏提供「推送」入口。
- **推送设置**：在插件设置里填写 Bark 地址（`https://api.day.app/<your-key>`，密码框掩码保存）；规则里单独填地址时优先使用规则地址。
- **地址脱敏**：错误信息只保留主机名，自动抹掉设备 Key。

## 权限与网络

| 项 | 说明 |
| --- | --- |
| 权限 | `credentials`（读取凭证库中的 Bark 地址）、`settings` |
| 出网 | 默认 `http.Client` 直连（`network.hosts: *`，支持自建 Bark 服务） |
| 凭据站点 | 由地址字段推导（`credentialSiteFrom: url`），换地址后自动归属新站点 |

## 兼容性

- 插件 SDK：`0.1.7`
- 最低宿主：`1.4.9-dev.54`（对应 1.4.9 正式版）

## 开发

```bash
cd plugins/bark
go test ./...
```
