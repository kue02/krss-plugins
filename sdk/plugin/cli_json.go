package plugin

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// 声明式 CLI 运行时（transport = "cli-json"）。
//
// 与常驻进程（http 传输：插件自己起一个 HTTP 服务、宿主经 Unix socket 调用）不同：
// cli-json 插件**不起常驻进程**。manifest 用 `cli` 段声明一个外部命令，宿主在每次调用时
// 短生命周期拉起一次子进程：请求 JSON 走 stdin，响应 JSON 从 stdout 取回，映射到既有
// 契约（首批只落地 translate 翻译通道）。
//
// 安全边界（与 http 轨同一套纪律，详见 docs/plugins/security.md 后续补节）：
//   - 命令不经 shell：argv 逐个元素传入 exec.CommandContext；参数数组里的空格 / 引号 /
//     `;` / `|` 等一律作为普通字符，不会被二次解释；
//   - 命令路径限定在插件安装目录内（相对路径、拒绝绝对路径 / `..` 穿越 / 符号链接）；
//   - 环境变量最小白名单，HOME / TMPDIR 指到插件专属目录；工作目录 = 插件目录；
//   - 输出大小上限、超时 kill 进程组；退出码 / stderr 映射成结构化错误；
//   - CLI 自己发起的出网连接宿主拦不住：需要出网的命令必须声明 `network` 权限与
//     network.hosts，授权门禁与 http 轨一致；文档须明确标注这一残留边界。

// TransportCLIJSON 声明式 CLI 运行时标识（manifest 的 transport 字段）。
const TransportCLIJSON = "cli-json"

// cli-json 支持的契约（cli.contract 取值）。
const (
	// CliJSONContractTranslate 翻译通道契约：stdin = TranslateRequest，stdout = TranslateResponse。
	CliJSONContractTranslate = "translate"
	// CliJSONContractFavorite 收藏来源契约：经 favorites.sync / favorites.write 能力派发，
	// stdin = favoriteCapabilityPayload 同形载荷，stdout 为 FavoriteList / FavoriteRef 回执。
	CliJSONContractFavorite = "favorite"
	// CliJSONContractSync 同步源契约：经 sync.source 能力派发，stdin = SyncRequest，stdout = SyncResponse。
	CliJSONContractSync = "sync"
)

// CliJSONAllowedInterpreters 声明式外部解释器白名单。
//
// 缺省（interpreter 为空）：command 是插件目录内的可执行文件本体，由内核按 shebang 解析。
// 声明 interpreter 后：command 是脚本文件（插件目录内、普通文件、非 symlink，不强求可执行位），
// argv = [解释器路径, 脚本路径, 静态参数...]。
//
// 信任边界（务必与实现 / 文档口径一致）：
//   - 白名单只约束解释器**名字**：名字必须命中本表，且形态拒绝路径分隔符 / 空白（插件不能
//     借 interpreter 字段塞一个目录外的二进制路径）；具体二进制由宿主按部署环境的 PATH
//     解析（exec.LookPath），因此实际跑哪个解释器受宿主 PATH 影响，插件无法指定绝对路径。
//   - 脚本 / 命令仍限插件目录内、普通文件、非 symlink；不经 shell 解释，argv 逐元素传入，
//     占位符解析后仍是单个 argv 元素。
//   - 解析出的解释器绝对路径只用于本次执行，不回传给插件、不进插件可读的设置 / 报文。
//
// 刻意不收录 bash / sh / zsh 等 shell 解释器：cli-json 的安全前提是不经 shell 解释，
// 白名单只收通用脚本运行时。
var CliJSONAllowedInterpreters = map[string]bool{
	"python3": true,
	"node":    true,
	"nodejs":  true,
}

// cliJSONInterpreterPattern 解释器名形态：首字符字母数字，其余字母数字 . _ -（拒路径分隔符 / 空白）。
var cliJSONInterpreterPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// cli-json 运行参数上下限（包级常量便于测试调小，生产固定）。
const (
	CliJSONMinTimeoutMs      = 100
	CliJSONMaxTimeoutMs      = 30_000
	CliJSONDefaultTimeoutMs  = 8_000
	CliJSONMinMaxOutputBytes = 1_024
	CliJSONMaxMaxOutputBytes = 10 << 20 // 10 MiB
	CliJSONDefaultMaxOutput  = 256 << 10
	CliJSONMaxArgs           = 16
	CliJSONMaxArgBytes       = 4_096
	CliJSONMaxCommandBytes   = 1_024
)

