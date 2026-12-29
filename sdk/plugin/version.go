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
// 0.1.7（本批本地版本，未发布）：汇总此前几个未发布本地批次向后兼容新增的能力——
//   - translate.text 权限词、ProviderKindTranslate 与 TranslateRequest/TranslateResponse，
//     支持外部插件提供翻译通道；credentials 权限词（PermissionCredentials）与宿主凭证库能力；
//   - FeedIconResult 与可选 FeedIconWithBadgeProvider（FeedIconWithBadge 扩展点），
//     订阅图标可在主图标之外再带一个右下角小徽标 URL；
//   - public:http 权限词 + manifest.publicRoutes + PublicHTTPProvider（POST /public 匿名公开路由契约）；
//   - 通用宿主只读数据 API 客户端 HostFeeds/HostFolders/HostFilters/HostEntries；
//   - InvokeRequest 新增 BaseURL；Contribution 新增 Height 与声明式 Panel；Selection 新增 FolderID；
//   - folder/filter contextmenu surface；通用声明式宿主 UI 协议（formModal/linkResult/panel）；
//   - bridge 注入宿主 context。
//   旧插件 / 旧宿主不声明相应能力则完全不受影响，全部向后兼容新增。
// **等 k 验收通过后再决定是否打本地/远端 tag，本批不 tag、不推。**
// 上一发布 tag：sdk/v0.1.3。
const SDKVersion = "0.1.7"
