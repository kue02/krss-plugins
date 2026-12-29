module github.com/kue02/krss-plugins/plugins/wechatread

go 1.25.5

require (
	github.com/kue02/krss/sdk v0.1.7
	github.com/stretchr/testify v1.12.1
	golang.org/x/net v0.58.0
)

require go.yaml.in/yaml/v3 v3.0.5 // indirect

// SDK v0.1.7 尚未发布 tag，使用仓库内置 sdk/ 源副本（与宿主同批合并）。
replace github.com/kue02/krss/sdk => ../../sdk
