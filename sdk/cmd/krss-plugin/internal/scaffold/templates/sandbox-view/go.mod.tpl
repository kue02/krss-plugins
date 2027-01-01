module {{.Module}}

go 1.25.5

require (
	github.com/kue02/krss/sdk v{{.SDKVersion}}
	github.com/stretchr/testify v1.12.1
)

require go.yaml.in/yaml/v3 v3.0.5 // indirect
{{if .SDKReplace}}
// 本机联调：SDK 尚未发到 Go 代理，replace 指向本机 Krss 仓 sdk/ 目录。
// 独立发布插件前删除这两行注释与本 replace 行，再执行 `go mod tidy`。
replace github.com/kue02/krss/sdk => {{.SDKReplace}}
{{end}}
