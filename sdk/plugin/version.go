package plugin

// SDKVersion 本 SDK 的语义版本（SemVer 2.0.0，三段，不带 `v` 前缀）。
//
// 发版纪律：SDK 随宿主仓 `sdk/` 目录以 Go 子目录 module 形式发布，tag 形如
// `sdk/vX.Y.Z`（见 docs/plugins/README.md「SDK 怎么引用」）。打这个 tag 时，
// 本常量必须与 tag 中的版本号一致；SDK 有破坏性改动就 bump minor/major。
//
// 注意：集合树集成 / 打最终 tag 时，主代理可能把这里 bump 到最终 tag 版本，
// 不要在本文件写死与 tag 不一致的值。
//
// 0.1.4（未发布，已并入 0.1.7）：新增 sync.source 权限词与同步源契约（sync.go）、
// 能力派发对 sync.source 走 5 分钟长预算；新增 remote.access 权限词、/remote-access 路由与
// RemoteAccessProvider 远程访问契约（remote_access.go）。
// 0.1.5（未发布，已并入 0.1.7）：SyncPushFailure 增加可选 Code（not_found 供宿主清理远端已删除条目的映射）。
// 0.1.6（未发布，已并入 0.1.7）：新增 sync.source op=feeds 轻量订阅元数据同步（SyncOpFeeds/SyncFeedsResult）与
// manifest sync.metadataSync 可选能力声明；旧插件缺省不支持时宿主自动回退跳过。
// 0.1.7（本批本地版本，未发布；0.1.8 / 0.1.9 未发布内容一并合并至此）：
//   - translate.text 权限词、ProviderKindTranslate 与 TranslateRequest/TranslateResponse，
//     支持外部插件提供翻译通道；credentials 权限词（PermissionCredentials）与宿主凭证库能力；
//   - FeedIconResult 与可选 FeedIconWithBadgeProvider（FeedIconWithBadge 扩展点），
//     订阅图标可在主图标之外再带一个右下角小徽标 URL；
//   - public:http 权限词 + manifest.publicRoutes + PublicHTTPProvider（POST /public 匿名公开路由契约）；
//   - 通用宿主只读数据 API 客户端 HostFeeds/HostFolders/HostFilters/HostEntries，查询维度扩充
//     （UnreadOnly/StarredOnly/Keyword/Before/After/Offset），并新增宿主凭证读写
//     （Host.Credentials/SaveCredentials）与通用写操作（Host 条目标记、订阅/文件夹/规则增删改移）；
//   - InvokeRequest 新增 BaseURL；Contribution 新增 Height 与声明式 Panel；Selection 新增 FolderID；
//   - folder/filter contextmenu surface；新增 add-feed.source / reader.sidebar / entry.detail.sidebar surface；
//     通用声明式宿主 UI 协议（formModal/linkResult/panel）；panel 支持 tabs 段（PanelTabSpec）、
//     info 分组内可编辑字段（Fields/Submit）与 FormField.Copyable；
//   - bridge 注入宿主 context，新增沙箱任务通道 tasks.submit/get/cancel/list（krss.tasks.*）；
//   - 流水线 fetch.request / fetch.response / extract / rank 四阶段契约接线；
//   - Provider 类别扩充：summary / quality / classify / asr / notify / theme（summary.generate、
//     quality.judge、classify.tag、asr.transcribe、notify.send、theme.write 权限词与派发）；
//   - 宿主事件订阅：entry.created / refresh.done / filter.matched（manifest events + EventHandler）；
//   - 扩展点：FavoriteSourceProvider（favorites.sync / favorites.write）、主题库 Host 列/读/删
//     （theme:read / theme.write）、MCPToolProvider（mcp.tool）、SearchProvider（search.provider）；
//   - 写权限词 entries:write / folders:write / filters:write，feeds:write 扩为通用订阅写；
//   - comments.provider 权限词 + CommentProvider 契约（CommentPage / CommentItem / CommentError 等），
//     插件提供评论数据、宿主内置评论区统一渲染。
//   旧插件 / 旧宿主不声明相应能力则完全不受影响，全部向后兼容新增。
// **等 k 验收通过后再决定是否打本地/远端 tag，本批不 tag、不推。**
// 上一发布 tag：sdk/v0.1.3。
const SDKVersion = "0.1.7"
