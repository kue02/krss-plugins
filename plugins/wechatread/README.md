# wechatread

微信公众号正文（官方外部插件）：修复微信公众号文章在 Krss 阅读模式里正文被隐藏、只抓到几十个字的问题，并为公众号条目提供原站渲染样式。

## 功能

- **正文抽取**：识别 `mp.weixin.qq.com` / `weixin.qq.com` 文章页，直接从 `<div id="js_content">` 抽取正文；去掉 `visibility:hidden` / `opacity:0` 等隐藏声明，把懒加载图片的 `data-src` 补成 `src`。
- **原站渲染**：声明 `original-site` 能力，公众号条目可按原文样式展示。
- **回退**：找不到 `js_content`（提示页 / 已删除文章）时返回空，交由宿主通用可读性抽取处理。
- **免配置**：安装并启用后自动接管（需在权限面板同意替换内置正文抽取链路 `core.readability`），没有设置页。

## 能力与网络

| 项 | 说明 |
| --- | --- |
| 能力 | `readability`、`original-site` |
| 权限 | 无额外权限（`permissions: []`） |
| 代抓域名 | `mp.weixin.qq.com`、`mmbiz.qpic.cn`、`weixin.qq.com` |

## 兼容性

- 插件 SDK：`0.1.7`
- 最低宿主：`1.4.8`

## 开发

```bash
cd plugins/wechatread
go test ./...
```
