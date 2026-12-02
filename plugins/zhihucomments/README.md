# zhihucomments

知乎评论（官方外部插件）。在文章详情页显示知乎文章 / 回答的评论（需登录）。

- 形态：一条 `entry.detail.footer` 富面板，页面用沙箱 iframe 渲染，出网走宿主 `krss.net` 代理。
- 命中：`zhihu.com`。
- 界面资源随插件 embed（`internal/zhihucomments/ui/`），经宿主 `/api/plugins/zhihucomments/ui/` 代理。
- 源码与本体内置轨同源（`backend/internal/plugin/builtin/zhihucomments`），迁移时仅改注册方式与 transport。
