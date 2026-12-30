# youtubecomments

YouTube 评论（官方外部插件）。为宿主内置评论区提供 YouTube 视频评论数据。

- 形态：`comments.provider` 评论数据源——插件只提供评论 / 回复数据，评论区由宿主内置组件渲染（排序、游标分页、楼中楼、作者主页链接），不再自带自绘 iframe 面板与界面资源。
- 命中：`youtube.com`、`youtu.be`（含 `watch` / `youtu.be` / `shorts` / `embed` / `live` 链接）。
- 取数：无鉴权 InnerTube `next` 接口（WEB client），出网一律由宿主按 `network.hosts` 白名单代抓。
- 排序：最热（Top）/ 最新（Newest）；回复楼中楼按顶层评论的 continuation token 翻页。
- 权限：`network`（宿主代抓声明域名）、`comments.provider`（声明评论来源并响应评论 / 回复拉取）。

## 调试变量

- `KRSS_YOUTUBECOMMENTS_API_BASE`：仅本地预览 / 测试钩子。非空时绕过宿主代抓，直连该 base
  （替换 `https://www.youtube.com` 前缀）。默认不设置，正常运行一律走宿主 `host.Net`。

## 兼容性

- 插件 SDK：`0.1.7`
- 最低宿主：`1.4.9-dev.54`（对应 1.4.9 正式版；需要宿主内置评论区 `comments.provider`）
