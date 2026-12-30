// vscode-theme-store：外部插件「VS Code 主题商店」。
//
// 在 VS Code Marketplace 的 Themes 类目里搜索配色主题扩展，并把选中的扩展里的配色主题
// 交给宿主写进主题库。它是**外部插件**（独立进程，transport: http）：宿主只信磁盘上
// $KRSS_DATA_DIR/plugins/vscode-theme-store/ 里的 plugin.json 与 entrypoint 二进制。
//
// 两条边界是硬的：
//
//   - 插件自己不发任何网络请求。出网一律走宿主代抓（sdk.Host.Net → 能力词 network +
//     逐域名授权 + 私网拒绝 + 限速 + 审计），插件只在 manifest 里声明要访问的域名。
//   - 插件不写宿主的主题库。导入只回 kind:"hostEffects"，由宿主执行器（theme.write）
//     解析主题 JSON、落库、弹 toast。
//
// 逻辑照搬原宿主内置的主题商店服务（Gallery 查询 → 图标主题过滤 → resolve vsix
// → base64 下载 → zip 解包 → 三道闸），语义与限额一处没放宽；差别只在出网与落库都改由宿主做。
package main

import (
	"archive/zip"
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kue02/krss/sdk"
	"github.com/kue02/krss/sdk/plugin"
)

//go:embed plugin.json
var manifestJSON []byte

// Manifest 插件自带的 plugin.json。宿主读的是磁盘上那份；插件自己只用到其中几段
// （身份、权限、域名白名单、area 贡献、字典），形状与宿主 pluginManifest 对齐。
type Manifest struct {
	ID             string                       `json:"id"`
	Name           string                       `json:"name"`
	Title          json.RawMessage              `json:"title"`
	Version        string                       `json:"version"`
	SDKVersion     string                       `json:"sdkVersion"`
	MinHostVersion string                       `json:"minHostVersion"`
	Icon           string                       `json:"icon"`
	Transport      string                       `json:"transport"`
	Entrypoint     string                       `json:"entrypoint"`
	Autostart      bool                         `json:"autostart"`
	Permissions    []string                     `json:"permissions"`
	Network        *plugin.NetworkConfig        `json:"network"`
	Areas          []plugin.AreaContribution    `json:"areas"`
	I18n           map[string]map[string]string `json:"i18n"`
}

// LoadManifest 解析内嵌的 plugin.json。
func LoadManifest() (Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(manifestJSON, &m); err != nil {
		return Manifest{}, fmt.Errorf("vscode-theme-store: plugin.json 解析失败: %w", err)
	}
	if strings.TrimSpace(m.ID) == "" {
		return Manifest{}, errors.New("vscode-theme-store: plugin.json 缺 id")
	}
	return m, nil
}

var manifest = func() Manifest {
	m, err := LoadManifest()
	if err != nil {
		panic(err)
	}
	return m
}()

// Gallery 接口与限额（沿用原宿主内置服务的取值，一处没放宽）。
const (
	galleryURL = "https://marketplace.visualstudio.com/_apis/public/gallery/extensionquery"

	// themeVSIXAssetType vsix 资源类型。
	themeVSIXAssetType = "Microsoft.VisualStudio.Services.VSIXPackage"

	// themeUserAgent 代抓时带的 User-Agent（宿主请求头白名单放行 user-agent）。
	themeUserAgent = "Krss-ThemeMarketplace"

	// 三道闸：单个 zip 条目上限、主题条数上限、解包总字节上限；外加 vsix 本身的上限。
	themeMaxEntryBytes         = 16 << 20
	themeMaxThemes             = 64
	themeMaxTotalExtractBytes  = 64 << 20
	themeMaxVSIXBytes          = 40 << 20
	galleryMaxBodyBytes        = 8 << 20
	themePackageJSONPath       = "extension/package.json"
	defaultThemeLabel          = "VS Code Theme"
	defaultSearchLimit         = 20
	minSearchLimit             = 1
	maxSearchLimit             = 40
	galleryMaxPageSize         = 50
	gallerySearchFlags         = 772
	galleryResolveFlags        = 914
	gallerySortByInstallCount  = 4
	galleryFilterTypeVSCode    = 8
	galleryFilterTypeCategory  = 5
	galleryFilterTypeTag       = 12
	galleryFilterTypeSearch    = 10
	galleryFilterTypeExtension = 7
	galleryValueVSCode         = "Microsoft.VisualStudio.Code"
	galleryValueThemes         = "Themes"
	galleryValueThemeTag       = "4096"

	// invokeBudget 单次 invoke 的总预算：5 分钟，与宿主给动作直调的预算同值
	// （sdk/plugin/remote.go 的 remoteActionInvokeTimeout）。
	// 导入要经宿主代抓下载最多 40MiB 的 VSIX（base64 回传 ≈53MiB）并解包最多 64MiB 主题：
	// 40MiB 按 512KiB/s 的慢链路要 ≈80s，加上 Gallery 查询、解包与回传，最坏约 2 分钟，
	// 取 5 分钟留 2.5× 余量。宿主代抓（pluginNetTimeout）与插件 → 宿主（sdk 的 hostNetTimeout）
	// 两层同为 5 分钟，不比这里短。
	invokeBudget = 5 * time.Minute
)

