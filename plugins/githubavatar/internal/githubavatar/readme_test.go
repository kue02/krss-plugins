package githubavatar

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFindProjectLogo(t *testing.T) {
	cases := []struct {
		name string
		md   string
		want string
	}{
		{
			name: "markdown 相对路径 logo",
			md:   "![Uptime Kuma](./public/icon.svg)\n",
			want: "https://raw.githubusercontent.com/o/r/main/public/icon.svg",
		},
		{
			name: "HTML picture 内 img logo",
			md:   `<picture><source media="(prefers-color-scheme: dark)" srcSet="x"><img src="https://assets.vercel.com/logo.svg" alt="Next.js Logo"></picture>`,
			want: "https://assets.vercel.com/logo.svg",
		},
		{
			name: "跳过徽章后命中首个 logo 图片",
			md:   "[![CI](https://img.shields.io/badge/ci-passing.svg)](x)\n![Project Logo](docs/brand/logo.png)\n",
			want: "https://raw.githubusercontent.com/o/r/main/docs/brand/logo.png",
		},
		{
			name: "GitHub blob 链接转 raw",
			md:   "![Logo](https://github.com/o/r/blob/dev/assets/logo.svg?raw=true)",
			want: "https://raw.githubusercontent.com/o/r/dev/assets/logo.svg?raw=true",
		},
		{
			name: "只有截图和徽章则放弃",
			md:   "![Build Status](https://github.com/o/r/actions/workflows/ci.yml/badge.svg)\n![Screenshot](docs/screenshot.png)\n",
			want: "",
		},
		{
			name: "引用式 logo 图片",
			md:   "![Project logo][lg]\n\n[lg]: ./static/logo.svg\n",
			want: "https://raw.githubusercontent.com/o/r/main/static/logo.svg",
		},
		{
			name: "排除赞助者头像与致谢 Logo",
			md:   "<img src=\"https:&#x2F;&#x2F;github.com&#x2F;alice.png\" width=\"60\" alt=\"User avatar: Alice\">\n<img src=\"https://sponsor.example/assets/thanks/acme-logo.svg\" alt=\"Acme logo\">\n![Project logo](assets/logo.png)\n",
			want: "https://raw.githubusercontent.com/o/r/main/assets/logo.png",
		},
		{
			name: "多张带 logo 同分取靠前（深色变体）",
			md:   "![logo dark](docs/logo-dark.png)\n![logo](docs/logo.svg)\n",
			want: "https://raw.githubusercontent.com/o/r/main/docs/logo-dark.png",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, findProjectLogo(tc.md, "o", "r", "main"))
		})
	}
}
