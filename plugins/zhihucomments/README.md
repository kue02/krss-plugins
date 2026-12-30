# zhihucomments

知乎评论（官方外部插件）。作为宿主内置评论区的 `comments.provider` 数据源，为命中 `zhihu.com` 的文章 / 回答 / 想法条目拉取评论与楼中楼回复；界面由宿主渲染，插件不自绘界面。

- 数据来源：知乎评论接口 `comment_v5`（顶层评论 `root_comment`、楼中楼 `child_comment`），支持最热 / 最新排序与游标分页。
- 命中：`zhihu.com`（含 `zhuanlan.zhihu.com` 专栏文章、`/question/<q>/answer/<id>` 回答、`/pin/<id>` 想法、`/article/<id>` 文章）；其它形态返回「不支持」。
- 登录：评论接口需要登录态。在 **设置 → 插件 → 知乎评论** 扫码登录，或粘贴含 `z_c0`、`d_c0` 的完整 Cookie；凭证存本机宿主凭证库，空值回落插件设置里的 legacy `zhihu_cookie`。未登录 / 登录态失效时评论区显示登录提示。
- 出网：经宿主 `krss.net` 代抓（域名白名单 + 逐域名授权 + 限速），插件不直连；请求带 `x-zse-93` / `x-zse-96` 签名头（本地算法生成，与宿主收藏夹同一套 zse 算法）。

## 权限

- `network`：代抓知乎评论接口（hosts：`zhihu.com`、`www.zhihu.com`；附加请求头：`x-zse-93`、`x-zse-96`）。
- `comments.provider`：声明评论来源并响应顶层评论 / 楼中楼回复拉取。
- `settings`：读取插件设置（legacy Cookie 回落）。
- `credentials`：读取站点凭证库中 `zhihu` 的登录态 Cookie。

## 调试变量

- `KRSS_ZHIHUCOMMENTS_API_BASE`：仅本地预览 / 测试钩子。非空时评论接口不走宿主代抓，改为插件内 `http.Client` 直连该 base（把 `https://www.zhihu.com` 前缀替换为 base）；默认不设置，线上走宿主代抓。

## 兼容性

- 插件 SDK：`0.1.7`
- 最低宿主：`1.4.9-dev.54`（对应 1.4.9 正式版；需要宿主内置评论区 `comments.provider`）
