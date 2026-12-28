// Package sharelinks 实现只读分享链接插件：目标校验、KV 存储、右键快速分享与公开只读输出。
package sharelinks

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kue02/krss/sdk"
	"github.com/kue02/krss/sdk/plugin"
)

const (
	pluginID       = "share-links"
	pluginVersion  = "0.0.1"
	sdkVersion     = "0.1.7"
	minHostVersion = "1.4.8"

	collectionLinks = "links"

	targetView        = "view"
	targetFolder      = "folder"
	targetSmartFolder = "smart_folder"
	targetFeeds       = "feeds"

	maxFeedIDs           = 100
	maxPublicEntries     = 50
	defaultQuickShareTTL = 30 * 24 * time.Hour
)

// Host 是插件对宿主只读数据 API 的最小依赖面（*sdk.Host 天然满足）。
type Host interface {
	HostFeeds(ctx context.Context) ([]plugin.HostFeed, error)
	HostFolders(ctx context.Context) ([]plugin.HostFolder, error)
	HostFilters(ctx context.Context) ([]plugin.HostFilter, error)
	HostEntries(ctx context.Context, q plugin.HostEntriesQuery) ([]plugin.HostEntry, error)
}

// Store 是插件对自身 KV 存储的最小依赖面（*sdk.Data 天然满足）。
type Store interface {
	Get(ctx context.Context, collection, key string) (string, bool, error)
	Put(ctx context.Context, collection, key, value string) error
	List(ctx context.Context, collection, prefix string) (map[string]string, error)
	Delete(ctx context.Context, collection, key string) error
}

// Link 是一条只读分享链接的持久化形状。
type Link struct {
	ID         string   `json:"id"`
	Token      string   `json:"token"`
	TargetType string   `json:"targetType"`
	TargetID   string   `json:"targetId,omitempty"`
	TargetKey  string   `json:"targetKey,omitempty"`
	FeedIDs    []string `json:"feedIds,omitempty"`
	WebEnabled bool     `json:"webEnabled"`
	ExpiresAt  string   `json:"expiresAt,omitempty"`
	CreatedAt  string   `json:"createdAt"`
}

// LinkView 是给面板/右键对话框使用的展示形状（含计算出的状态与完整地址）。
type LinkView struct {
	Link
	TargetName    string `json:"targetName"`
	TargetMissing bool   `json:"targetMissing"`
	Expired       bool   `json:"expired"`
	WebURL        string `json:"webUrl"`
	JSONURL       string `json:"jsonUrl"`
	AtomURL       string `json:"atomUrl"`
}

type createInput struct {
	TargetType string
	TargetKey  string
	TargetID   string
	FeedIDs    []string
	WebEnabled bool
	ExpiresAt  string
}

// 内部错误语义（公开端点据此映射 HTTP 状态与输出形状）。
var (
	errNotFound             = errors.New("share link not found")
	errExpired              = errors.New("share link expired")
	errWebDisabled          = errors.New("share web disabled")
	errTargetMissing        = errors.New("share target missing")
	errRecommendUnavailable = errors.New("recommended feed temporarily unavailable")
	errHostFailed           = errors.New("host data unavailable")
)

