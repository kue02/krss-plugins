# bilibili-translate

B 站翻译（FREE）（官方外部插件）：免密钥的 B 站翻译通道（`translate.text` 能力）。

## 功能

- 在 Krss「设置 → AI / 翻译」里选择「B 站翻译（FREE）」作为翻译提供方。
- 无需 API Key，出网请求由宿主代抓并走当前订阅生效的代理链。
- 按 B 站接口上限分组（每批最多 10 条 / 700 字），批量翻译并保持段落顺序。

## 设置

无需填写凭证或额外配置；在 Krss 的翻译通道列表中选择本插件即可。

## 权限与网络

| 项 | 说明 |
| --- | --- |
| 权限 | `translate.text`、`network` |
| 代抓域名 | `index-translate.bilibili.com` |

## 兼容性

- 插件 SDK：`0.1.8`
- 最低宿主：`1.5.0-dev.1`（对应 1.5.0 正式版）

## 开发

```bash
cd plugins/bilibili-translate
go test ./...
```
