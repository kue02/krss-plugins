package plugin

import "strings"

// PermissionText 一个权限词的中英人话说明（由宿主下发给界面展示，插件侧不可覆盖）。
type PermissionText struct {
	Zh string `json:"zh"`
	En string `json:"en"`
}

// PermissionSyncSource 「作为外部同步源」——允许插件声明 sync.source 能力：
// 宿主按周期从它拉取订阅与条目、并把用户显式的已读/星标状态回写给它。
// 能力 key 与权限词同名（plugin_sync_source_service 按 sync.source 派发），
// 契约类型见 sdk/plugin/sync.go。
const PermissionSyncSource = "sync.source"

// PermissionTranslateText 「作为文本翻译通道」——允许插件声明 translate 类型的 Provider
// 并实现 translate.text 能力：宿主把待翻译文本交给插件，取回同长度的译文数组。
// 契约类型见 sdk/plugin/translate.go。
const PermissionTranslateText = "translate.text"

// PermissionEntryCardDecorate 「给条目卡片加视觉装饰」——允许插件注册 entry.card.decorate 能力，
// 宿主按批询问列表里的条目是否需要整卡模糊等装饰。契约见 entry_card.go。
const PermissionEntryCardDecorate = "entry.card.decorate"

// PermissionFavoritesSync 「提供收藏来源并拉取收藏」——允许插件声明收藏来源描述、
// 并响应宿主对其收藏条目的分页拉取。只读侧（不取消收藏）。契约见 favorite_source.go。
const PermissionFavoritesSync = "favorites.sync"

// PermissionFavoritesWrite 「取消收藏」——允许插件响应宿主对其收藏来源的取消收藏请求。
// 与 PermissionFavoritesSync 拆开：读收藏与写（删）收藏是两道独立授权。契约见 favorite_source.go。
const PermissionFavoritesWrite = "favorites.write"

// PermissionThemeRead 「读取主题库」——允许插件列出 / 读取宿主导入主题库条目。
// 删除主题仍走 PermissionThemeWrite（theme.write）。契约见 theme_host.go。
const PermissionThemeRead = "theme:read"

// PermissionScreenWrite 「设置整页显示效果」——允许插件经宿主效果 `screen.write`
// 写整页显示参数（染色 / 纸纹 / 压暗 / 灰度）。宿主只存中性参数，不认识具体色调语义。
const PermissionScreenWrite = "screen.write"

// PermissionMCPTool 「提供 MCP 工具」——允许插件声明并响应宿主 MCP 出站工具调用。
// 契约见 mcp_tool.go。
const PermissionMCPTool = "mcp.tool"

// PermissionSearchProvider 「提供搜索扩展结果」——允许插件在宿主条目搜索之外补充
// 结果 / 建议。契约见 search.go。
const PermissionSearchProvider = "search.provider"

// PermissionPluginInvoke 「调用其他插件的能力」：允许插件经宿主通道
// （SDK Host.InvokePluginCapability）调用另一个已启用插件对外派发的能力。
// 目标侧的声明 / 授权门禁仍由宿主按目标 key 逐条校验；本词只控制「能不能发起跨插件调用」
// 这一入口，不代表放行任何具体目标能力。
const PermissionPluginInvoke = "plugin.invoke"

// PermissionLocalNetwork 「访问本机回环网络」——允许插件进程直连本机回环地址上的服务
// （如本机运行的 Nowledge Mem、Ollama 等）；macOS seatbelt 默认封回环出站，声明并获授权后
// 仅放行回环出站，入站与子进程派生仍然禁止。不是通用能力词，只影响沙箱。
const PermissionLocalNetwork = "local.network"

// permissionEntry 词表单一出处：顺序即 PermissionWords() 的排序。
// 加词只在这里加一行（词 + 中英说明），IsValidPermission / PermissionWords /
// PermissionDescription 全部从这张表派生，不再另抄。
type permissionEntry struct {
	Word string
	Text PermissionText
}

