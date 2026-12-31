module github.com/kue02/krss-plugins/plugins/xfavorites

go 1.25.5

// SDK 0.2.0 尚未发布 tag，使用仓库内置 sdk/ 源副本（与宿主同批合并）。
replace github.com/kue02/krss/sdk => ../../sdk

require (
	github.com/kue02/krss/sdk v0.0.0-00010101000000-000000000000
	github.com/stretchr/testify v1.12.1
)

require go.yaml.in/yaml/v3 v3.0.5 // indirect
