# microsoft-translate

微软翻译（FREE）（官方外部插件）：免密钥的微软翻译通道（`translate.text` 能力）。

## 功能

- 在 Krss「设置 → AI / 翻译」里选择「微软翻译（FREE）」作为翻译提供方。
- 无需 API Key，出网请求由宿主代抓并走当前订阅生效的代理链。
- 自动处理 HTML 转义字符串数组与译文反转义，保持与原文的段落顺序。

## 设置

无需填写凭证或额外配置；在 Krss 的翻译通道列表中选择本插件即可。

## 权限与网络

| 项 | 说明 |
| --- | --- |
| 权限 | `translate.text`、`network` |
| 代抓域名 | `edge.microsoft.com` |

## 兼容性

- 插件 SDK：`0.1.8`
- 最低宿主：`1.5.0-dev.1`（对应 1.5.0 正式版）

## 开发

```bash
cd plugins/microsoft-translate
go test ./...
```