// themeIDRe 扩展 id 形如 publisher.extension。
var themeIDRe = regexp.MustCompile(`^[\w-]+\.[\w-]+$`)

// themeIconTextRe 名字 / 简介里带这些词的是图标类主题，不导入。
var themeIconTextRe = regexp.MustCompile(`(?i)\b(icon theme|file icons?|product icons?|icon pack|fileicons)\b`)

// 插件对外的错误原因（宿主把插件 error 原话放进 422 的 message，前端显示在错误条里）。
var (
	errUpstream   = errors.New("theme marketplace request failed")
	errNotFound   = errors.New("theme extension not found")
	errInvalidID  = errors.New("invalid: expected a marketplace id like publisher.extension")
	errBadPayload = errors.New("invalid request body")
)

// ---------- Gallery 线格式 ----------

type galleryCriterion struct {
	FilterType int    `json:"filterType"`
	Value      string `json:"value"`
}

type galleryFilter struct {
	Criteria   []galleryCriterion `json:"criteria"`
	PageNumber int                `json:"pageNumber"`
	PageSize   int                `json:"pageSize"`
	SortBy     int                `json:"sortBy,omitempty"`
	SortOrder  int                `json:"sortOrder"`
}

type galleryQueryRequest struct {
	Filters []galleryFilter `json:"filters"`
	Flags   int             `json:"flags"`
}

type galleryStatistic struct {
	StatisticName string  `json:"statisticName"`
	Value         float64 `json:"value"`
}

type galleryFile struct {
	AssetType string `json:"assetType"`
	Source    string `json:"source"`
}

type galleryVersion struct {
	Files []galleryFile `json:"files"`
}

type galleryPublisher struct {
	PublisherName string `json:"publisherName"`
	DisplayName   string `json:"displayName"`
}

type galleryExtension struct {
	Publisher        galleryPublisher   `json:"publisher"`
	ExtensionName    string             `json:"extensionName"`
	DisplayName      string             `json:"displayName"`
	ShortDescription string             `json:"shortDescription"`
	Tags             []string           `json:"tags"`
	Statistics       []galleryStatistic `json:"statistics"`
	Versions         []galleryVersion   `json:"versions"`
}

type galleryResult struct {
	Extensions []galleryExtension `json:"extensions"`
}

type galleryQueryResponse struct {
	Results []galleryResult `json:"results"`
}

// vsix 里 extension/package.json 的形状（只取 contributes.themes）。
type themePackageManifest struct {
	Contributes struct {
		Themes []themeContribution `json:"themes"`
	} `json:"contributes"`
}

type themeContribution struct {
	Label   string `json:"label"`
	UITheme string `json:"uiTheme"`
	Path    string `json:"path"`
	Include string `json:"include"`
}

// themeWriteInput 宿主 theme.write 执行器的入参（方案 §3）：
// {extensionId, themes:[{name, mode, colors, hasInclude}]}。colors 是主题 JSON 原文，
// 由宿主解析；hasInclude 的主题宿主跳过。
type themeWriteInput struct {
	ExtensionID string            `json:"extensionId"`
	Themes      []themeWriteTheme `json:"themes"`
}

type themeWriteTheme struct {
	Name       string `json:"name"`
	Mode       string `json:"mode"`
	Colors     string `json:"colors"`
	HasInclude bool   `json:"hasInclude"`
}

