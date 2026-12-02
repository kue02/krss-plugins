# bilicomments

B 站评论（官方外部插件）。在视频详情页显示 B 站视频评论。

- 形态：一条 `entry.detail.footer` 富面板，页面用沙箱 iframe 渲染，出网走宿主 `krss.net` 代理。
- 命中：`bilibili.com,b23.tv`。
- 界面资源随插件 embed（`internal/bilicomments/ui/`），经宿主 `/api/plugins/bilicomments/ui/` 代理。
- 源码与本体内置轨同源（`backend/internal/plugin/builtin/bilicomments`），迁移时仅改注册方式与 transport。