var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{32}$`)

// New 构造插件实例。host / store 由 main 注入 sdk.NewHost() / sdk.NewData()。
func New(host Host, store Store) *Plugin {
	return &Plugin{
		host:  host,
		store: store,
		now:   time.Now,
	}
}

func (p *Plugin) nowTime() time.Time {
	if p != nil && p.now != nil {
		return p.now()
	}
	return time.Now()
}

func (p *Plugin) hostFailure(err error) error {
	if err == nil {
		return nil
	}
	var he *sdk.HostError
	if errors.As(err, &he) {
		if he.NotGranted() {
			return fmt.Errorf("插件需要宿主授权（%s）：请在「设置 → 插件 → 授权」中授予所需权限", he.Op)
		}
		return fmt.Errorf("宿主数据接口请求失败（%s）：%s", he.Op, he.Reason)
	}
	return fmt.Errorf("宿主数据接口不可用：%w", err)
}

func (p *Plugin) newToken(ctx context.Context) (string, error) {
	for i := 0; i < 6; i++ {
		buf := make([]byte, 24)
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		token := base64.RawURLEncoding.EncodeToString(buf)
		if _, exists, err := p.store.Get(ctx, collectionLinks, token); err != nil {
			return "", err
		} else if !exists {
			return token, nil
		}
	}
	return "", errors.New("生成分享令牌失败，请重试")
}

func newID() (string, error) {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func viewName(key string) string {
	if name, ok := plugin.HostViewKeyNames[key]; ok {
		return name
	}
	return key
}

func publicURL(baseURL, token string) string {
	b := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if b != "" {
		u, err := url.Parse(b)
		if err == nil && (strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")) && u.Host != "" {
			return b + "/share/" + token
		}
	}
	return "/share/" + token
}

func (p *Plugin) viewOf(ctx context.Context, link Link, baseURL string) (LinkView, error) {
	view := LinkView{Link: link}
	view.WebURL = publicURL(baseURL, link.Token)
	view.JSONURL = view.WebURL + "/json"
	view.AtomURL = view.WebURL + "/feed.xml"
	view.Expired = linkExpired(link, p.nowTime())
	name, missing, err := p.resolveTargetName(ctx, link)
	if err != nil {
		// 与旧宿主 toSummary 口径一致：单个目标名解析失败时降级为「目标缺失」，
		// 不中断整列链接展示（宿主短暂不可用时面板仍可看、可撤销）。
		missing = true
		name = ""
	}
	view.TargetName = name
	view.TargetMissing = missing
	return view, nil
}

func linkExpired(link Link, now time.Time) bool {
	if strings.TrimSpace(link.ExpiresAt) == "" {
		return false
	}
	exp, err := time.Parse(time.RFC3339, link.ExpiresAt)
	if err != nil {
		return true
	}
	return !now.Before(exp)
}

// normalizeFeedIDs 去重、校验并规范化订阅 ID（保序，1–100 个）。
func normalizeFeedIDs(raw []string) ([]string, error) {
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, item := range raw {
		s := strings.TrimSpace(item)
		if s == "" {
			continue
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("无效的订阅 ID：%s", s)
		}
		id := strconv.FormatInt(n, 10)
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil, errors.New("请至少选择一个订阅")
	}
	if len(out) > maxFeedIDs {
		return nil, fmt.Errorf("一次最多分享 %d 个订阅", maxFeedIDs)
	}
	return out, nil
}

func normalizePositiveID(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("目标 ID 不能为空")
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return "", fmt.Errorf("无效的目标 ID：%s", s)
	}
	return strconv.FormatInt(n, 10), nil
}

// validateTarget 校验创建时的目标并返回规范化后的字段。
func (p *Plugin) validateTarget(ctx context.Context, in createInput) (createInput, error) {
	out := in
	switch strings.TrimSpace(in.TargetType) {
	case targetView:
		out.TargetType = targetView
		key := strings.TrimSpace(in.TargetKey)
		if !plugin.IsHostViewKey(key) {
			return out, fmt.Errorf("无效的视图：%s", key)
		}
		out.TargetKey = key
		out.TargetID = ""
		out.FeedIDs = nil
	case targetFolder:
		out.TargetType = targetFolder
		id, err := normalizePositiveID(in.TargetID)
		if err != nil {
			return out, errors.New("请选择文件夹")
		}
		folders, err := p.host.HostFolders(ctx)
		if err != nil {
			return out, p.hostFailure(err)
		}
		found := false
		for _, f := range folders {
			if f.ID == id {
				found = true
				break
			}
		}
		if !found {
			return out, fmt.Errorf("文件夹不存在：%s", id)
		}
		out.TargetID = id
		out.TargetKey = ""
		out.FeedIDs = nil
	case targetSmartFolder:
		out.TargetType = targetSmartFolder
		id, err := normalizePositiveID(in.TargetID)
		if err != nil {
			return out, errors.New("请选择智能文件夹")
		}
		filters, err := p.host.HostFilters(ctx)
		if err != nil {
			return out, p.hostFailure(err)
		}
		found := false
		for _, f := range filters {
			if f.ID == id && strings.EqualFold(f.Kind, "view") {
				found = true
				break
			}
		}
		if !found {
			return out, fmt.Errorf("智能文件夹不存在：%s", id)
		}
		out.TargetID = id
		out.TargetKey = ""
		out.FeedIDs = nil
	case targetFeeds:
		out.TargetType = targetFeeds
		ids, err := normalizeFeedIDs(in.FeedIDs)
		if err != nil {
			return out, err
		}
		feeds, err := p.host.HostFeeds(ctx)
		if err != nil {
			return out, p.hostFailure(err)
		}
		titleByID := make(map[string]string, len(feeds))
		for _, f := range feeds {
			titleByID[f.ID] = f.Title
		}
		for _, id := range ids {
			if _, ok := titleByID[id]; !ok {
				return out, fmt.Errorf("订阅 %s 不存在", id)
			}
		}
		out.FeedIDs = ids
		out.TargetID = ""
		out.TargetKey = ""
	default:
		return out, fmt.Errorf("不支持的分享目标：%s", in.TargetType)
	}
	return out, nil
}

// createLink 校验目标、有效期并落库。
func (p *Plugin) createLink(ctx context.Context, in createInput, baseURL string) (LinkView, error) {
	validated, err := p.validateTarget(ctx, in)
	if err != nil {
		return LinkView{}, err
	}
	now := p.nowTime().UTC()
	expiresAt := ""
	if raw := strings.TrimSpace(in.ExpiresAt); raw != "" {
		exp, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return LinkView{}, errors.New("有效期格式不正确")
		}
		if !exp.After(now) {
			return LinkView{}, errors.New("有效期必须晚于当前时间")
		}
		expiresAt = exp.UTC().Format(time.RFC3339)
	}
	token, err := p.newToken(ctx)
	if err != nil {
		return LinkView{}, err
	}
	id, err := newID()
	if err != nil {
		return LinkView{}, err
	}
	link := Link{
		ID:         id,
		Token:      token,
		TargetType: validated.TargetType,
		TargetID:   validated.TargetID,
		TargetKey:  validated.TargetKey,
		FeedIDs:    validated.FeedIDs,
		WebEnabled: in.WebEnabled,
		ExpiresAt:  expiresAt,
		CreatedAt:  now.Format(time.RFC3339),
	}
	raw, err := json.Marshal(link)
	if err != nil {
		return LinkView{}, err
	}
	if err := p.store.Put(ctx, collectionLinks, token, string(raw)); err != nil {
		return LinkView{}, fmt.Errorf("保存分享链接失败：%w", err)
	}
	return p.viewOf(ctx, link, baseURL)
}

func (p *Plugin) loadLinks(ctx context.Context) ([]Link, error) {
	values, err := p.store.List(ctx, collectionLinks, "")
	if err != nil {
		return nil, fmt.Errorf("读取分享链接失败：%w", err)
	}
	links := make([]Link, 0, len(values))
	for token, raw := range values {
		var link Link
		if err := json.Unmarshal([]byte(raw), &link); err != nil {
			continue // 跳过损坏记录，不让单条坏数据拖垮面板/公开端点
		}
		if link.Token == "" {
			link.Token = token
		}
		if link.ID == "" {
			link.ID = link.Token
		}
		links = append(links, link)
	}
	sort.Slice(links, func(i, j int) bool {
		ti, _ := time.Parse(time.RFC3339, links[i].CreatedAt)
		tj, _ := time.Parse(time.RFC3339, links[j].CreatedAt)
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		return links[i].ID > links[j].ID
	})
	return links, nil
}

func (p *Plugin) listLinks(ctx context.Context, baseURL string) ([]LinkView, error) {
	links, err := p.loadLinks(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]LinkView, 0, len(links))
	for _, link := range links {
		view, err := p.viewOf(ctx, link, baseURL)
		if err != nil {
			return nil, err
		}
		out = append(out, view)
	}
	return out, nil
}

func (p *Plugin) revokeLink(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("缺少要撤销的链接 ID")
	}
	links, err := p.loadLinks(ctx)
	if err != nil {
		return err
	}
	for _, link := range links {
		if link.ID == id || link.Token == id {
			if err := p.store.Delete(ctx, collectionLinks, link.Token); err != nil {
				return fmt.Errorf("撤销分享链接失败：%w", err)
			}
			return nil
		}
	}
	return errors.New("分享链接不存在或已撤销")
}

// resolveTargetName 解析目标展示名与「是否已被删除」；宿主不可用时返回错误。
func (p *Plugin) resolveTargetName(ctx context.Context, link Link) (string, bool, error) {
	switch link.TargetType {
	case targetView:
		if !plugin.IsHostViewKey(link.TargetKey) {
			return "", true, nil
		}
		return viewName(link.TargetKey), false, nil
	case targetFolder:
		folders, err := p.host.HostFolders(ctx)
		if err != nil {
			return "", false, p.hostFailure(err)
		}
		for _, f := range folders {
			if f.ID == link.TargetID {
				return f.Name, false, nil
			}
		}
		return "已删除的文件夹", true, nil
	case targetSmartFolder:
		filters, err := p.host.HostFilters(ctx)
		if err != nil {
			return "", false, p.hostFailure(err)
		}
		for _, f := range filters {
			if f.ID == link.TargetID && strings.EqualFold(f.Kind, "view") {
				return f.Name, false, nil
			}
		}
		return "已删除的智能文件夹", true, nil
	case targetFeeds:
		feeds, err := p.host.HostFeeds(ctx)
		if err != nil {
			return "", false, p.hostFailure(err)
		}
		titleByID := make(map[string]string, len(feeds))
		for _, f := range feeds {
			titleByID[f.ID] = f.Title
		}
		titles := make([]string, 0, len(link.FeedIDs))
		for _, id := range link.FeedIDs {
			if title, ok := titleByID[id]; ok {
				titles = append(titles, title)
			}
		}
		if len(titles) == 0 {
			return "已删除的订阅", true, nil
		}
		return composeFeedTitle(titles), false, nil
	default:
		return "", true, nil
	}
}

func composeFeedTitle(titles []string) string {
	if len(titles) <= 3 {
		return strings.Join(titles, "、")
	}
	return titles[0] + "、" + titles[1] + fmt.Sprintf(" 等 %d 个订阅", len(titles))
}

// resolvePublic 读链接并校验存在/过期/目标；webEnabled 由调用方按 HTML 端点检查。
func (p *Plugin) resolvePublic(ctx context.Context, token string) (Link, string, time.Time, error) {
	if !tokenPattern.MatchString(token) {
		return Link{}, "", time.Time{}, errNotFound
	}
	raw, ok, err := p.store.Get(ctx, collectionLinks, token)
	if err != nil {
		return Link{}, "", time.Time{}, fmt.Errorf("%w: %v", errHostFailed, err)
	}
	if !ok {
		return Link{}, "", time.Time{}, errNotFound
	}
	var link Link
	if err := json.Unmarshal([]byte(raw), &link); err != nil {
		return Link{}, "", time.Time{}, errNotFound
	}
	if link.Token == "" {
		link.Token = token
	}
	now := p.nowTime()
	if linkExpired(link, now) {
		return Link{}, "", time.Time{}, errExpired
	}
	name, missing, err := p.resolveTargetName(ctx, link)
	if err != nil {
		return Link{}, "", time.Time{}, err
	}
	if missing {
		return Link{}, "", time.Time{}, errTargetMissing
	}
	created, _ := time.Parse(time.RFC3339, link.CreatedAt)
	if created.IsZero() {
		created = now.UTC()
	}
	return link, name, created, nil
}

// publicEntries 按分享目标取条目（宿主已完成 folder 子树、feed 合并去重排序与截断）。
func (p *Plugin) publicEntries(ctx context.Context, link Link, targetMissing *bool) ([]plugin.HostEntry, error) {
	q := plugin.HostEntriesQuery{Limit: maxPublicEntries}
	switch link.TargetType {
	case targetView:
		if !plugin.IsHostViewKey(link.TargetKey) {
			*targetMissing = true
			return nil, nil
		}
		q.View = link.TargetKey
	case targetFolder:
		q.FolderID = link.TargetID
	case targetSmartFolder:
		q.FilterID = link.TargetID
	case targetFeeds:
		q.FeedIDs = append([]string(nil), link.FeedIDs...)
	default:
		*targetMissing = true
		return nil, nil
	}
	entries, err := p.host.HostEntries(ctx, q)
	if err != nil {
		var he *sdk.HostError
		if errors.As(err, &he) {
			switch he.Status {
			case http.StatusNotFound:
				*targetMissing = true
				return nil, nil
			case http.StatusServiceUnavailable:
				return nil, errRecommendUnavailable
			}
		}
		return nil, fmt.Errorf("%w: %v", errHostFailed, err)
	}
	if entries == nil {
		entries = []plugin.HostEntry{}
	}
	return entries, nil
}

func safeEntryURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return ""
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
		return trimmed
	default:
		return ""
	}
}

func parseEntryTime(raw string) *time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		if t2, err2 := time.Parse(time.RFC3339Nano, s); err2 == nil {
			t = t2
		} else {
			return nil
		}
	}
	return &t
}

func updatedAt(entries []plugin.HostEntry, fallback time.Time) time.Time {
	var latest *time.Time
	for _, entry := range entries {
		t := parseEntryTime(entry.PublishedAt)
		if t == nil {
			continue
		}
		if latest == nil || t.After(*latest) {
			latest = t
		}
	}
	if latest != nil {
		return *latest
	}
	return fallback
}

func formatUTC(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func formatLocal(t time.Time) string {
	return t.Local().Format("2006-01-02 15:04")
}

// ---- 动作参数解析（bridge JSON 数字可能是 float64 / json.Number / string） ----

func paramString(params map[string]any, key string) string {
	if params == nil {
		return ""
	}
	return stringifyValue(params[key])
}

func stringifyValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return x.String()
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return ""
		}
		if x == math.Trunc(x) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case bool:
		return strconv.FormatBool(x)
	default:
		return strings.TrimSpace(fmt.Sprint(x))
	}
}

func paramBool(params map[string]any, key string) (bool, bool) {
	if params == nil {
		return false, false
	}
	switch x := params[key].(type) {
	case bool:
		return x, true
	case string:
		s := strings.ToLower(strings.TrimSpace(x))
		switch s {
		case "true", "1", "yes", "on":
			return true, true
		case "false", "0", "no", "off":
			return false, true
		}
	case float64:
		return x != 0, true
	}
	return false, false
}

func paramStringSlice(params map[string]any, key string) []string {
	if params == nil {
		return nil
	}
	switch x := params[key].(type) {
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			out = append(out, stringifyValue(item))
		}
		return out
	case string:
		if strings.TrimSpace(x) == "" {
			return nil
		}
		return []string{x}
	}
	return nil
}
