// Package conformance 插件契约测试（K0 · F5）。
//
// 一份测试，插件跑通才算合规：身份、权限词、动作、统一形状的界面贡献、组件树、
// 图标、中英字典、能力 key、出网声明 —— 全部按宿主**归一后**的结果判，而不是看插件自己怎么说。
// 外部插件的界面贡献与字典以磁盘上的 plugin.json 为准（宿主只信它），所以用 Options 传进来；
// 内置轨没有 manifest，直接从插件实例上读。
//
// 用法：
//
//	report := conformance.Run(context.Background(), p, conformance.Options{Areas: m.Areas, I18n: m.I18n, Hosts: hosts})
//	require.True(t, report.OK(), "%s", report.Error())
package conformance

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/kue02/krss/sdk/plugin"
)

// Options 外部插件的 manifest 侧输入（宿主只信磁盘上的 plugin.json）。
type Options struct {
	// Areas manifest 里声明的统一形状贡献；nil = 从插件实例上读（内置轨）。
	Areas []plugin.AreaContribution
	// Contributions 旧轨（surface）贡献；nil = 从插件实例 ContributionsProvider 上读。
	Contributions []plugin.Contribution
	// I18n manifest 里的字典：lang → key → 文案。
	I18n map[string]map[string]string
	// Hosts manifest 里声明的可代抓域名；空 = 读 Meta().Network.Hosts。
	Hosts []string
	// PluginDir 插件包在磁盘上的目录；非空时包内图标资产会额外校验文件存在 / 普通文件 / 非 symlink / ≤2MB。
	// 留空 = 只校验写法，不校验文件存在（保持旧调用兼容）。
	PluginDir string
}

// Report 一次契约测试的结果。
type Report struct {
	// Checks 跑了多少项检查。
	Checks int
	// Failures 不通过的项（每条一句话，带上哪里错）。
	Failures []string
}

// OK 全部通过。
func (r Report) OK() bool { return len(r.Failures) == 0 }

// Error 把不通过的项拼成一段话（给 require / t.Errorf 用）。
func (r Report) Error() string {
	if r.OK() {
		return ""
	}
	return fmt.Sprintf("契约测试 %d 项不通过：\n- %s", len(r.Failures), strings.Join(r.Failures, "\n- "))
}

var pluginIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

type checker struct {
	report Report
	opts   Options
}

func (c *checker) check() { c.report.Checks++ }

func (c *checker) fail(format string, args ...any) {
	c.report.Failures = append(c.report.Failures, fmt.Sprintf(format, args...))
}

// Run 对一个插件跑契约测试。
func Run(ctx context.Context, p plugin.Plugin, opts Options) Report {
	c := &checker{opts: opts}
	if p == nil {
		c.fail("插件是 nil")
		return c.report
	}
	meta := p.Meta()
	c.checkMeta(meta)
	actions := c.checkActions(p)
	areas := opts.Areas
	if areas == nil {
		if provider, ok := p.(plugin.AreaContributionsProvider); ok {
			areas = provider.AreaContributions()
		}
	}
	contributions := opts.Contributions
	if contributions == nil {
		if provider, ok := p.(plugin.ContributionsProvider); ok {
			contributions = provider.Contributions()
		}
	}
	c.checkAreas(meta, areas, actions)
	c.checkContributions(contributions)
	c.checkI18n(areas, opts.I18n)
	c.checkProvides(meta)
	c.checkCapabilities(ctx, p, meta)
	c.checkNetwork(meta, opts.Hosts)
	c.checkTasks(p)
	c.checkCLIJSON(meta)
	return c.report
}

func (c *checker) checkMeta(meta plugin.Meta) {
	c.check()
	if !pluginIDPattern.MatchString(meta.ID) {
		c.fail("Meta.ID %q 不合法（只允许字母数字与 . _ -，且以字母数字开头）", meta.ID)
	}
	c.check()
	if strings.TrimSpace(meta.Version) == "" {
		c.fail("Meta.Version 是空的")
	}
	c.check()
	switch meta.Transport {
	case "", plugin.TransportBuiltin, plugin.TransportHTTP, plugin.TransportCLIJSON:
	default:
		c.fail("Meta.Transport %q 宿主不支持（只有 builtin / http / cli-json）", meta.Transport)
	}
	c.check()
	if strings.TrimSpace(meta.Name) == "" {
		c.fail("Meta.Name 是空的")
	}
	c.check()
	c.checkIconReference("meta.icon", meta.Icon)
	for i, badge := range meta.Badges {
		c.check()
		c.checkIconReference(fmt.Sprintf("meta.badges[%d].icon", i), badge.Icon)
	}
	seen := make(map[string]bool, len(meta.Permissions))
	for _, perm := range meta.Permissions {
		perm = strings.TrimSpace(perm)
		// 内部词 settings（PermissionSettings）不是可授予能力，宿主上传 / 授权链路都跳过它，
		// 契约自检同一口径放行，不按未知词报错。
		if perm == plugin.PermissionSettings {
			continue
		}
		c.check()
		// 宿主把声明词裁空白后才进授权链路（declaredPluginGrants / effectivePermissions），契约自检同一口径；
		// 裁完是空串 / 仍不是能力词的照旧报，重复声明仍按原样词判。
		if !plugin.IsValidPermission(perm) {
			c.fail("Meta.Permissions 里的 %q 不是宿主能力词（词表：%s）", perm, strings.Join(plugin.PermissionWords(), " / "))
			continue
		}
		if seen[perm] {
			c.fail("Meta.Permissions 里 %q 重复声明", perm)
		}
		seen[perm] = true
	}
}

