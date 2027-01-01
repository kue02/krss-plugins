// Command krss-plugin 是 Krss 插件作者侧工具链：脚手架 init、静态校验 validate、测试包装 test。
//
// 用法：
//
//	go run ./cmd/krss-plugin init <dir> --id <id> --name <name> --kind basic|sandbox-view [--force]
//	go run ./cmd/krss-plugin validate <dir>
//	go run ./cmd/krss-plugin test <dir>
//
// 也可以先 `go build -o krss-plugin ./cmd/krss-plugin` 得到二进制后直接调用。
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/kue02/krss/sdk/cmd/krss-plugin/internal/runner"
	"github.com/kue02/krss/sdk/cmd/krss-plugin/internal/scaffold"
	"github.com/kue02/krss/sdk/cmd/krss-plugin/internal/validate"
)

func main() {
	if len(os.Args) < 2 {
		usage(os.Stderr)
		os.Exit(2)
	}
	switch os.Args[1] {
	case "init":
		os.Exit(cmdInit(os.Args[2:]))
	case "validate":
		os.Exit(cmdValidate(os.Args[2:]))
	case "test":
		os.Exit(cmdTest(os.Args[2:]))
	case "-h", "--help", "help":
		usage(os.Stdout)
	default:
		fmt.Fprintf(os.Stderr, "未知命令 %q\n", os.Args[1])
		usage(os.Stderr)
		os.Exit(2)
	}
}

func usage(out *os.File) {
	fmt.Fprintln(out, "krss-plugin —— Krss 插件作者工具链")
	fmt.Fprintln(out)
	fmt.Fprintln(out, "命令：")
	fmt.Fprintln(out, "  init <dir>     脚手架生成插件骨架（manifest + 入口 + 契约自检测试）")
	fmt.Fprintln(out, "  validate <dir> 静态校验 plugin.json（id/版本/权限词/事件/图标/贡献/视图/areas）")
	fmt.Fprintln(out, "  test <dir>    在插件目录执行 go test ./...（契约自检 + 动作断言）")
	fmt.Fprintln(out)
	fmt.Fprintln(out, "init 选项：")
	fmt.Fprintln(out, "  --id <id>            插件 id（字母数字与 . _ -，字母数字开头）")
	fmt.Fprintln(out, "  --name <name>        插件显示名")
	fmt.Fprintln(out, "  --description <文本> 一句话简介（可省略）")
	fmt.Fprintln(out, "  --version <semver>   插件版本，默认 0.0.1")
	fmt.Fprintln(out, "  --kind <种类>        basic 或 sandbox-view（默认 basic）")
	fmt.Fprintln(out, "  --force              目标目录非空时覆盖生成")
}

func cmdInit(args []string) int {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	id := fs.String("id", "", "插件 id")
	name := fs.String("name", "", "插件显示名")
	description := fs.String("description", "", "一句话简介")
	version := fs.String("version", "0.0.1", "插件版本（SemVer）")
	kind := fs.String("kind", scaffold.KindBasic, "模板种类：basic / sandbox-view")
	force := fs.Bool("force", false, "目标目录非空时覆盖")

	// Go flag 在第一个非 flag 参数后停止解析，这里把位置参数挑出来再交给 flag。
	valueFlags := map[string]bool{
		"--id": true, "--name": true, "--description": true,
		"--version": true, "--kind": true,
	}
	positional, rest := splitPositional(args, valueFlags)
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	if len(positional) != 1 {
		fmt.Fprintln(os.Stderr, "用法：krss-plugin init <dir> [选项]")
		return 2
	}
	dir := positional[0]
	opts := scaffold.Options{
		ID:          *id,
		Name:        *name,
		Description: *description,
		Version:     *version,
		Kind:        *kind,
		Force:       *force,
	}
	if err := scaffold.Generate(dir, opts); err != nil {
		fmt.Fprintf(os.Stderr, "init 失败：%v\n", err)
		return 1
	}
	fmt.Printf("已生成插件骨架：%s（kind=%s）\n", dir, *kind)
	fmt.Println("下一步：在该目录执行 `krss-plugin validate .` 与 `krss-plugin test .`。")
	return 0
}

// splitPositional 把不以 - 开头的参数挑出来（位置参数），其余交给 flag 解析。
// valueFlags 列出需要消费下一个参数作为值的 flag（bool flag 不在其中）。
func splitPositional(args []string, valueFlags map[string]bool) (positional, rest []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") || a == "-" {
			positional = append(positional, a)
			continue
		}
		rest = append(rest, a)
		if valueFlags[a] && i+1 < len(args) {
			i++
			rest = append(rest, args[i])
		}
	}
	return positional, rest
}

func cmdValidate(args []string) int {
	fs := flag.NewFlagSet("validate", flag.ExitOnError)
	positional, rest := splitPositional(args, nil)
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	if len(positional) != 1 {
		fmt.Fprintln(os.Stderr, "用法：krss-plugin validate <dir>")
		return 2
	}
	dir := positional[0]
	report, err := validate.Validate(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "validate 失败：%v\n", err)
		return 1
	}
	if report.File != "" {
		fmt.Println("清单：" + report.File)
	}
	for _, w := range report.Warnings {
		fmt.Printf("  WARN  %s: %s\n", w.Field, w.Reason)
	}
	for _, e := range report.Errors {
		fmt.Printf("  ERROR %s: %s\n", e.Field, e.Reason)
	}
	if !report.OK() {
		fmt.Printf("校验未通过：%d 个错误，%d 个警告\n", len(report.Errors), len(report.Warnings))
		return 1
	}
	fmt.Printf("校验通过：%d 个错误，%d 个警告\n", len(report.Errors), len(report.Warnings))
	return 0
}

func cmdTest(args []string) int {
	fs := flag.NewFlagSet("test", flag.ExitOnError)
	positional, rest := splitPositional(args, nil)
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	if len(positional) != 1 {
		fmt.Fprintln(os.Stderr, "用法：krss-plugin test <dir>")
		return 2
	}
	code, err := runner.Test(positional[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "test 失败：%v\n", err)
		return 1
	}
	return code
}