// permissionTable 全部可授予的宿主能力词。
//
// 注意：PermissionSettings（"settings"）是宿主内部词，故意不在这张表内 ——
// 它不是可向用户授予的能力，不出现在授权面板 / 安装确认清单里。
var permissionTable = []permissionEntry{
	{PermissionData, PermissionText{Zh: "读写插件自己的数据", En: "Read and write its own data"}},
	{PermissionCredentials, PermissionText{Zh: "使用站点凭证库（读取已保存账号的登录态）", En: "Use site credentials (read saved account logins)"}},
	{PermissionEntriesFull, PermissionText{Zh: "读取条目全文", En: "Read full entry content"}},
	{PermissionEntriesRead, PermissionText{Zh: "读取条目（标题与摘要）", En: "Read entries (title and summary)"}},
	{PermissionEntriesWrite, PermissionText{Zh: "写入条目状态（标记已读 / 未读 / 星标）", En: "Write entry state (mark read/unread/starred)"}},
	{PermissionExport, PermissionText{Zh: "导出数据", En: "Export data"}},
	{PermissionFeedsRead, PermissionText{Zh: "读取订阅列表", En: "Read feed list"}},
	{PermissionFeedsWrite, PermissionText{Zh: "写入订阅（新建 / 修改 / 移动 / 删除）", En: "Write feeds (create / update / move / delete)"}},
	{PermissionFiltersRead, PermissionText{Zh: "读取过滤规则", En: "Read filter rules"}},
	{PermissionFiltersWrite, PermissionText{Zh: "写入过滤规则（新建 / 修改 / 删除 / 启停）", En: "Write filter rules (create / update / delete / toggle)"}},
	{PermissionFoldersWrite, PermissionText{Zh: "写入文件夹（新建 / 重命名 / 移动 / 删除）", En: "Write folders (create / rename / move / delete)"}},
	{PermissionNetwork, PermissionText{Zh: "访问网络（由宿主代抓，只限声明的域名）", En: "Network access (fetched by the host, declared hosts only)"}},
	{PermissionLocalNetwork, PermissionText{Zh: "访问本机回环网络（连接本机运行的服务，如 Nowledge Mem）", En: "Access local loopback network (connect to services running on this machine, e.g. Nowledge Mem)"}},
	{PermissionPublicHTTP, PermissionText{Zh: "提供匿名公开只读路由（由宿主限流并转发）", En: "Serve public read-only routes (rate-limited and proxied by host)"}},
	{PermissionAPIHTTP, PermissionText{Zh: "提供需鉴权的对外 API 路由（插件自行鉴权，允许读写请求）", En: "Serve authenticated external API routes (plugin-authenticated read/write)"}},
	{PermissionRemoteAccess, PermissionText{Zh: "提供远程访问（把 Krss 通过隧道开放到外网 / Tailnet）", En: "Provide remote access (expose Krss through a tunnel)"}},
	{PermissionThemeWrite, PermissionText{Zh: "写入主题（应用 VS Code 配色）", En: "Write themes (apply VS Code color themes)"}},
	{PermissionThemeRead, PermissionText{Zh: "读取主题库（列出 / 读取导入主题）", En: "Read theme library (list / read imported themes)"}},
	{PermissionScreenWrite, PermissionText{Zh: "设置整页显示效果（染色 / 纸纹 / 压暗 / 灰度）", En: "Set whole-page display effects (tint, paper grain, dim, grayscale)"}},
	{PermissionSyncSource, PermissionText{Zh: "作为外部同步源（拉取订阅与条目、回写已读/星标状态）", En: "Act as an external sync source (pull feeds & entries, write back read/starred state)"}},
	{PermissionTranslateText, PermissionText{Zh: "作为翻译通道（接收待翻译文本并返回译文）", En: "Act as a translation channel (receive texts and return translations)"}},
	{PermissionEntryCardDecorate, PermissionText{Zh: "给条目卡片加视觉装饰（如整卡模糊）", En: "Decorate entry cards (e.g. blur)"}},
	{PermissionSummaryGenerate, PermissionText{Zh: "作为摘要生成通道（接收标题与正文并返回摘要）", En: "Act as a summary channel (receive title and content and return a summary)"}},
	{PermissionQualityJudge, PermissionText{Zh: "作为质量打分通道（接收标题与正文并返回分值判定）", En: "Act as a quality judge (receive title and content and return a score)"}},
	{PermissionClassifyTag, PermissionText{Zh: "作为条目分类通道（接收条目并返回标签 / 分类）", En: "Act as a classifier (receive an entry and return tags)"}},
	{PermissionASRTranscribe, PermissionText{Zh: "作为音频转写通道（接收音频地址并返回转写文本）", En: "Act as an ASR channel (receive an audio URL and return a transcript)"}},
	{PermissionNotifySend, PermissionText{Zh: "作为通知推送通道（接收通知内容并发出）", En: "Act as a notify channel (receive a message and deliver it)"}},
	{PermissionEmbeddingGenerate, PermissionText{Zh: "作为文本向量化通道（接收文本并返回 embedding 向量）", En: "Act as an embedding channel (receive texts and return embedding vectors)"}},
	{PermissionMemoryContext, PermissionText{Zh: "作为外部记忆通道（按当前工作上下文返回只读记忆条目）", En: "Act as an external memory channel (return read-only memory entries for the current context)"}},
	{PermissionFavoritesSync, PermissionText{Zh: "提供收藏来源并拉取收藏（只读）", En: "Provide a favorite source and pull favorites (read-only)"}},
	{PermissionFavoritesWrite, PermissionText{Zh: "取消其收藏来源的收藏", En: "Unfavorite items from its favorite source"}},
	{PermissionMCPTool, PermissionText{Zh: "提供 MCP 工具（声明工具并响应调用）", En: "Provide MCP tools (declare tools and respond to calls)"}},
	{PermissionSearchProvider, PermissionText{Zh: "提供搜索扩展结果 / 建议", En: "Provide supplementary search results or suggestions"}},
	{PermissionCommentsProvider, PermissionText{Zh: "提供评论数据（声明评论来源并响应评论 / 回复拉取）", En: "Provide comment data (declare comment sources and respond to comment/reply pulls)"}},
	{PermissionUICustom, PermissionText{Zh: "自绘界面面板", En: "Custom UI panels"}},
	{PermissionPluginInvoke, PermissionText{Zh: "调用其他插件的能力", En: "Invoke other plugins' capabilities"}},
}

