// Package githubstars 仓库支持平台确定性识别。
//
// 移植自参考项目 GithubStarsManager：P1 最新 release 资产文件名识别，
// P2 仓库 topics / description / 主语言弱信号；加权达到阈值才入选，按固定顺序输出。
package githubstars

import (
	"regexp"
	"strings"
)

// platformThreshold 信号总分达到该值才参与展示。
const platformThreshold = 4

// platformOrder 平台展示顺序（未知键排在最后）。
var platformOrder = []string{"macos", "windows", "linux", "ios", "android", "docker", "web", "cli"}

// osTokenPlatform 资产文件名 OS 语义词 → 平台。
var osTokenPlatform = map[string]string{
	// macOS（含历史写法 osx 与内核名 darwin）
	"macos": "macos", "mac": "macos", "osx": "macos", "darwin": "macos",
	"apple": "macos", "macosx": "macos", "osx64": "macos", "darwin64": "macos",
	// Windows（win32/win64 常见于 C++ 生态，mingw 是其工具链）
	"windows": "windows", "win": "windows", "win32": "windows", "win64": "windows",
	"mingw": "windows", "msvc": "windows",
	// Linux（发行版与 libc 变体）
	"linux": "linux", "ubuntu": "linux", "debian": "linux", "fedora": "linux",
	"redhat": "linux", "archlinux": "linux", "arch": "linux", "manjaro": "linux",
	"alpine": "linux", "musl": "linux", "raspberrypi": "linux", "raspbian": "linux",
	"nixos": "linux", "linux64": "linux", "linux32": "linux", "musllinux": "linux",
	"manylinux": "linux", "anylinux": "linux",
	// 移动端
	"android": "android", "ios": "ios", "ipados": "ios", "iphone": "ios",
	// 容器镜像
	"docker": "docker",
}

// platformExtension 决定性后缀 → 平台；使用时按后缀长度降序匹配。
var platformExtensions = []struct {
	suffix   string
	platform string
}{
	{".app.tar.gz", "macos"}, {".app.zip", "macos"}, {".dmg", "macos"}, {".pkg", "macos"},
	{".exe", "windows"}, {".msi", "windows"}, {".msix", "windows"}, {".appx", "windows"},
	{".appxbundle", "windows"}, {".appinstaller", "windows"}, {".msibundle", "windows"},
	{".appimage", "linux"}, {".flatpak", "linux"}, {".snap", "linux"}, {".deb", "linux"},
	{".rpm", "linux"}, {".pkg.tar.zst", "linux"}, {".pkg.tar.xz", "linux"},
	{".apk", "android"}, {".aab", "android"}, {".apks", "android"},
	{".ipa", "ios"},
}

// contentTypePlatform MIME 平台语义片段 → 平台。
var contentTypePlatform = []struct {
	fragment string
	platform string
}{
	{"android.package-archive", "android"},
	{"apple-diskimage", "macos"},
	{"x-msdownload", "windows"}, {"x-msi", "windows"}, {"x-ms-installer", "windows"},
	{"x-deb", "linux"}, {"redhat-package-manager", "linux"}, {"x-rpm", "linux"},
}

// topicPlatform topic（去分隔符后整词）→ 平台列表。
var topicPlatform = map[string][]string{
	"macos": {"macos"}, "mac": {"macos"}, "apple": {"macos"},
	"swift": {"macos", "ios"}, "swiftui": {"macos", "ios"},
	"ios": {"ios"}, "ipados": {"ios"}, "iphone": {"ios"}, "watchos": {"ios"}, "tvos": {"ios"},
	"android": {"android"},
	"windows": {"windows"}, "uwp": {"windows"}, "winui": {"windows"}, "dotnet": {"windows"},
	"linux": {"linux"}, "unix": {"linux"},
	"docker": {"docker"}, "container": {"docker"}, "containers": {"docker"}, "kubernetes": {"docker"},
	"web": {"web"}, "webapp": {"web"},
	"cli": {"cli"}, "terminal": {"cli"}, "tui": {"cli"},
	"crossplatform": {"macos", "windows", "linux"},
}