// CliJSONProviderSpec 一个 cli-json 命令对外声明的 Provider 描述（映射到 ProviderDescriptor）。
type CliJSONProviderSpec struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// CliJSONSpec manifest 的 `cli` 段：声明包装的外部命令及其调用参数。
type CliJSONSpec struct {
	// Contract 契约名，取值见 CliJSONContract*。决定 stdin / stdout 的 JSON 形状。
	Contract string `json:"contract"`
	// Command 插件目录内的相对脚本 / 可执行文件路径（如 "./translate.sh"）。
	// 解释器由脚本 shebang 提供；不允许绝对路径 / 目录外文件。
	Command string `json:"command"`
	// Interpreter 可选解释器名（CliJSONAllowedInterpreters 白名单内，见该表说明）。
	// 缺省 = Command 为可执行文件本体；声明后 Command 是脚本文件，不强求可执行位。
	Interpreter string `json:"interpreter,omitempty"`
	// Args 静态参数数组；元素可含占位符（见 CliJSONPlaceholders）。每个占位符解析后
	// 仍是**单独一个 argv 元素**，不会被拆分。
	Args []string `json:"args,omitempty"`
	// TimeoutMs 单次调用超时毫秒；0 = 缺省 8000；范围 100–30000。
	TimeoutMs int `json:"timeoutMs,omitempty"`
	// MaxOutputBytes stdout 最大读取字节数；0 = 缺省 256KiB；范围 1KiB–10MiB。
	MaxOutputBytes int `json:"maxOutputBytes,omitempty"`
	// Provider 契约对外暴露的 Provider 描述；nil = 用缺省 id "default"。
	Provider *CliJSONProviderSpec `json:"provider,omitempty"`
}

// CliJSONPlaceholders 支持的参数占位符（Args 元素内 `{{name}}` 整体替换）。
var CliJSONPlaceholders = map[string]string{
	"targetLang": "目标语言（TranslateRequest.targetLang）",
	"sourceLang": "源语言（TranslateRequest.sourceLang，可为空）",
	"providerId": "Provider 描述 id",
	"text":       "首条待翻译文本（批量时为空；批量完整内容走 stdin JSON）",
	"texts":      "全部待翻译文本的 JSON 数组",
	"request":    "完整请求对象的 JSON 字符串",
}

// cliJSONTokenRe 匹配参数元素内的 `{{name}}` 占位符（可与普通文本相邻）。
var cliJSONTokenRe = regexp.MustCompile(`\{\{[a-zA-Z][a-zA-Z0-9]*\}\}`)

// cliJSONIDPattern Provider id 允许的字符集（与插件包 id 同一套纪律）。
var cliJSONIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// CliJSONKnownContracts 宿主认识的契约集合（校验用）。
var CliJSONKnownContracts = map[string]bool{
	CliJSONContractTranslate: true,
	CliJSONContractFavorite:  true,
	CliJSONContractSync:      true,
}

// CliJSONContractPermissions 契约 → 该契约必须在 manifest.permissions 里声明的权限词清单。
// conformance 与宿主加载校验同源（单一出处）；favorite 拆读写两道授权，故两个词都要声明。
func CliJSONContractPermissions(contract string) []string {
	switch contract {
	case CliJSONContractTranslate:
		return []string{PermissionTranslateText}
	case CliJSONContractFavorite:
		return []string{PermissionFavoritesSync, PermissionFavoritesWrite}
	case CliJSONContractSync:
		return []string{PermissionSyncSource}
	}
	return nil
}

