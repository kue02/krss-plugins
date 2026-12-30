# Tailscale（Krss 远程访问插件）

用官方嵌入库 `tailscale.com/tsnet` 把本机 Krss 开放出去：**仅 Tailnet 内网访问**，或 **Tailscale Funnel 公网访问**。
插件进程内跑用户态网络（gVisor netstack），不需要 TUN 设备、不需要 root、不监听本机真实网卡。

- 模式 `tailnet`：只在你的 Tailscale 网络内可达，走 Tailscale 自动 HTTPS。
- 模式 `funnel`：同时在 Tailnet 与公网 Funnel 监听，任意能访问 Funnel 域名的人都能连接。

## 一、安装与登录

1. 在 Krss 插件页安装本插件，授权 **远程访问（remote.access）** 能力。
2. 打开插件设置：
   - **访问模式**：`仅 Tailnet 内访问` 或 `公网访问（Funnel）`；
   - **Auth Key（可选）**：首次登录用的 Tailscale 密钥；已有本机节点状态时可留空，走浏览器登录链接；
   - **机器名**：Tailscale 节点名，默认 `krss`。
3. 首次启动且没有本机节点状态时，状态进入「等待登录」，界面给出 **登录 Tailscale** 链接；在浏览器打开并授权即可。
   登录一次后节点状态持久化在插件目录下的 `tsnet/` 子目录，下次启动可无交互恢复。
4. 访问时请用 **`https://`** 地址（如 `https://krss.<tailnet>.ts.net`）；直接输域名走 `http://` 时，插件在 tailnet 内网 `:80`
   自动 301 跳转到 `https://`（保留 Host、路径与查询串）。Funnel 模式同样不在公网开放 80 端口。
5. 首次访问前插件会在后台提前预热 HTTPS 证书；首次 ACME 签发约需 30–60 秒，期间状态为「正在签发 HTTPS 证书」，
   证书就绪后才进入 running。后续启动命中本地缓存，无需再次等待。

## 二、状态判定

| 状态 | 含义与判定 |
| --- | --- |
| `unconfigured` | 插件尚未就绪（宿主未注入设置存储 / 上游地址）。 |
| `starting` | 后端正在连接 Tailscale 控制面，或已连接、正在后台预热/签发 HTTPS 证书。 |
| `needs_login` | 等待浏览器登录：无有效节点状态、且未填 Auth Key（或 Auth Key 未完成首登）；界面给出登录链接。 |
| `running` | 节点已上线、证书就绪，端点给出可访问的 `https://` 地址；http 会自动跳转 https。 |
| `error` | 出错，Message 为中文可操作提示（见排障表）。 |
| `stopped` | 插件已停止。 |

机器名留空按 `krss` 处理；**不填 Auth Key 也会启动**，进入 `needs_login` 走浏览器授权流程；已有本机节点状态时可无交互恢复。

## 三、两种模式的区别与安全提示

| | 仅 Tailnet 内访问 | 公网访问（Funnel） |
| --- | --- | --- |
| 可达范围 | 同 Tailscale 的设备 | 公网任意用户 |
| 前置条件 | MagicDNS + HTTPS 证书 | MagicDNS + HTTPS 证书 + Funnel 节点属性 |
| 风险 | 仅限自己的网络 | ⚠ Krss 直接暴露在公网，**务必先确认 Krss 登录鉴权已生效**，且内容受信任 |

Funnel 模式默认同时在 Tailnet 内监听；不需要公网暴露时请切回 `tailnet`。

## 四、Tailscale 管理后台准备

### 1. 开启 MagicDNS 与 HTTPS 证书（两种模式都需要）

1. 打开 Tailscale 管理后台（admin console）→ **DNS**；
2. 启用 **MagicDNS**；
3. 在同一页面的 **HTTPS Certificates** 区域勾选启用，为本 Tailnet 签发 HTTPS 证书。

未开启时插件会报对应的可操作提示（MagicDNS / HTTPS 证书未开启）。

### 2. 为节点开通 Funnel（仅 Funnel 模式需要）

在管理后台 → **Access Controls**（ACL）里，为本节点的 `nodeAttrs` 添加 `funnel` 属性：

