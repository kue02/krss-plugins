// Package scaffold 实现 `krss-plugin init`：按模板在目标目录生成可用插件骨架。
package scaffold

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"

	"github.com/kue02/krss/sdk/cmd/krss-plugin/internal/sdkpath"
	"github.com/kue02/krss/sdk/plugin"
)

// 支持的脚手架模板种类。
const (
	KindBasic       = "basic"
	KindSandboxView = "sandbox-view"
)

// Options init 命令的输入。
type Options struct {
	ID          string
	Name        string
	Description string
	Version     string
	Kind        string
	Force       bool
}

// 插件 id 字符集（与宿主 / conformance 同一口径）。
var pluginIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

//go:embed all:templates
var templateFS embed.FS

// TemplateData 渲染模板时的替换值。
type TemplateData struct {
	ID          string
	Name        string
	Description string
	Version     string
	Entrypoint  string
	Module      string
	SDKVersion  string
	// SDKReplace 本机 SDK 目录的绝对路径（slash 形式）；定位不到时为空，
	// go.mod 模板据此决定是否写本地 replace。路径在脚手架运行时解析注入，不写死在模板文本里。
	SDKReplace string
}

// Validate 校验 init 输入参数；返回第一条不合法原因。
func (o Options) Validate() error {
	if !pluginIDPattern.MatchString(o.ID) {
		return errors.New("id 不合法：只允许字母数字与 . _ -，且以字母数字开头")
	}
	if strings.TrimSpace(o.Name) == "" {
		return errors.New("name 不能为空")
	}
	switch o.Kind {
	case KindBasic, KindSandboxView:
	default:
		return fmt.Errorf("kind 不合法：只支持 %s / %s", KindBasic, KindSandboxView)
	}
	if strings.TrimSpace(o.Version) == "" {
		return errors.New("version 不能为空")
	}
	return nil
}

// Generate 在 dir 下生成插件骨架。目录已存在且非空时，除非 Force 否则报错不覆盖。
func Generate(dir string, opts Options) error {
	if err := opts.Validate(); err != nil {
		return err
	}

	entries, err := os.ReadDir(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	case err != nil:
		return err
	case len(entries) > 0 && !opts.Force:
		return fmt.Errorf("目录 %s 已存在且非空（加 --force 覆盖）", dir)
	}

	sdkDir, sdkFound := sdkpath.Locate()
	data := TemplateData{
		ID:          opts.ID,
		Name:        opts.Name,
		Description: opts.Description,
		Version:     opts.Version,
		Entrypoint:  opts.ID,
		Module:      opts.ID,
		SDKVersion:  plugin.SDKVersion,
	}
	if sdkFound {
		data.SDKReplace = filepath.ToSlash(sdkDir)
	}

	root := filepath.ToSlash(filepath.Join("templates", opts.Kind))
	walkErr := fs.WalkDir(templateFS, root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		// 输出文件名去掉 .tpl 后缀（.gitignore.tpl → .gitignore）。
		outName := strings.TrimSuffix(filepath.ToSlash(rel), ".tpl")
		outPath := filepath.Join(dir, filepath.FromSlash(outName))

		body, err := fs.ReadFile(templateFS, path)
		if err != nil {
			return err
		}
		tpl, err := template.New(rel).Parse(string(body))
		if err != nil {
			return fmt.Errorf("解析模板 %s：%w", rel, err)
		}
		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			return err
		}
		out, err := os.Create(outPath)
		if err != nil {
			return err
		}
		if err := tpl.Execute(out, data); err != nil {
			out.Close()
			return err
		}
		_ = out.Close()
		return nil
	})
	if walkErr != nil {
		return walkErr
	}

	// 本机联调：复制 SDK 的 go.sum，产物目录离线解析 testify / yaml 等依赖；
	// SDK 定位不到时跳过（作者自行 `go mod tidy`）。
	if sdkFound {
		if sum, err := os.ReadFile(filepath.Join(sdkDir, "go.sum")); err == nil {
			_ = os.WriteFile(filepath.Join(dir, "go.sum"), sum, 0o644)
		}
	}
	return nil
}

// Kinds 返回全部可用模板种类，供 --help / 校验使用。
func Kinds() []string { return []string{KindBasic, KindSandboxView} }
