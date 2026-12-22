package plugin

// 宿主代抓（K0 · F2）的线上形状：POST /api/plugins/<id>/net 的请求与响应。
//
// 为什么定义在 SDK 里：外部插件的 host 客户端（sdk.Host）和宿主的服务层用的是**同一份定义**
// （宿主 `service.PluginNetRequest` / `service.PluginNetResponse` 是这里的类型别名），
// 两边不会各写一份然后慢慢走样。

// NetRequest 插件发起的一次代抓请求。插件不碰网络：URL 由宿主按白名单、授权、限速代抓。
type NetRequest struct {
	URL     string            `json:"url"`
	Method  string            `json:"method"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
	// FeedID 发起请求的条目所属订阅（可选）。带上它就会按该订阅生效的代理出网
	// （订阅 → 文件夹父级链 → 全局，含「智能」档），与 RSS 抓取完全同一套解析。
	FeedID int64 `json:"feedId,omitempty"`
	// ResponseEncoding 响应体编码："" / "text" = 只回文本类；"base64" = 二进制响应，body 以 base64 回
	// （配合 ContentType / Size）。
	ResponseEncoding string `json:"responseEncoding,omitempty"`
}

// NetResponse 代抓结果：status + content-type + body（不回其它响应头，避免泄漏）。
type NetResponse struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	// Body 文本响应体（Encoding=text 时有值）。
	Body string `json:"body,omitempty"`
	// Encoding 实际用的响应体编码："text" | "base64"。
	Encoding string `json:"encoding"`
	// BodyBase64 二进制响应体（Encoding=base64 时有值）。
	BodyBase64 string `json:"bodyBase64,omitempty"`
	// ContentType 响应 content-type（原样）。
	ContentType string `json:"contentType"`
	// Size 回给插件的字节数。
	Size int64 `json:"size"`
	// Truncated 文本响应是否被大小上限截断。
	Truncated bool `json:"truncated,omitempty"`
}

// NetEncodingBase64 二进制响应的 ResponseEncoding 取值。
const NetEncodingBase64 = "base64"
