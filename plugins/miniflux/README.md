# miniflux

Miniflux 官方同步源插件：把自托管 Miniflux 实例的订阅与条目双向同步到 Krss——拉取订阅与条目，回写已读/未读与星标状态，并支持在 Krss 侧新建、修改、删除订阅。

## 安装

1. 在 Krss 插件市场 / 本地导入本插件包（`miniflux-0.1.3-<os>_<arch>.zip`）。
2. 进入插件设置，填写：
   - **服务器地址**：Miniflux 实例根地址，如 `https://reader.example.org`（不带尾斜杠），需含 `http://` 或 `https://` scheme。
   - **API Token**：在 Miniflux 里生成的 API Key（见下节）。
   - **新增订阅源直接添加到 Miniflux**：开关。开启后在 Krss 新增订阅会先在 Miniflux 创建并作为同步源托管；关闭则只在本地添加。
3. 点「测试连接」，返回账号名（及实例版本）即连通成功；版本端点不可用时只回账号名，不影响判定。

## 获取 Miniflux API Token

1. 登录 Miniflux Web 界面。
2. 进入 **Settings → API Keys**（设置 → API 密钥）。
3. 新建一个 Key，复制生成的 Token 填回 Krss 插件设置。

Token 只用于请求头 `X-Auth-Token`，插件不打印、不外泄；错误信息只带 HTTP 状态码与 Miniflux 返回的错误消息。

## 同步行为

### 拉取（Pull）

- **首轮全量**：
  1. 先拉分类与订阅列表，整刷本地订阅（`ReplaceFeeds`）；
  2. 分页拉取未读条目（`status=unread`，按发布时间倒序）；
  3. 再分页拉取星标条目（`starred=true`，重复条目由宿主幂等 upsert）。
- **增量**：以上一轮基线时间为起点，先按 `changed_at` 拉取发生变更的条目（升序），再按发布时间 `after` 补齐新发布条目；两类结果重复时宿主幂等去重。
- **每轮整刷对账**：首轮与增量轮的第一页都会重新拉取分类与订阅列表并整刷本地订阅（`ReplaceFeeds=true`），用于对账远端订阅的改名、删除与换分组；后续分页不再重复带订阅清单。订阅/分类拉取失败时整轮报错，绝不返回空清单（避免宿主把远端订阅误删）。
- **重叠窗口**：增量基线取「当前时间 − 24 小时」，重叠 24h 用于规避时钟偏差与遗漏变更。
- 条目字段：标题、作者、正文 HTML、发布时间、已读/星标状态、附件链接与类型；无 URL 的条目跳过。
- **订阅图标**：只在携带订阅清单的页（首轮 init、增量第一页）处理。按 Miniflux `icon.icon_id`（含 `external_icon_id`）构建远端签名，插件在自有数据通道缓存「签名 + 内容指纹」（不存图标字节）。仅当签名变化、缓存缺失、或宿主已持有的指纹与缓存不一致时，才 `GET /v1/feeds/<id>/icon` 拉取图标并携带 `IconHash/IconMimeType/IconData`；宿主已持有同一指纹时只回 `IconHash`、不带 data，避免每轮重复放大载荷。图标校验 MIME 以 `image/` 开头、base64 可解码、解码后 ≤2MiB；单个图标请求/解析失败吞掉继续，不阻断整轮同步；远端图标移除（`icon_id=0`）时清掉缓存并留空指纹，由宿主回落 favicon 兜底。

### 回写（Push）

只回写用户在 Krss 里显式做出的状态变更，不会主动推送条目或分类：

- **已读 / 未读**：批量 `PUT /v1/entries`（每批 ≤200）。
- **星标 / 取消星标**：优先批量 `PUT /v1/entries { starred }`（Miniflux ≥ 2.3.2）。
- **旧版兼容**：若批量星标被服务端拒绝（400/422，Miniflux < 2.3.2），自动回退逐条处理：先 `GET /v1/entries/<id>` 读当前星标，已与目标一致则幂等跳过，不一致再 `PUT /v1/entries/<id>/bookmark` 切换；同一进程内记住该实例不支持批量星标，后续不再重试批量。

### 订阅写操作（Create / Update / Delete）

开启「新增订阅源直接添加到 Miniflux」后，Krss 侧的订阅新建、编辑、删除会同步回 Miniflux：

- **新建**：`POST /v1/feeds`。不选文件夹时不传 `category_id`，交给 Miniflux 默认分类；选了顶层文件夹则按标题精确匹配已有分类，无则 `POST /v1/categories` 创建（撞 409 再取一次匹配）。
- **更新**：`PUT /v1/feeds/<id>`，只提交请求中出现的字段（标题、地址、分类、四项规则）；规则传空串即清空远端规则。
- **删除**：`DELETE /v1/feeds/<id>`；204 视为远端已删除，404 视为远端已不存在。

#### 四项规则字段直通

编辑托管订阅时可填写四条 Miniflux 规则，原样提交、不在 Krss 解析或执行：

| 字段 id | 标签 | Miniflux 对应 |
| --- | --- | --- |
| `scraper_rules` | 采集规则 | `scraper_rules` |
| `keeplist_rules` | 保留规则 | `keeplist_rules` |
| `blocklist_rules` | 屏蔽规则 | `blocklist_rules` |
| `rewrite_rules` | 重写规则 | `rewrite_rules` |

### 文件夹约束

- Miniflux **不支持嵌套文件夹**：托管订阅只能放进顶层文件夹；嵌套文件夹会被拒绝。
- **不支持移到根目录**：把托管订阅移到无分类（根目录）会被拒绝并提示选择顶层文件夹；不选文件夹新建时才走 Miniflux 默认分类，同步后本地文件夹跟随远端分类。

### 失败归类（订阅写操作）

所有写操作失败都以结构化错误回报，上游原文透传给用户：

- **参数 / 规则校验失败（上游 400/422）**：`invalid`，不可重试；消息保留 Miniflux `error_message` 原文（如重复 URL、非法正则）。
- **未认证 / 无权限（401/403）**：`unauthorized`，不可重试。
- **远端订阅不存在（404）**：`not_found`；删除接口的 404 按远端已不存在处理。
- **冲突（409）**：`conflict`，不可重试。
- **上游 5xx / 429 / 网络错误**：`upstream`，可重试。
- 缺服务器地址 / Token：`not_configured`，不可重试。

## 权限与网络要求

- 插件申请 `network` 与 `sync.source` 权限；出网一律走宿主代抓（`Host.Net`），插件进程不直连 Miniflux。
- 网络主机声明为 `*`（允许访问用户自填的 Miniflux 实例地址）；请求头 `x-auth-token` 用于携带 API Token。

## 限制

- 只回写已读/未读、星标与订阅本身；点赞、收藏、条目正文、附件不上传。
- 首轮只同步未读与星标条目；历史已读条目不回填。
- 四项规则仅原样直通 Krss，不在 Krss 侧执行采集 / 保留 / 屏蔽 / 重写。
