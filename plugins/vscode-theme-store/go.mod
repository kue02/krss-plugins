module github.com/kue02/krss-plugins/plugins/vscode-theme-store

go 1.25.5

require (
	github.com/kue02/krss/sdk v0.1.0
	github.com/stretchr/testify v1.12.1
)

require go.yaml.in/yaml/v3 v3.0.5 // indirect

replace github.com/kue02/krss/sdk v0.1.0 => ../../sdk