// ---------- 插件本体 ----------

// Plugin 主题商店插件。零值不可用，用 New / NewWithHost 构造。
type Plugin struct {
	host *sdk.Host
}

var (
	_ plugin.Plugin                    = (*Plugin)(nil)
	_ plugin.AreaContributionsProvider = (*Plugin)(nil)
	_ plugin.Action                    = searchAction{}
	_ plugin.Invoker                   = searchAction{}
	_ plugin.Action                    = importAction{}
	_ plugin.Invoker                   = importAction{}
)

// New 造插件实例（进程入口用；宿主通道读环境变量）。
func New() plugin.Plugin { return NewWithHost(sdk.NewHost()) }

// NewWithHost 指定宿主通道（测试用 fake host）。
func NewWithHost(host *sdk.Host) *Plugin { return &Plugin{host: host} }

func (p *Plugin) Meta() plugin.Meta {
	return plugin.Meta{
		ID:             manifest.ID,
		Name:           manifest.Name,
		Title:          manifest.Title,
		Description:    "搜索 VS Code Marketplace 的配色主题并一键导入；删除已导入主题请到「外观」页。",
		Version:        manifest.Version,
		SDKVersion:     manifest.SDKVersion,
		MinHostVersion: manifest.MinHostVersion,
		Icon:           manifest.Icon,
		Transport:      plugin.TransportHTTP,
		Permissions:    manifest.Permissions,
		Network:        manifest.Network,
		I18n:           manifest.I18n,
	}
}

func (p *Plugin) Actions() []plugin.Action {
	return []plugin.Action{searchAction{p: p}, importAction{p: p}}
}

func (p *Plugin) SettingsSections() []plugin.SettingsSection { return nil }

func (p *Plugin) EntryProcessors() []plugin.EntryProcessor { return nil }

func (p *Plugin) FetchClassifiers() []plugin.FetchClassifier { return nil }

// AreaContributions 外观页的入口贡献（宿主读盘时也会从 plugin.json 归一同一份）。
func (p *Plugin) AreaContributions() []plugin.AreaContribution { return manifest.Areas }

// ---------- 动作：搜索 ----------

type searchAction struct{ p *Plugin }

func (a searchAction) ID() string { return "search" }

func (a searchAction) Label() string { return "搜索 VS Code 主题" }

func (a searchAction) Fields() []plugin.Field {
	return []plugin.Field{
		{Key: "query", Label: "搜索关键字", Type: "text"},
		{Key: "limit", Label: "返回条数（默认 20，最大 40）", Type: "text"},
	}
}

func (a searchAction) Execute(context.Context, plugin.ActionRequest) error {
	return errors.New("vscode-theme-store: 搜索只能在「外观」页的主题商店弹框里调用")
}

func (a searchAction) Invoke(ctx context.Context, req plugin.InvokeRequest) (plugin.InvokeResult, error) {
	lang := langOf(req.Lang)
	query, limit := searchInput(req)

	ctx, cancel := context.WithTimeout(ctx, invokeBudget)
	defer cancel()

	items, err := a.p.search(ctx, query, limit, lang)
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	return dataResult(items)
}

// searchInput 取搜索入参：输入框内容（req.Query）优先，其次 params.query；
// limit 取 params.limit（JSON 数字或字符串，解析不了当 0 → 默认 20，与旧接口 strconv.Atoi 忽略错误一致）。
func searchInput(req plugin.InvokeRequest) (string, int) {
	query := strings.TrimSpace(req.Query)
	if raw, ok := req.Params["query"]; ok {
		if text, isText := raw.(string); isText && strings.TrimSpace(text) != "" {
			query = strings.TrimSpace(text)
		}
	}

	limit := 0
	if raw, ok := req.Params["limit"]; ok {
		switch value := raw.(type) {
		case float64:
			limit = int(value)
		case json.Number:
			if n, err := value.Int64(); err == nil {
				limit = int(n)
			}
		case string:
			if n, err := strconv.Atoi(strings.TrimSpace(value)); err == nil {
				limit = n
			}
		}
	}
	return query, limit
}