var permissionSet = func() map[string]bool {
	out := make(map[string]bool, len(permissionTable))
	for _, entry := range permissionTable {
		out[entry.Word] = true
	}
	return out
}()

// IsValidPermission 判断一个权限串是否在契约词表内。
//
// settings.schema 动作声明的 RequirePermissions 必须逐条通过这里（且 ⊆ 插件 Meta.Permissions），
// 否则该动作在归一时被丢弃、在 Invoke 时被拒绝——插件不能自造权限名绕过宿主的能力模型。
// 空白裁剪在调用方做（与 DeclaresPermission / 授权链路同一口径）。
func IsValidPermission(perm string) bool {
	return permissionSet[perm]
}

// PermissionWords 权限词表里的全部词（按表内排序）。插件页、契约测试、宿主授权存储都用这一份，
// 词表只有这一个出处。
func PermissionWords() []string {
	out := make([]string, len(permissionTable))
	for i, entry := range permissionTable {
		out[i] = entry.Word
	}
	return out
}

// PermissionDescription 取某个权限词的中英说明；未知词返回空文本（不编造）。
func PermissionDescription(word string) PermissionText {
	for _, entry := range permissionTable {
		if entry.Word == word {
			return entry.Text
		}
	}
	return PermissionText{}
}

// PermissionDescriptions 全部权限词的说明（按 lang 取文本，zh / en；认不出来回落 zh）。
// 返回 map 的键 = 权限词，值 = 该语言下的人话说明。
func PermissionDescriptions(lang string) map[string]string {
	lang = strings.ToLower(strings.TrimSpace(lang))
	out := make(map[string]string, len(permissionTable))
	for _, entry := range permissionTable {
		if lang == "en" {
			out[entry.Word] = entry.Text.En
		} else {
			out[entry.Word] = entry.Text.Zh
		}
	}
	return out
}