// languagePlatform 主语言 → 平台弱信号（仅作印证，单独到不了阈值）。
var languagePlatform = map[string][]string{
	"swift":       {"macos", "ios"},
	"objective-c": {"macos", "ios"},
	"kotlin":      {"android"},
	"dart":        {"android", "ios"},
	"c#":          {"windows"},
}

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// tokenize 把文件名 / 描述切成小写语义 token；分隔符为字母数字以外的任意字符。
func tokenize(s string) []string {
	parts := nonAlnum.Split(strings.ToLower(strings.TrimSpace(s)), -1)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// detectAssetPlatform 根据资产文件名（可选 content_type）推断平台；未命中返回空串。
// 分层：决定性扩展名 → 文件名 OS 语义段 → MIME 兜底；架构词不参与判定。
func detectAssetPlatform(fileName, contentType string) string {
	name := strings.ToLower(strings.TrimSpace(fileName))

	// 第 1 层：决定性扩展名（长后缀优先，避免 .pkg 吞掉 .pkg.tar.zst）
	for _, ext := range platformExtensions {
		if strings.HasSuffix(name, ext.suffix) {
			return ext.platform
		}
	}

	// 第 2 层：文件名 OS 语义段（裸二进制同样适用；多 OS 词取最靠前者）
	for _, tok := range tokenize(fileName) {
		if platform, ok := osTokenPlatform[tok]; ok {
			return platform
		}
	}

	// 第 3/4 层：MIME 兜底
	if contentType != "" {
		typ := strings.ToLower(contentType)
		for _, ct := range contentTypePlatform {
			if strings.Contains(typ, ct.fragment) {
				return ct.platform
			}
		}
	}

	return ""
}

// releaseAssetPlatforms 从最新 release 资产去重得到平台列表（同一 release 同平台只计一次）。
func releaseAssetPlatforms(assets []ghReleaseAsset) []string {
	seen := make(map[string]bool)
	out := make([]string, 0, len(assets))
	for _, a := range assets {
		if platform := detectAssetPlatform(a.Name, a.ContentType); platform != "" && !seen[platform] {
			seen[platform] = true
			out = append(out, platform)
		}
	}
	return out
}

// addSignals 给一批平台累加权重。
func addSignals(totals map[string]int, platforms []string, weight int) {
	for _, p := range platforms {
		totals[p] += weight
	}
}

// resolvePlatforms 汇总 P1（release 资产）+ P2（topics/description/语言）信号，
// 达到阈值的平台按固定顺序输出；无达标平台返回 nil。
func resolvePlatforms(topics []string, description, language string, releasePlatforms []string) []string {
	totals := make(map[string]int)

	// P1：release 资产，每个命中平台权重 10。
	addSignals(totals, releasePlatforms, 10)

	// P2-topics：整词查表，权重 4。
	for _, topic := range topics {
		key := nonAlnum.ReplaceAllString(strings.ToLower(strings.TrimSpace(topic)), "")
		if platforms, ok := topicPlatform[key]; ok {
			addSignals(totals, platforms, 4)
		}
	}

	// P2-description：复用 OS 词表整词命中，首个即止，权重 2。
	if desc := strings.TrimSpace(description); desc != "" {
		for _, tok := range tokenize(desc) {
			if platform, ok := osTokenPlatform[tok]; ok {
				totals[platform] += 2
				break
			}
		}
	}

	// P2-language：弱映射，权重 2。
	if lang := strings.ToLower(strings.TrimSpace(language)); lang != "" {
		if platforms, ok := languagePlatform[lang]; ok {
			addSignals(totals, platforms, 2)
		}
	}

	detected := make([]string, 0, len(totals))
	for platform, weight := range totals {
		if weight >= platformThreshold {
			detected = append(detected, platform)
		}
	}
	if len(detected) == 0 {
		return nil
	}

	rank := func(platform string) int {
		for i, p := range platformOrder {
			if p == platform {
				return i
			}
		}
		return len(platformOrder)
	}
	// 稳定排序：按顺序位，未知键保持原顺序在后。
	for i := 1; i < len(detected); i++ {
		for j := i; j > 0 && rank(detected[j]) < rank(detected[j-1]); j-- {
			detected[j], detected[j-1] = detected[j-1], detected[j]
		}
	}
	return detected
}
