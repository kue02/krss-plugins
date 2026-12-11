module github.com/kue02/krss-plugins/plugins/wechatread

go 1.25.5

require (
	github.com/kue02/krss/sdk v0.1.0
	github.com/stretchr/testify v1.12.1
	golang.org/x/net v0.58.0
)

require go.yaml.in/yaml/v3 v3.0.5 // indirect

replace github.com/kue02/krss/sdk v0.1.0 => ../../sdk