func (c *checker) checkActions(p plugin.Plugin) map[string]plugin.Action {
	out := make(map[string]plugin.Action)
	for _, action := range p.Actions() {
		c.check()
		id := action.ID()
		if strings.TrimSpace(id) == "" {
			c.fail("有一个动作的 ID 是空的")
			continue
		}
		if _, dup := out[id]; dup {
			c.fail("动作 ID %q 重复", id)
			continue
		}
		out[id] = action
		c.check()
		if strings.TrimSpace(action.Label()) == "" {
			c.fail("动作 %q 没有 Label", id)
		}
	}
	return out
}

func (c *checker) checkAreas(meta plugin.Meta, areas []plugin.AreaContribution, actions map[string]plugin.Action) {
	if len(areas) == 0 {
		return
	}
	declared := make(map[string]bool, len(meta.Permissions))
	for _, perm := range meta.Permissions {
		declared[strings.TrimSpace(perm)] = true
	}
	normalized := plugin.NormalizeAreaContributions(meta.ID, areas, meta.Permissions)
	kept := make(map[string]bool, len(normalized))
	for _, item := range normalized {
		kept[item.ID] = true
	}
	for _, item := range areas {
		c.check()
		id := plugin.AreaContributionID(meta.ID, item.ID)
		if !kept[id] {
			c.fail("area 贡献 %q 会被宿主丢弃：%s", item.ID, plugin.AreaContributionProblem(item))
			continue
		}
		for _, target := range item.Refresh {
			c.check()
			if !plugin.ValidRefreshTarget(target) {
				c.fail("area 贡献 %q 的 refresh %q 不是已知目标（已知：%s）", item.ID, target, strings.Join(plugin.RefreshTargets, " / "))
			}
		}
		c.check()
		c.checkIconReference(fmt.Sprintf("areas[%q].icon", item.ID), item.Icon)
		if item.Modal != nil {
			c.check()
			c.checkIconReference(fmt.Sprintf("areas[%q].modal.icon", item.ID), item.Modal.Icon)
			// 严格组件树校验：归一化路径会清洗降级，契约测试仍用严格口径报错。
			if err := plugin.ValidateComponentTree(item.Modal.Body); err != nil {
				c.fail("area 贡献 %q 的 modal body 组件树不合规：%s", item.ID, err)
			}
			if err := plugin.ValidateComponentTree(item.Modal.Footer); err != nil {
				c.fail("area 贡献 %q 的 modal footer 组件树不合规：%s", item.ID, err)
			}
			c.checkComponentTreeIcons(fmt.Sprintf("areas[%q].modal.body", item.ID), item.Modal.Body)
			c.checkComponentTreeIcons(fmt.Sprintf("areas[%q].modal.footer", item.ID), item.Modal.Footer)
		}
		if item.Query != nil {
			c.check()
			c.checkDataSourceIcons(fmt.Sprintf("areas[%q]", item.ID), item.Query)
		}
		// 入口级必须写清需要哪些宿主能力：宿主按「声明即申请、授权才放行」决定入口是否下发。
		// 省略等于对所有人显示入口、点开才报未授权 —— 统一形状的贡献不允许这样（行内动作的 requirePermissions 可省略）。
		if plugin.IsUnifiedArea(item.Area) {
			c.check()
			if len(item.RequirePermissions) == 0 {
				c.fail("area 贡献 %q 没声明 requirePermissions：统一形状的入口必须写清它需要哪些宿主能力，宿主按「声明即申请、授权才放行」决定是否下发入口", item.ID)
			}
		}
		c.check()
		for _, perm := range item.RequirePermissions {
			c.check()
			word := strings.TrimSpace(perm)
			if !plugin.IsValidPermission(word) {
				c.fail("area 贡献 %q 的 requirePermissions %q 不是宿主能力词", item.ID, perm)
			} else if !declared[word] {
				c.fail("area 贡献 %q 要求 %q，但 Meta.Permissions 没声明它", item.ID, perm)
			}
		}
		for _, actionID := range plugin.AreaContributionActions(item) {
			c.check()
			action, ok := actions[actionID]
			if !ok {
				c.fail("area 贡献 %q 引用了不存在的动作 %q", item.ID, actionID)
				continue
			}
			if _, ok := action.(plugin.Invoker); !ok {
				c.fail("area 贡献 %q 引用的动作 %q 没实现 Invoker（界面直调不了）", item.ID, actionID)
			}
		}
		if item.Query == nil {
			continue
		}
		for _, row := range item.Query.Actions {
			c.check()
			for _, perm := range row.RequirePermissions {
				c.check()
				word := strings.TrimSpace(perm)
				if !plugin.IsValidPermission(word) || !declared[word] {
					c.fail("area 贡献 %q 的行内动作 %q 要求 %q，但它不是该插件声明的能力词", item.ID, row.ID, perm)
				}
			}
		}
	}
}

