module github.com/kue02/krss-plugins/plugins/bilibilifavorites

go 1.25.5

require (
	github.com/kue02/krss/sdk v0.0.0-00010101000000-000000000000
	github.com/mmcdole/gofeed v1.5.0
	github.com/skip2/go-qrcode v0.0.0-20200617195104-da1b6568686e
	github.com/stretchr/testify v1.12.1
)

require (
	github.com/mmcdole/goxpp/v2 v2.0.0 // indirect
	go.yaml.in/yaml/v3 v3.0.5 // indirect
	golang.org/x/net v0.58.0 // indirect
	golang.org/x/text v0.41.0 // indirect
)

// SDK 0.2.0 尚未发布 tag，使用仓库内置 sdk/ 源副本（与宿主同批合并）。
replace github.com/kue02/krss/sdk => ../../sdk