// search 在 Themes 类目下搜配色主题扩展（自动过滤文件 / 产品图标类主题）。
func (p *Plugin) search(ctx context.Context, query string, limit int, lang string) ([]plugin.DataItem, error) {
	if limit <= 0 {
		limit = defaultSearchLimit
	}
	if limit < minSearchLimit {
		limit = minSearchLimit
	}
	if limit > maxSearchLimit {
		limit = maxSearchLimit
	}

	text := strings.TrimSpace(query)
	criteria := []galleryCriterion{
		{FilterType: galleryFilterTypeVSCode, Value: galleryValueVSCode},
		{FilterType: galleryFilterTypeCategory, Value: galleryValueThemes},
		{FilterType: galleryFilterTypeTag, Value: galleryValueThemeTag},
	}
	if text != "" {
		criteria = append(criteria, galleryCriterion{FilterType: galleryFilterTypeSearch, Value: text})
	}

	// 图标类主题会被过滤掉，所以多要一倍，凑不满就少给。
	pageSize := limit * 2
	if pageSize > galleryMaxPageSize {
		pageSize = galleryMaxPageSize
	}

	resp, err := p.galleryQuery(ctx, galleryQueryRequest{
		Filters: []galleryFilter{{
			Criteria:   criteria,
			PageNumber: 1,
			PageSize:   pageSize,
			SortBy:     gallerySortByInstallCount,
			SortOrder:  0,
		}},
		Flags: gallerySearchFlags,
	}, lang)
	if err != nil {
		return nil, err
	}

	var extensions []galleryExtension
	if len(resp.Results) > 0 {
		extensions = resp.Results[0].Extensions
	}

	items := make([]plugin.DataItem, 0, limit)
	for _, ext := range extensions {
		if themeLooksLikeIcon(ext) {
			continue
		}
		items = append(items, searchItem(ext, lang))
		if len(items) >= limit {
			break
		}
	}
	return items, nil
}

// themeLooksLikeIcon 图标类主题（文件图标 / 产品图标）不是配色主题，不导入。
func themeLooksLikeIcon(ext galleryExtension) bool {
	for _, tag := range ext.Tags {
		switch strings.ToLower(tag) {
		case "icon-theme", "product-icon-theme":
			return true
		}
	}
	haystack := strings.ToLower(ext.DisplayName + " " + ext.ShortDescription)
	return themeIconTextRe.MatchString(haystack)
}

// searchItem 一条搜索结果。props 用通用名（宿主 list-item 组件认的键）：
// title / subtitle（发布者）/ description / badge（安装量文案）/ extensionId（行内动作与已导入判定用）。
func searchItem(ext galleryExtension, lang string) plugin.DataItem {
	publisher := ext.Publisher.PublisherName
	displayPublisher := strings.TrimSpace(ext.Publisher.DisplayName)
	if displayPublisher == "" {
		displayPublisher = publisher
	}

	var installs int64
	for _, stat := range ext.Statistics {
		if stat.StatisticName == "install" {
			installs = int64(stat.Value + 0.5)
			break
		}
	}

	displayName := strings.TrimSpace(ext.DisplayName)
	if displayName == "" {
		displayName = ext.ExtensionName
	}

	extensionID := publisher + "." + ext.ExtensionName
	props := map[string]any{
		"title":       displayName,
		"subtitle":    displayPublisher,
		"extensionId": extensionID,
	}
	if ext.ShortDescription != "" {
		props["description"] = ext.ShortDescription
	}
	if installs > 0 {
		props["badge"] = installsText(lang, installs)
	}
	return plugin.DataItem{Key: extensionID, Props: props}
}

// ---------- 动作：导入 ----------

type importAction struct{ p *Plugin }

func (a importAction) ID() string { return "import" }

func (a importAction) Label() string { return "导入 VS Code 主题" }

// Fields 声明为空：这个动作的 Execute 恒报错（导入只在「外观」页的主题商店弹框里走 Invoke，
// 入参是那一行的 {key, props.extensionId}），声明一个扩展 id 字段只会让设置页的「试运行」
// 和自动化规则编辑器画出一个点了必报错的输入框。
func (a importAction) Fields() []plugin.Field {
	return nil
}

func (a importAction) Execute(context.Context, plugin.ActionRequest) error {
	return errors.New("vscode-theme-store: 导入只能在「外观」页的主题商店弹框里调用")
}

