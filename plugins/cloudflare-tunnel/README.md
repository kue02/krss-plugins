# cloudflare-tunnel

Krss 官方外部插件：通过 **Cloudflare Tunnel** 把本机 Krss 开放到外网。支持两种模式：

| 模式 | 用途 | 地址 | 前置条件 |
| --- | --- | --- | --- |
| 临时隧道（quick） | 临时体验 / 应急分享 | `https://<随机>.trycloudflare.com`，每次启动都会变 | 无需 Cloudflare 账号 |
| 自有域名（token） | 日常使用、稳定访问 | 自己域名下的子域名（如 `https://krss.example.com`） | 域名托管在 Cloudflare，Zero Trust 里建好命名隧道 |

## 怎么用

### 一、临时隧道（无需配置）

1. 插件设置里「隧道模式」选 **临时隧道（trycloudflare.com）**，保存。
2. 状态变为「运行中」后，卡片上会给出临时地址；该地址可能需要片刻才能访问。
3. 注意：临时隧道本身可用；若遇到 **HTTP 429 / error code 1015**，表示当前出口 IP 触发了 Cloudflare 对 trycloudflare 分配接口的按 IP 限流（不是临时隧道功能限制，也与本插件请求头 / UA 无关）。短时间内反复重试可能延长限流窗口，可等限流窗口过去、换出口网络，或改用命名隧道（Token）；重启插件后地址会变。

### 二、自有域名（命名隧道 Token）

1. 登录 [Cloudflare Zero Trust](https://one.dash.cloudflare.com/)，进入 **Networks → Tunnels**。
2. **创建隧道**：类型选 Cloudflare（agent），起个名字（如 `krss`），保存。
3. 在隧道详情页复制 **Tunnel token**（安装命令里 `--token` 后面那串）。
4. 在 **Public Hostnames（公共主机名）** 里添加一条：
   - 子域名 / 域名：选你托管在 Cloudflare 的域名（如 `krss.example.com`）；
   - 服务类型：`HTTP`；
   - 主机：`localhost`；端口：填本机 Krss 的端口（默认 `8090`，以 Krss 设置为准）。
5. 回到 Krss 插件设置：
   - 「隧道模式」选 **自有域名（命名隧道 Token）**；
   - 「Tunnel token」粘贴第 3 步复制的 token；
   - 「访问地址」填第 4 步配好的公网地址（如 `https://krss.example.com`），仅用于界面展示 / 二维码。
6. 保存后状态变为「运行中」即可从外网访问。

> 端口与回源：隧道回源到本机 Krss（`KRSS_PLUGIN_API`，宿主注入，形如 `http://127.0.0.1:8090`），公共主机名只需指向本机端口即可。

## 安全说明

- **Tunnel token 是敏感信息**：存在插件设置里（密码框、掩码存储），不会写入插件日志、状态报文或访问地址。
- 插件把官方 `cloudflared` Go 模块嵌入本进程运行，不派生子进程；连接由后台 Manager 维护，设置变更会自动重启隧道。
- 临时隧道的公网地址任何人都能打开，分享前确认 Krss 已设置访问密码 / 账号登录。

## 技术备注

- 嵌入版本：`github.com/cloudflare/cloudflared v0.0.0-20260306125340-d2a87e9b9345`（cloudflared tag `2026.3.0`）。
- SDK 依赖：基于 `github.com/kue02/krss/sdk` `0.1.7`；其中 `remote.access` 契约已并入 SDK `0.1.7`；发版前 `0.1.7` 尚未打 tag，`go.mod` 通过相对 `replace` 指向仓库根 `sdk/` 源副本，独立构建与 CI 不依赖本机 Krss 检出。SDK tag 发布后可按常规切换为正式模块版本。
- 命令行等价于（对齐官方 cloudflared / dsh-bridge，不显式指定协议与 metrics）：
  - 临时隧道：`cloudflared tunnel --no-autoupdate --url <KRSS_PLUGIN_API>`
  - 命名隧道：`cloudflared tunnel --no-autoupdate run --token <token>`
- 关于 429 / error code 1015：这是 Cloudflare 边缘对**当前出口 IP** 在 trycloudflare 分配接口上的按 IP 限流（1015 = You are being rate limited）。实测同一出口用 `cloudflared/2026.3.0`、Chrome、`curl` 三种 UA 直连 `POST https://api.trycloudflare.com/tunnel` 均返回 429，而同域 `cloudflare.com` 正常，说明与请求头 / UA / 内嵌实现无关；短时间反复探测会续上限流窗口，插件对限流错误使用 2min→20min 的长退避，普通网络错误保持 5s→60s。
- 状态枚举：`unconfigured / starting / running / error / stopped`；错误信息给中文人话提示，不回传英文堆栈。

## 兼容性

- 插件 SDK：`0.1.7`
- 最低宿主：`1.4.9-dev.54`（对应 1.4.9 正式版；需要远端访问 `remote.access` 契约）