// checkComponentTreeIcons 递归校验组件树节点 Props 里的 icon 写法（empty 等组件的图标走 props.icon）。
func (c *checker) checkComponentTreeIcons(where string, nodes []plugin.ComponentNode) {
	for i, node := range nodes {
		path := fmt.Sprintf("%s[%d]", where, i)
		if raw, ok := node.Props["icon"].(string); ok {
			c.checkIconReference(path+".icon", raw)
		}
		c.checkComponentTreeIcons(path+".children", node.Children)
	}
}

// checkDataSourceIcons 校验数据源贡献里各处图标写法：行内动作 / 过渡态 / 三态。
func (c *checker) checkDataSourceIcons(where string, query *plugin.DataSource) {
	if query == nil {
		return
	}
	for _, row := range query.Actions {
		c.check()
		c.checkIconReference(fmt.Sprintf("%s.actions[%q].icon", where, row.ID), row.Icon)
		if row.States != nil {
			if row.States.Pending != nil {
				c.check()
				c.checkIconReference(fmt.Sprintf("%s.actions[%q].states.pending.icon", where, row.ID), row.States.Pending.Icon)
			}
			if row.States.Done != nil {
				c.check()
				c.checkIconReference(fmt.Sprintf("%s.actions[%q].states.done.icon", where, row.ID), row.States.Done.Icon)
			}
		}
	}
	states := []struct {
		name  string
		state *plugin.StateSpec
	}{
		{"idle", query.States.Idle}, {"loading", query.States.Loading},
		{"empty", query.States.Empty}, {"error", query.States.Error},
	}
	for _, st := range states {
		if st.state != nil {
			c.check()
			c.checkIconReference(fmt.Sprintf("%s.states.%s.icon", where, st.name), st.state.Icon)
		}
	}
}

// checkContributions 校验旧轨（surface）贡献的图标与 refresh 目标。
func (c *checker) checkContributions(contributions []plugin.Contribution) {
	for i, item := range contributions {
		c.check()
		c.checkIconReference(fmt.Sprintf("contributions[%d].icon", i), item.Icon)
		for _, target := range item.Refresh {
			c.check()
			if !plugin.ValidRefreshTarget(target) {
				c.fail("contributions[%d] 的 refresh %q 不是已知目标（已知：%s）", i, target, strings.Join(plugin.RefreshTargets, " / "))
			}
		}
	}
}

// checkIconReference 校验图标写法：内置名语法或包内相对资产路径；给了 PluginDir 时再校验文件存在性。
func (c *checker) checkIconReference(where, value string) {
	if strings.TrimSpace(value) == "" {
		return
	}
	if !plugin.IsValidIconReference(value) {
		c.fail("图标 %q 写法不合法（应为内置图标名或包内相对图片路径）：%s", value, where)
		return
	}
	if plugin.IsIconAssetPath(value) && strings.TrimSpace(c.opts.PluginDir) != "" {
		c.checkIconAssetFile(where, value)
	}
}