func (a importAction) Invoke(ctx context.Context, req plugin.InvokeRequest) (plugin.InvokeResult, error) {
	lang := langOf(req.Lang)
	extensionID, err := extensionIDFromRequest(req)
	if err != nil {
		return plugin.InvokeResult{}, err
	}

	ctx, cancel := context.WithTimeout(ctx, invokeBudget)
	defer cancel()

	return a.p.importExtension(ctx, extensionID, lang)
}

// extensionIDFromRequest 取导入目标：行内动作的 payload {key, props.extensionId} 优先，
// 其次 payload.extensionId，再次 params.extensionId。
func extensionIDFromRequest(req plugin.InvokeRequest) (string, error) {
	if len(req.Payload) > 0 {
		var payload struct {
			Key         string         `json:"key"`
			ExtensionID string         `json:"extensionId"`
			Props       map[string]any `json:"props"`
		}
		if err := json.Unmarshal(req.Payload, &payload); err != nil {
			return "", errBadPayload
		}
		if id := strings.TrimSpace(payload.ExtensionID); id != "" {
			return id, nil
		}
		if raw, ok := payload.Props["extensionId"]; ok {
			if text, isText := raw.(string); isText && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text), nil
			}
		}
		if id := strings.TrimSpace(payload.Key); id != "" {
			return id, nil
		}
	}
	if raw, ok := req.Params["extensionId"]; ok {
		if text, isText := raw.(string); isText && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text), nil
		}
	}
	return "", errInvalidID
}

// importExtension 下载指定扩展的最新 vsix，解析 package.json 的 contributes.themes，
// 回 kind:"hostEffects" 让宿主执行 theme.write。只取配色，不执行任何主题代码。
func (p *Plugin) importExtension(ctx context.Context, extensionID string, lang string) (plugin.InvokeResult, error) {
	id := strings.TrimSpace(extensionID)
	if !themeIDRe.MatchString(id) {
		return plugin.InvokeResult{}, errInvalidID
	}

	source, err := p.resolveExtension(ctx, id, lang)
	if err != nil {
		return plugin.InvokeResult{}, err
	}

	data, err := p.downloadVSIX(ctx, source, lang)
	if err != nil {
		return plugin.InvokeResult{}, err
	}

	themes, err := extractThemesFromVSIX(data)
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	return hostEffectsResult(id, themes)
}

// resolveExtension 查扩展最新版本的 vsix 下载地址。
func (p *Plugin) resolveExtension(ctx context.Context, extensionID string, lang string) (string, error) {
	resp, err := p.galleryQuery(ctx, galleryQueryRequest{
		Filters: []galleryFilter{{
			Criteria:   []galleryCriterion{{FilterType: galleryFilterTypeExtension, Value: extensionID}},
			PageNumber: 1,
			PageSize:   1,
		}},
		Flags: galleryResolveFlags,
	}, lang)
	if err != nil {
		return "", err
	}
	if len(resp.Results) == 0 || len(resp.Results[0].Extensions) == 0 {
		return "", errNotFound
	}
	ext := resp.Results[0].Extensions[0]
	if len(ext.Versions) == 0 {
		return "", errNotFound
	}
	for _, file := range ext.Versions[0].Files {
		if file.AssetType != themeVSIXAssetType {
			continue
		}
		if source := strings.TrimSpace(file.Source); source != "" {
			return source, nil
		}
	}
	return "", errNotFound
}

// ---------- 宿主代抓 ----------

// galleryQuery 经宿主代抓打一次 Gallery extensionquery。
func (p *Plugin) galleryQuery(ctx context.Context, payload galleryQueryRequest, lang string) (*galleryQueryResponse, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, errUpstream
	}

	resp, err := p.host.Net(ctx, plugin.NetRequest{
		URL:    galleryURL,
		Method: "POST",
		Headers: map[string]string{
			"Accept":       "application/json;api-version=3.0-preview.1",
			"Content-Type": "application/json",
			"User-Agent":   themeUserAgent,
		},
		Body: string(body),
	})
	if err != nil {
		return nil, netFailure(lang, err)
	}
	if resp.Status < 200 || resp.Status >= 300 {
		return nil, errUpstream
	}
	if resp.Truncated || len(resp.Body) > galleryMaxBodyBytes {
		return nil, errUpstream
	}

	var out galleryQueryResponse
	if err := json.Unmarshal([]byte(resp.Body), &out); err != nil {
		return nil, errUpstream
	}
	return &out, nil
}

