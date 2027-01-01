package plugin

// SDKVersion 本 SDK 的语义版本（SemVer 2.0.0，三段，不带 `v` 前缀）。
//
// 发版纪律：SDK 随宿主仓 `sdk/` 目录以 Go 子目录 module 形式发布，tag 形如
// `sdk/vX.Y.Z`（见 docs/plugins/README.md「SDK 怎么引用」）。打这个 tag 时，
// 本常量必须与 tag 中的版本号一致；SDK 有破坏性改动就 bump minor/major。
//
// 0.1.8：
//   - 新增 entry.card.decorate 权限词 / 能力词与条目卡片装饰契约（entry_card.go）：
//     宿主按批把列表里的条目交给插件，插件返回需要装饰的条目（如 kind="blur" 整卡模糊）；
//   - TranslateRequest 增加 FeedID / EntryID 上下文，插件可带 FeedID 经宿主 /net 走订阅代理；
//   - 宿主 /net 对 translate.text 授权插件放宽限速档；
//   - FavoriteSourceProvider 升级：PullFavorites 改为 FavoritePullRequest（sourceId/accountId/cursor）；
//     FavoriteSourceDescriptor 新增 CredentialSite / LoginSite / SupportsPublicAccounts / SupportsScopes / CookieHint；
//     FavoriteItem 新增 AuthorURL / Content / Meta / Stats（FavoriteStats 展示元数据）；
//     FavoriteList 新增 Truncated / Warnings；FavoriteRef 新增 AccountID / Meta；新增结构化 FavoriteError；
//   - 新增可选扩展点：FavoriteScopeProvider（收藏夹/列表范围分页）、FavoriteContentProvider（详情正文/音频）、
//     FavoritePublicAccountProvider（公开主页账号解析/刷新/拉取）；NewCapabilityHost 为 FavoriteSourceProvider
//     自动注册 favorites.sync / favorites.write 能力 handler；/meta capabilities 自动补 favorite-source；
//   - Host 新增 CredentialAccounts / CredentialsForAccount（多账号凭证库）与 RSSHubConfig（宿主 RSSHub 配置）；
//   - network.requestHeaders 允许显式声明 authorization（插件向第三方 API 出示自己的凭证，宿主不注入自身身份；未声明仍丢弃）；
//   - embedding 语义检索：embedding.generate 权限词与 ProviderKindEmbedding（EmbeddingRequest / EmbeddingResponse）；
//   - 宿主只读数据新增 HostSemanticSearch / HostSimilarEntries / HostEmbeddingStatus
//     与 HostSemanticSearchResponse / HostSimilarResponse / HostEmbeddingStatus 类型（均需 entries:read）；
//   - 外部记忆：memory.context 权限词与 ProviderKindMemory（MemoryRequest / MemoryResponse），宿主可接入只读外部记忆。
//
// 0.1.7：
//   - translate.text 权限词、ProviderKindTranslate 与 TranslateRequest/TranslateResponse，
//     支持外部插件提供翻译通道；credentials 权限词（PermissionCredentials）与宿主凭证库能力；
//   - sync.source 权限词与同步源契约，新增 op=feeds 轻量订阅元数据同步（SyncOpFeeds/SyncFeedsResult）
//     与 manifest sync.metadataSync 可选能力声明；SyncPushFailure 增加可选 Code；
//   - remote.access 权限词、/remote-access 路由与 RemoteAccessProvider 远程访问契约；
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
//     旧插件 / 旧宿主不声明相应能力则完全不受影响，全部向后兼容新增。
//
// SDKMinCompatibleVersion 宿主 SDK 向后兼容的最低插件声明版本（SemVer 0.x 窗口基线）。
//
// 0.x 阶段的兼容口径：插件声明的 sdkVersion 落在 [SDKMinCompatibleVersion, SDKVersion]
// 窗口内即视为兼容（同 major 0、要求版本不高于宿主）；低于基线的插件按不兼容拒绝。
// 0.1.8 相对 0.1.7 / 0.1.3 保持向后兼容（新能力/新字段均为可选，旧插件不声明即不受影响）；
// 基线放在 0.1.3，允许仍按 0.1.3 声明的存量官方插件继续安装。
//
// 上一发布 tag：sdk/v0.1.7。
const (
	SDKVersion              = "0.1.8"
	SDKMinCompatibleVersion = "0.1.3"
)
