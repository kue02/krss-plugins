package plugin

import (
	"context"
	"encoding/json"
)

// MCP 出站工具扩展点契约（mcp.tool）。
//
// 宿主 MCP 出站内置工具（列出订阅 / 条目 / 标记已读等）在 mcp_outbound_tools.go 硬编码；
// 本契约让插件也能往 tools/list 合并自己的工具，并在 tools/call 被路由到插件。
// 工具名在宿主侧加前缀 `<pluginId>.<toolId>` 防冲突；插件不需要（也不应该）自己拼前缀。
//
// 授权：PermissionMCPTool（mcp.tool）。停用 / 卸载插件 ⇒ 其工具从 tools/list 消失。

// MCPToolDescriptor 一个插件工具的描述（对齐 MCP tools/list 里的 tool 描述）。
type MCPToolDescriptor struct {
	// ID 插件内工具标识；宿主侧最终名 = `<pluginId>.<id>`。
	ID string `json:"id"`
	// Label 工具展示名（对齐 MCP tool.name 可读名）。
	Label string `json:"label"`
	// Description 工具用途说明（对齐 MCP tool.description）。
	Description string `json:"description,omitempty"`
	// InputSchema JSON Schema（object）；空 = 无参数。形状由插件自定，宿主不解释。
	InputSchema json.RawMessage `json:"inputSchema,omitempty"`
}

// MCPToolResult 一次工具调用结果（对齐 MCP CallToolResult）。
type MCPToolResult struct {
	// Content 结构化内容项（MCP 内容块数组；形状由插件与调用方约定）。
	Content []any `json:"content,omitempty"`
	// Error 可选错误说明（正常通过 error 返回；这里保留给结构化失败信息）。
	Error string `json:"error,omitempty"`
}

// MCPToolProvider MCP 工具可选扩展点。内置轨直接实现；外部轨由宿主经能力派发桥接。
type MCPToolProvider interface {
	// MCPTools 本插件声明的工具。
	MCPTools() []MCPToolDescriptor
	// CallMCPTool 执行一个工具；args 为调用方传入的命名参数（无参时为空 map）。
	CallMCPTool(ctx context.Context, toolID string, args map[string]any) (MCPToolResult, error)
}

// MCPToolEntry 一个已登记的工具（带归属插件）。
type MCPToolEntry struct {
	PluginID string
	Desc     MCPToolDescriptor
}
