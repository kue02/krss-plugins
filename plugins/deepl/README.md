# deepl

DeepL 翻译（官方外部插件）：把 DeepL API 作为 Krss 的翻译通道（`translate.text` 能力）。

## 功能

- 在 Krss「设置 → AI / 翻译」里把 DeepL 选为翻译提供方。
- 支持 DeepL **Free** 与 **Pro** 两种套餐，分别调用 `api-free.deepl.com` / `api.deepl.com`。
- 单次请求最多 50 段文本，自动按 DeepL 要求的请求格式提交并保持译文顺序。
- 设置页提供「测试翻译」动作，保存前即可验证 API Key 与套餐是否正确。

## 设置

| 字段 | 说明 |
| --- | --- |
| `api_key` | DeepL 官方 API Key（`xxxxxxxx-…:fx` 为 Free），以密码框掩码保存进宿主凭证库 |
| `plan` | `free`（api-free.deepl.com）或 `pro`（api.deepl.com） |

## 权限与网络

| 项 | 说明 |
| --- | --- |
| 权限 | `translate.text`、`credentials` |
| 代抓域名 | `api-free.deepl.com`、`api.deepl.com` |

## 兼容性

- 插件 SDK：`0.1.7`
- 最低宿主：`1.4.9-dev.54`（对应 1.4.9 正式版）

## 开发

```bash
cd plugins/deepl
go test ./...
```