// NormalizeCliJSONSpec 校验并归一化 cli 段：填缺省值、裁空白、拒绝非法形状。
// 返回归一化后的副本；入参 nil 视为空段（由调用方判断是否必填）。
func NormalizeCliJSONSpec(spec *CliJSONSpec) (*CliJSONSpec, error) {
	if spec == nil {
		return nil, nil
	}
	out := *spec
	out.Contract = strings.TrimSpace(spec.Contract)
	if !CliJSONKnownContracts[out.Contract] {
		return nil, fmt.Errorf("cli.contract=%q 不支持（合法取值：translate / favorite / sync）", spec.Contract)
	}
	command, err := SafePluginRelPath(spec.Command)
	if err != nil {
		return nil, fmt.Errorf("cli.command 非法: %w", err)
	}
	if len(command) > CliJSONMaxCommandBytes {
		return nil, fmt.Errorf("cli.command 过长（上限 %d 字符）", CliJSONMaxCommandBytes)
	}
	out.Command = command

	out.Interpreter = strings.TrimSpace(spec.Interpreter)
	if out.Interpreter != "" {
		if !cliJSONInterpreterPattern.MatchString(out.Interpreter) || !CliJSONAllowedInterpreters[out.Interpreter] {
			return nil, fmt.Errorf("cli.interpreter=%q 不在白名单内（合法：python3 / node / nodejs）", spec.Interpreter)
		}
	}

	if len(spec.Args) > CliJSONMaxArgs {
		return nil, fmt.Errorf("cli.args 最多 %d 个元素（当前 %d）", CliJSONMaxArgs, len(spec.Args))
	}
	args := make([]string, 0, len(spec.Args))
	for _, a := range spec.Args {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		if len(a) > CliJSONMaxArgBytes {
			return nil, fmt.Errorf("cli.args 元素过长（上限 %d 字符）", CliJSONMaxArgBytes)
		}
		if err := validateCliJSONArg(a); err != nil {
			return nil, err
		}
		args = append(args, a)
	}
	out.Args = args

	switch {
	case spec.TimeoutMs == 0:
		out.TimeoutMs = CliJSONDefaultTimeoutMs
	case spec.TimeoutMs < CliJSONMinTimeoutMs || spec.TimeoutMs > CliJSONMaxTimeoutMs:
		return nil, fmt.Errorf("cli.timeoutMs=%d 超出范围（%d–%d）", spec.TimeoutMs, CliJSONMinTimeoutMs, CliJSONMaxTimeoutMs)
	}
	switch {
	case spec.MaxOutputBytes == 0:
		out.MaxOutputBytes = CliJSONDefaultMaxOutput
	case spec.MaxOutputBytes < CliJSONMinMaxOutputBytes || spec.MaxOutputBytes > CliJSONMaxMaxOutputBytes:
		return nil, fmt.Errorf("cli.maxOutputBytes=%d 超出范围（%d–%d）", spec.MaxOutputBytes, CliJSONMinMaxOutputBytes, CliJSONMaxMaxOutputBytes)
	}

	p := spec.Provider
	if p == nil {
		p = &CliJSONProviderSpec{ID: "default"}
	}
	p.ID = strings.TrimSpace(p.ID)
	if p.ID == "" {
		p.ID = "default"
	}
	if !cliJSONIDPattern.MatchString(p.ID) {
		return nil, fmt.Errorf("cli.provider.id=%q 不合法（只允许字母数字 . _ -）", p.ID)
	}
	p.Label = strings.TrimSpace(p.Label)
	if p.Label == "" {
		p.Label = p.ID
	}
	out.Provider = p
	return &out, nil
}

// validateCliJSONArg 校验单个参数元素：含占位符时占位符必须是已知名字。
func validateCliJSONArg(arg string) error {
	for _, tok := range cliJSONTokenRe.FindAllString(arg, -1) {
		name := strings.Trim(tok, "{}")
		if _, ok := CliJSONPlaceholders[name]; !ok {
			return fmt.Errorf("cli.args 含未知占位符 %q（合法占位：{{targetLang}} / {{sourceLang}} / {{providerId}} / {{text}} / {{texts}} / {{request}}）", tok)
		}
	}
	return nil
}

// SafePluginRelPath 把一个插件目录内的相对路径清洗成 slash 相对路径；拒绝绝对路径、
// `..` 穿越、`~` 开头与反斜杠目录分隔符。字符串层校验；符号链接在文件系统层再查一次。
func SafePluginRelPath(p string) (string, error) {
	raw := strings.TrimSpace(p)
	if raw == "" {
		return "", fmt.Errorf("路径为空")
	}
	if strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "\\") || strings.Contains(raw, ":") {
		return "", fmt.Errorf("路径必须是插件目录内的相对路径，拒绝绝对路径 / 盘符: %q", p)
	}
	if strings.HasPrefix(raw, "~") {
		return "", fmt.Errorf("路径拒绝 ~ 开头: %q", p)
	}
	clean := strings.ReplaceAll(raw, "\\", "/")
	segments := strings.Split(clean, "/")
	for _, seg := range segments {
		if seg == ".." {
			return "", fmt.Errorf("路径拒绝 .. 穿越: %q", p)
		}
	}
	clean = strings.TrimPrefix(clean, "./")
	return clean, nil
}

// CliJSONPlaceholderValues 一次调用可注入的占位符取值（键见 CliJSONPlaceholders）。
// 实现侧在派发请求时按契约填充；未识别的键不参与替换。
type CliJSONPlaceholderValues map[string]string

// ResolveCliJSONArgs 把 Args 里的占位符逐个替换成取值；每个元素解析后仍是单独一个
// argv 元素（含空格 / 引号 / 分号的取值不会被拆分）。未提供的占位符替换为空串。
func ResolveCliJSONArgs(args []string, values CliJSONPlaceholderValues) []string {
	out := make([]string, len(args))
	for i, arg := range args {
		resolved := arg
		for name, value := range values {
			resolved = strings.ReplaceAll(resolved, "{{"+name+"}}", value)
		}
		out[i] = resolved
	}
	return out
}

// CliJSONEnvelope 子进程 stdin 报文：请求本体 + 插件自己的设置（不包含宿主凭证 / token）。
// settings 来自插件目录 settings.json，仅供该命令自身使用；宿主日志与诊断不落这些值。
type CliJSONEnvelope struct {
	Request  json.RawMessage   `json:"request"`
	Settings map[string]string `json:"settings,omitempty"`
}