// checkIconAssetFile 校验包内图标资产：存在、普通文件、非 symlink、非空、≤2MB。
func (c *checker) checkIconAssetFile(where, raw string) {
	dir := strings.TrimSpace(c.opts.PluginDir)
	full := filepath.Join(dir, filepath.Clean(filepath.FromSlash(raw)))
	info, err := os.Lstat(full)
	if err != nil {
		c.fail("图标文件缺失：%s（%s）", where, raw)
		return
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > 2<<20 {
		c.fail("图标文件非法（必须是 ≤2MB 的普通文件，不能是符号链接）：%s（%s）", where, raw)
	}
}

func (c *checker) checkI18n(areas []plugin.AreaContribution, dict map[string]map[string]string) {
	if dict == nil {
		return
	}
	for _, lang := range plugin.Langs {
		c.check()
		if len(dict[lang]) == 0 {
			c.fail("字典缺 %s 语言（宿主支持 %s，中英必须同步）", lang, strings.Join(plugin.Langs, " / "))
		}
	}
	base := dict["zh"]
	for lang, entries := range dict {
		if lang == "zh" {
			continue
		}
		for key := range base {
			c.check()
			if _, ok := entries[key]; !ok {
				c.fail("字典 %s 缺键 %q（zh 有）", lang, key)
			}
		}
		for key := range entries {
			c.check()
			if _, ok := base[key]; !ok {
				c.fail("字典 zh 缺键 %q（%s 有）", key, lang)
			}
		}
	}
	referenced := referencedKeys(areas)
	for _, key := range referenced {
		for _, lang := range plugin.Langs {
			c.check()
			if _, ok := dict[lang][key]; !ok {
				c.fail("贡献里引用的文案键 %q 在 %s 字典里没有", key, lang)
			}
		}
	}
}

// referencedKeys 把贡献序列化成 JSON 再走一遍，收集所有 {"$t":"key"}（组件树、状态文案里都有）。
func referencedKeys(areas []plugin.AreaContribution) []string {
	raw, err := json.Marshal(areas)
	if err != nil {
		return nil
	}
	var tree any
	if err := json.Unmarshal(raw, &tree); err != nil {
		return nil
	}
	found := map[string]bool{}
	var walk func(node any)
	walk = func(node any) {
		switch typed := node.(type) {
		case map[string]any:
			if key, ok := typed["$t"].(string); ok && len(typed) == 1 {
				found[key] = true
				return
			}
			for _, value := range typed {
				walk(value)
			}
		case []any:
			for _, value := range typed {
				walk(value)
			}
		}
	}
	walk(tree)
	out := make([]string, 0, len(found))
	for key := range found {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func (c *checker) checkCapabilities(ctx context.Context, p plugin.Plugin, meta plugin.Meta) {
	host, err := plugin.NewCapabilityHost(ctx, p, meta.ID)
	if err != nil {
		c.check()
		c.fail("注册能力失败：%v", err)
		// 不 return：已经登记上的 key 继续逐条查，插件作者一次看到全部问题。
	}
	seen := make(map[string]bool)
	for _, key := range host.Keys() {
		c.check()
		// 宿主 capabilityPermission 先裁空白再认 key，契约自检同一口径；裁完是空串 / 仍不是能力词 /
		// 裁后没在 Meta.Permissions（或 Provides）里声明的照旧报（不放宽），重复登记仍按原样 key 判。
		word := strings.TrimSpace(key)
		if word == "" {
			c.fail("登记了一个空的能力 key")
			continue
		}
		if seen[key] {
			c.fail("能力 key %q 重复登记", key)
		}
		seen[key] = true
		c.checkRegisteredCapability(meta, key)
	}
}

// checkTasks 校验周期任务声明：实现 ScheduledTaskHandler 且返回非空 schedule 时，
// 间隔必须 >= MinTaskIntervalSeconds，否则宿主不予调度。
func (c *checker) checkTasks(p plugin.Plugin) {
	tp, ok := p.(plugin.TaskProvider)
	if !ok {
		return
	}
	for _, h := range tp.TaskHandlers() {
		if h == nil || h.HandlerID() == "" {
			continue
		}
		scheduled, ok := h.(plugin.ScheduledTaskHandler)
		if !ok {
			continue
		}
		c.check()
		sched := scheduled.TaskSchedule()
		if sched == nil {
			continue
		}
		if !sched.Valid() {
			c.fail("任务处理器 %q 的周期间隔 %d 秒非法：必须 >= %d 秒", h.HandlerID(), sched.IntervalSeconds, plugin.MinTaskIntervalSeconds)
		}
	}
}

func (c *checker) checkNetwork(meta plugin.Meta, hosts []string) {
	declaresNetwork := false
	for _, perm := range meta.Permissions {
		// 与宿主同一口径：声明词先裁空白再认（宿主 DeclaresPermission / 授权链路都按裁过的词判）。
		if strings.TrimSpace(perm) == plugin.PermissionNetwork {
			declaresNetwork = true
		}
	}
	if !declaresNetwork {
		return
	}
	c.check()
	if hosts == nil && meta.Network != nil {
		hosts = meta.Network.Hosts
	}
	if len(plugin.NormalizeHosts(hosts)) == 0 {
		c.fail("声明了 network 能力，却没声明任何可代抓的域名（network.hosts）")
	}
}