// downloadVSIX 经宿主代抓下载 vsix（二进制走 base64 回传）。
func (p *Plugin) downloadVSIX(ctx context.Context, source string, lang string) ([]byte, error) {
	resp, err := p.host.Net(ctx, plugin.NetRequest{
		URL:              source,
		Method:           "GET",
		Headers:          map[string]string{"User-Agent": themeUserAgent},
		ResponseEncoding: plugin.NetEncodingBase64,
	})
	if err != nil {
		return nil, netFailure(lang, err)
	}
	if resp.Status < 200 || resp.Status >= 300 {
		return nil, errUpstream
	}
	if resp.Encoding != plugin.NetEncodingBase64 {
		return nil, errUpstream
	}

	data, err := base64.StdEncoding.DecodeString(resp.BodyBase64)
	if err != nil {
		return nil, errUpstream
	}
	if len(data) > themeMaxVSIXBytes {
		return nil, errUpstream
	}
	return data, nil
}

// netFailure 把宿主代抓的失败翻成给用户看的原因。
// 没授权 / 被限速说人话（这两种用户能自己解决），其余（上游非 2xx、超时、传输失败）统一上游错误。
func netFailure(lang string, err error) error {
	var hostErr *sdk.HostError
	if errors.As(err, &hostErr) {
		reason := strings.TrimSpace(hostErr.Reason)
		switch {
		case hostErr.NotGranted():
			if lang == "en" {
				return fmt.Errorf("plugin is not granted access to this host (%s): grant the network capability and the hosts on the plugins page", reason)
			}
			return fmt.Errorf("插件未获授权访问该域名（%s）：请到「插件」页给「VS Code 主题商店」授权 network 能力与域名", reason)
		case hostErr.RateLimited():
			if reason != "" {
				return errors.New(reason)
			}
		}
	}
	return errUpstream
}

// ---------- vsix 解包 ----------

// extractThemesFromVSIX 从 vsix 里取出每个主题的 JSON 原文。三道闸：
// 单条目 16MiB、最多 64 条、解包总量 64MiB（超限的条目跳过 / 截断，不报错）。
func extractThemesFromVSIX(data []byte) ([]themeWriteTheme, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errUpstream
	}
	files := make(map[string]*zip.File, len(reader.File))
	for _, file := range reader.File {
		files[file.Name] = file
	}

	remaining := int64(themeMaxTotalExtractBytes)
	pkgFile, ok := files[themePackageJSONPath]
	if !ok {
		return nil, errUpstream
	}
	pkgBytes, err := readZipEntry(pkgFile, min64(themeMaxEntryBytes, remaining))
	if err != nil {
		return nil, errUpstream
	}
	remaining -= int64(len(pkgBytes))

	var pkg themePackageManifest
	if err := json.Unmarshal(pkgBytes, &pkg); err != nil {
		return nil, errUpstream
	}
	contributions := pkg.Contributes.Themes
	if len(contributions) == 0 {
		return nil, errUpstream
	}

	themes := make([]themeWriteTheme, 0, len(contributions))
	for _, contribution := range contributions {
		if len(themes) >= themeMaxThemes {
			break
		}
		label := strings.TrimSpace(contribution.Label)
		if label == "" {
			label = defaultThemeLabel
		}
		path := strings.TrimSpace(contribution.Path)
		if path == "" {
			// 只有 include、没有自己的配色文件：照样上报，宿主按 hasInclude 跳过。
			themes = append(themes, themeWriteTheme{
				Name:       label,
				Mode:       modeOf(contribution.UITheme),
				HasInclude: true,
			})
			continue
		}
		if remaining <= 0 {
			break
		}

		entryName := "extension/" + strings.TrimPrefix(strings.TrimPrefix(path, "./"), "/")
		entry, ok := files[entryName]
		if !ok {
			continue
		}
		limit := min64(themeMaxEntryBytes, remaining)
		contents, err := readZipEntry(entry, limit)
		if err != nil {
			remaining -= limit
			continue
		}
		remaining -= int64(len(contents))

		themes = append(themes, themeWriteTheme{
			Name:       label,
			Mode:       modeOf(contribution.UITheme),
			Colors:     stripBOM(string(contents)),
			HasInclude: strings.TrimSpace(contribution.Include) != "",
		})
	}
	return themes, nil
}

