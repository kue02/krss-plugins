# youtubecomments

YouTube 评论（官方外部插件）。在视频详情页显示 YouTube 视频评论。

- 形态：一条 `entry.detail.footer` 富面板，页面用沙箱 iframe 渲染，出网走宿主 `krss.net` 代理。
- 命中：`youtube.com,youtu.be`。
- 界面资源随插件 embed（`internal/youtubecomments/ui/`），经宿主 `/api/plugins/youtubecomments/ui/` 代理。
- 源码与本体内置轨同源（`backend/internal/plugin/builtin/youtubecomments`），迁移时仅改注册方式与 transport。
