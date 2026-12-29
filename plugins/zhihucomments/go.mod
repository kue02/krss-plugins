module github.com/kue02/krss-plugins/plugins/zhihucomments

go 1.25.5

require (
	github.com/kue02/krss/sdk v0.1.7
	github.com/skip2/go-qrcode v0.0.0-20200617195104-da1b6568686e
	github.com/stretchr/testify v1.12.1
)

require go.yaml.in/yaml/v3 v3.0.5 // indirect

// SDK v0.1.7 尚未发布 tag 时，使用仓库内置的 sdk/ 源副本（与宿主同批合并）。
replace github.com/kue02/krss/sdk => ../../sdk