// readZipEntry 读一个 zip 条目，超过 maxBytes 报错（不把超限内容读进内存）。
func readZipEntry(file *zip.File, maxBytes int64) ([]byte, error) {
	rc, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	data, err := io.ReadAll(io.LimitReader(rc, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("zip entry %q exceeds %d bytes", file.Name, maxBytes)
	}
	return data, nil
}

// stripBOM 去掉 UTF-8 BOM；非法 UTF-8 换成替换字符（主题 JSON 原文要能安全进 JSON 字符串）。
func stripBOM(s string) string {
	s = strings.TrimPrefix(s, "\uFEFF")
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "\uFFFD")
	}
	return s
}

// modeOf 把 package.json 的 uiTheme 映射成明暗；认不出来的留空（宿主自己从配色判断）。
func modeOf(uiTheme string) string {
	switch strings.ToLower(strings.TrimSpace(uiTheme)) {
	case "vs", "hc-light":
		return "light"
	case "vs-dark", "hc-black":
		return "dark"
	default:
		return ""
	}
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

// ---------- 结果与文案 ----------

// dataResult 搜索结果：kind:"data" + {items,total}。
func dataResult(items []plugin.DataItem) (plugin.InvokeResult, error) {
	if items == nil {
		items = []plugin.DataItem{}
	}
	payload, err := json.Marshal(plugin.DataPayload{Items: items, Total: len(items)})
	if err != nil {
		return plugin.InvokeResult{}, err
	}
	return plugin.InvokeResult{Kind: plugin.ResultKindData, Payload: payload}, nil
}

// hostEffectsResult 导入结果：kind:"hostEffects" + 一条 theme.write 效果。
func hostEffectsResult(extensionID string, themes []themeWriteTheme) (plugin.InvokeResult, error) {
	if themes == nil {
		themes = []themeWriteTheme{}
	}
	input, err := json.Marshal(themeWriteInput{ExtensionID: extensionID, Themes: themes})
	if err != nil {
		return plugin.InvokeResult{}, errUpstream
	}
	payload, err := json.Marshal(plugin.HostEffectsPayload{
		Effects: []plugin.HostEffect{{Effect: "theme.write", Input: input}},
	})
	if err != nil {
		return plugin.InvokeResult{}, errUpstream
	}
	return plugin.InvokeResult{Kind: plugin.ResultKindHostEffects, Payload: payload}, nil
}

// langOf 归一界面语言，认不出来回落 zh。
func langOf(raw string) string {
	if lang := plugin.NormalizeLang(raw); lang != "" {
		return lang
	}
	return "zh"
}

// t 查插件字典：先当前语言，再 zh，最后回落键名本身。
func t(lang, key string) string {
	if dict, ok := manifest.I18n[lang]; ok {
		if text, ok := dict[key]; ok {
			return text
		}
	}
	if dict, ok := manifest.I18n["zh"]; ok {
		if text, ok := dict[key]; ok {
			return text
		}
	}
	return key
}

// installsText 安装量徽标文案（theme.import.installs，{{n}} 换成格式化后的数字）。
func installsText(lang string, installs int64) string {
	return strings.ReplaceAll(t(lang, "theme.import.installs"), "{{n}}", formatInstallsCount(installs))
}

// formatInstallsCount 安装量缩写，与原前端 formatInstallsCount 逐档对齐：
// <1000 原样；>=1000 / >=1e6 时整除输出整数，否则保留一位小数（四舍五入，JS toFixed(1) 是 half-up）。
func formatInstallsCount(value int64) string {
	switch {
	case value <= 0:
		return "0"
	case value >= 1_000_000:
		if value%1_000_000 == 0 {
			return strconv.FormatInt(value/1_000_000, 10) + "M"
		}
		return formatTenths((value*10+500_000)/1_000_000) + "M"
	case value >= 1_000:
		if value%1_000 == 0 {
			return strconv.FormatInt(value/1_000, 10) + "K"
		}
		return formatTenths((value*10+500)/1_000) + "K"
	default:
		return strconv.FormatInt(value, 10)
	}
}

func formatTenths(tenths int64) string {
	return strconv.FormatInt(tenths/10, 10) + "." + strconv.FormatInt(tenths%10, 10)
}