```json
{
  "nodeAttrs": [
    {
      "target": ["autogroup:members"],
      "attr": ["funnel"]
    }
  ]
}
```

节点属性缺失时 Funnel 监听会拒绝，插件提示「Funnel 未开通」并指明去 Access Controls 配置 `nodeAttrs: funnel`。

## 五、排障

| 状态 / 报错 | 原因与处理 |
| --- | --- |
| 等待登录（needs_login） | 浏览器打开界面给出的登录链接完成授权；链接过期就重启插件再取新链接 |
| 提示 MagicDNS 未开启 | 管理后台 → DNS → 启用 MagicDNS |
| 提示 HTTPS 证书未开启 | 管理后台 → DNS → HTTPS Certificates 启用 |
| 提示 HTTPS 证书签发失败 / 超时 | 确认 MagicDNS 与 HTTPS Certificates 均已启用、网络可访问 Let's Encrypt；失败后按退避自动重试 |
| 浏览器打不开、连接 :80 无回应 | 请直接用 `https://` 访问；插件只在 tailnet 内网 :80 做跳转，公网/Funnel 不开 80 |
| 浏览器报 `ERR_CONNECTION_CLOSED`、但 `curl` 正常 | 检查浏览器是否走了系统/本地代理（如 macOS `scutil --proxy` 里的 HTTP/SOCKS 代理）：代理会截断 Tailscale 私网域名连接，请把 `*.ts.net` 与 `100.64.0.0/10` 加入代理直连/绕过列表，或关闭该代理后重试 |
| 证书正常但页面返回 `{"message":"Not Found"}` | 反代已到达 Krss 后端，但后端未找到前端静态资源；确认 Krss 正常启动并带有可用的前端 `dist`（或改走前端开发预览地址） |
| 提示 Funnel 未开通 / `funnel` node attribute 未设置 | Access Controls 的 `nodeAttrs` 加 `funnel`（见上节） |
| 提示 Funnel 端口未放行 | Funnel 默认仅允许 443；在节点属性的 funnel ports 里放开对应端口 |
| 提示 Auth Key 无效 / 已过期 | 管理后台 → Keys 重新生成，粘贴到插件设置 |
| 提示状态目录不可写 | 检查插件目录磁盘读写权限；节点状态放在插件目录 `tsnet/` 下 |
| 网络连接失败 | 检查本机网络后重试 |

## 六、技术说明

- 插件后台状态机只读内存快照上报给宿主；真实连接、监听、反代都在后台 goroutine 里跑。
- 反向代理到宿主注入的本机 Krss 地址（`KRSS_PLUGIN_API`）：保留原始 `Host`，修正
  `X-Forwarded-Proto: https`，`FlushInterval=-1` 保证 SSE 流式即时刷新；WebSocket / 协议升级头由
  标准库反向代理在检测到 `Upgrade` 时回传上游。
- Auth Key 只用于启动后端，**不写进日志、状态文案或上报端点**；兜底错误文案会再做一轮凭据脱敏
  （Auth Key 值、`tskey-*` 凭据形态与 URL 敏感查询参数都会被掩掉）。
- 后端失败后按指数退避自动重试（2s 起步、30s 封顶），避免无限快速重启；改配置或关停时立即退出重试。
- 节点 Up 后经 `LocalClient().CertPair` 预热 HTTPS 证书（最长等待 90 秒，可被取消），把首访 ACME 等待提前到后台。
- tailnet 内网 `:80` 单独起一个 `http.Server` 做 301 `http→https` 跳转（保留 Host/路径/查询串）；纳入 session 统一关停。
- 状态目录：`<插件目录>/tsnet`；不调用 `Loopback()`；`LocalClient()` 仅用于取证书预热。

> SDK 备注：本插件基于 SDK `0.1.7` 构建。`remote.access` 契约尚未进入 SDK 发布 tag，
> `go.mod` 通过相对 `replace` 指向仓库根 `sdk/` 源副本，独立构建与 CI 都不依赖本机 Krss
> 检出或新的 SDK tag。待 SDK 对应版本发布后可移除副本与 `replace`。

## 兼容性

- 插件 SDK：`0.1.7`
- 最低宿主：`1.4.9-dev.54`（对应 1.4.9 正式版；需要远端访问 `remote.access` 契约）
