package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	dbxpluginsdk "github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk"
)

var mcpRangeWindows = map[string]time.Duration{
	"15m": 15 * time.Minute,
	"1h":  time.Hour,
	"3h":  3 * time.Hour,
	"6h":  6 * time.Hour,
	"24h": 24 * time.Hour,
	"7d":  7 * 24 * time.Hour,
	"30d": 30 * 24 * time.Hour,
}

var mcpStandardFields = map[string]struct{}{
	"dtTime": {}, "appName": {}, "env": {}, "logLevel": {}, "traceId": {},
	"className": {}, "serverName": {}, "content": {}, "seq": {},
}

func mcpToolsResult() map[string]any {
	tools := append(mcpToolDefinitions(), mcpWriteToolDefinitions()...)
	return map[string]any{"tools": tools}
}

func mcpAnnotations() map[string]any {
	return map[string]any{
		"readOnlyHint":    true,
		"destructiveHint": false,
		"idempotentHint":  true,
		"openWorldHint":   true,
	}
}

func mcpConnectionProperty() map[string]any {
	return map[string]any{
		"type":        "string",
		"description": "DBX PlumeLog 插件连接 ID。由宿主自动绑定并填写，调用时无需提供。",
	}
}

func mcpRangeProperty(defaultRange string, description string) map[string]any {
	return map[string]any{
		"type":        "string",
		"enum":        []any{"15m", "1h", "3h", "6h", "24h", "7d", "30d"},
		"default":     defaultRange,
		"description": description,
	}
}

func mcpToolDefinitions() []any {
	annotation := mcpAnnotations()
	return []any{
		map[string]any{
			"name":        "search_logs",
			"description": "查询 PlumeLog 运行日志。应用/环境/级别/Trace ID/类名/服务器/扩展字段条件转为 match_phrase；正文为 Elasticsearch query_string，默认使用 AND 组合。返回匹配日志的时间、应用/环境、级别、服务器、类名、Trace ID 和内容。时间范围使用 range（默认 1h）或 fromMs/toMs（Unix 毫秒时间戳）。",
			"annotations": annotation,
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"connectionId": mcpConnectionProperty(),
					"app":          map[string]any{"type": "string", "description": "应用名（多个以逗号分隔时按空格拼接匹配）。"},
					"env":          map[string]any{"type": "string", "description": "环境名，例如 prod 或 test。"},
					"level":        map[string]any{"type": "string", "enum": []any{"TRACE", "DEBUG", "INFO", "WARN", "ERROR", "FATAL"}, "description": "日志级别。"},
					"content":      map[string]any{"type": "string", "description": "日志正文全文查询，支持 Lucene 语法（AND/OR、field:value 等）；未加引号的词默认按 AND 组合。"},
					"traceId":      map[string]any{"type": "string", "description": "在运行日志中精确匹配 Trace ID。"},
					"className":    map[string]any{"type": "string", "description": "匹配 Java 类名（完整或部分短语）。"},
					"serverName":   map[string]any{"type": "string", "description": "匹配服务器 IP 或主机名。"},
					"excludeApp":   map[string]any{"type": "boolean", "description": "为 true 时排除以逗号分隔的应用名，而不是匹配它们。"},
					"extend": map[string]any{
						"type":        "array",
						"description": "可选的 MDC/扩展字段过滤条件，每个条件使用 match_phrase 匹配。",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"field": map[string]any{"type": "string", "description": "扩展字段键。"},
								"value": map[string]any{"type": "string", "description": "扩展字段值。"},
							},
							"required": []any{"field", "value"},
						},
					},
					"index":  map[string]any{"type": "string", "description": "可选，显式指定索引名或通配模式，将改用 /query 接口；默认按时间范围查询每日运行日志索引。"},
					"range":  mcpRangeProperty("1h", "相对当前时间的窗口；同时提供 fromMs/toMs 时以具体时间为准。"),
					"fromMs": map[string]any{"type": "integer", "description": "时间窗口开始时间（Unix 毫秒时间戳）。"},
					"toMs":   map[string]any{"type": "integer", "description": "时间窗口结束时间（Unix 毫秒时间戳，超过当前时间会被截断到当前时间）。"},
					"order":  map[string]any{"type": "string", "enum": []any{"desc", "asc"}, "default": "desc", "description": "按 dtTime 排序：desc 最新优先，asc 最早优先。"},
					"size":   map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "default": 20, "description": "最多返回的日志条数（1-100）。"},
					"offset": map[string]any{"type": "integer", "minimum": 0, "maximum": 9900, "default": 0, "description": "分页偏移量。"},
				},
			},
		},
		map[string]any{
			"name":        "get_trace",
			"description": "按 Trace ID 从 PlumeLog 链路索引加载分布式链路（clientQuery 且 trace=true），按 dtTime 和 seq 排序。返回每条链路事件的应用/环境、级别、服务器、类名、序号和内容；如果链路索引无数据，会提示改用运行日志搜索。",
			"annotations": annotation,
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"connectionId": mcpConnectionProperty(),
					"traceId":      map[string]any{"type": "string", "description": "要查询的 Trace ID。"},
					"app":          map[string]any{"type": "string", "description": "可选，应用名过滤。"},
					"range":        mcpRangeProperty("7d", "相对当前时间的窗口，链路查询默认 7 天；同时提供 fromMs/toMs 时以具体时间为准。"),
					"fromMs":       map[string]any{"type": "integer", "description": "时间窗口开始时间（Unix 毫秒时间戳）。"},
					"toMs":         map[string]any{"type": "integer", "description": "时间窗口结束时间（Unix 毫秒时间戳，超过当前时间会被截断到当前时间）。"},
					"size":         map[string]any{"type": "integer", "minimum": 1, "maximum": 200, "default": 100, "description": "最多返回的链路记录条数（1-200）。"},
				},
				"required": []any{"traceId"},
			},
		},
		map[string]any{
			"name":        "list_apps",
			"description": "列出 PlumeLog 应用及其环境。source=cache 读取服务端 AppNameCache；source=es 从 Elasticsearch 按 appNameWithEnv 聚合。",
			"annotations": annotation,
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"connectionId": mcpConnectionProperty(),
					"source":       map[string]any{"type": "string", "enum": []any{"cache", "es"}, "default": "cache", "description": "应用列表来源：cache 服务端缓存（默认）或 es Elasticsearch 聚合。"},
				},
			},
		},
		map[string]any{
			"name":        "list_extend_fields",
			"description": "列出指定 PlumeLog 应用配置的扩展字段（MDC 键）。这些字段可作为 search_logs 的 extend 过滤条件。",
			"annotations": annotation,
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"connectionId": mcpConnectionProperty(),
					"appName":      map[string]any{"type": "string", "description": "应用名。"},
				},
				"required": []any{"appName"},
			},
		},
		map[string]any{
			"name":        "list_alarm_rules",
			"description": "列出 PlumeLog 告警规则，包括规则 ID、应用、环境、类名、错误阈值、时间参数、启用状态和通知方式。",
			"annotations": annotation,
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"connectionId": mcpConnectionProperty(),
				},
			},
		},
		map[string]any{
			"name":        "search_alarm_messages",
			"description": "查询 plumelog_monitor_message_key 索引中的 PlumeLog 监控/告警消息。",
			"annotations": annotation,
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"connectionId": mcpConnectionProperty(),
					"range":        mcpRangeProperty("24h", "相对当前时间的窗口；同时提供 fromMs/toMs 时以具体时间为准。"),
					"fromMs":       map[string]any{"type": "integer", "description": "时间窗口开始时间（Unix 毫秒时间戳）。"},
					"toMs":         map[string]any{"type": "integer", "description": "时间窗口结束时间（Unix 毫秒时间戳，超过当前时间会被截断到当前时间）。"},
					"size":         map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "default": 20, "description": "最多返回的消息条数（1-100）。"},
					"offset":       map[string]any{"type": "integer", "minimum": 0, "maximum": 9900, "default": 0, "description": "分页偏移量。"},
				},
			},
		},
		map[string]any{
			"name":        "get_status",
			"description": "读取 PlumeLog 服务状态：运行模式（如 redis）、Redis 运行/链路队列深度、配置的服务地址、解析出的路径前缀和只读标记。",
			"annotations": annotation,
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"connectionId": mcpConnectionProperty(),
				},
			},
		},
		map[string]any{
			"name":        "get_index_info",
			"description": "调用 PlumeLog 的 getServerInfo 接口读取 Elasticsearch 索引信息，支持索引名或通配模式（如 plume_log_run_*、plume_log_trace_*）。",
			"annotations": annotation,
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"connectionId": mcpConnectionProperty(),
					"index":        map[string]any{"type": "string", "description": "索引名或通配模式。"},
				},
				"required": []any{"index"},
			},
		},
	}
}

func mcpTextResult(text string) map[string]any {
	return map[string]any{
		"content": []any{map[string]any{"type": "text", "text": text}},
		"isError": false,
	}
}

func mcpErrorResult(message string) map[string]any {
	return map[string]any{
		"content": []any{map[string]any{"type": "text", "text": message}},
		"isError": true,
	}
}

func (p *plugin) callMCPTool(values map[string]any) (any, *dbxpluginsdk.PluginError) {
	toolName := strings.TrimSpace(stringValue(values["tool"]))
	if toolName == "" {
		return mcpErrorResult("Missing tool name"), nil
	}
	arguments := map[string]any{}
	if rawArguments, exists := values["arguments"]; exists && rawArguments != nil {
		typed, ok := rawArguments.(map[string]any)
		if !ok {
			return mcpErrorResult("Tool arguments must be a JSON object"), nil
		}
		arguments = typed
	}
	client, err := p.resolveMCPClient(values, arguments)
	if err != nil {
		return mcpErrorResult(err.Error()), nil
	}
	ctx, cancel := requestContext(queryTimeout)
	defer cancel()
	switch toolName {
	case "search_logs":
		return mcpSearchLogs(ctx, client, arguments), nil
	case "get_trace":
		return mcpGetTrace(ctx, client, arguments), nil
	case "list_apps":
		return mcpListApps(ctx, client, arguments), nil
	case "list_extend_fields":
		return mcpListExtendFields(ctx, client, arguments), nil
	case "list_alarm_rules":
		return mcpListAlarmRules(ctx, client), nil
	case "search_alarm_messages":
		return mcpSearchAlarmMessages(ctx, client, arguments), nil
	case "get_status":
		return mcpGetStatus(ctx, client), nil
	case "get_index_info":
		return mcpGetIndexInfo(ctx, client, arguments), nil
	case "save_alarm_rule":
		return mcpSaveAlarmRule(ctx, client, arguments), nil
	case "set_alarm_rule_status":
		return mcpSetAlarmRuleStatus(ctx, client, arguments), nil
	case "delete_alarm_rule":
		return mcpDeleteAlarmRule(ctx, client, arguments), nil
	case "add_extend_field":
		return mcpAddExtendField(ctx, client, arguments), nil
	case "delete_extend_field":
		return mcpDeleteExtendField(ctx, client, arguments), nil
	default:
		return mcpErrorResult("Unknown PlumeLog tool: " + toolName), nil
	}
}

// resolveMCPClient binds a tool call to a PlumeLog connection. Built-in AI
// calls carry the open connection's lifecycle payload; external MCP calls may
// arrive without connection/connect having been invoked in this sidecar, so a
// transient client is built from the host-generated lifecycle connection.
func (p *plugin) resolveMCPClient(values map[string]any, arguments map[string]any) (*plumeClient, error) {
	if lifecycle, ok := values["lifecycle"].(map[string]any); ok {
		if connection, ok := lifecycle["connection"].(map[string]any); ok && len(connection) > 0 {
			connectionID := strings.TrimSpace(stringValue(connection["id"]))
			if connectionID != "" {
				if existing := p.connectedClient(connectionID); existing != nil && boolValue(connection["read_only"]) == existing.cfg.readOnly {
					return existing, nil
				}
				external, _ := connection["external_config"].(map[string]any)
				if strings.TrimSpace(stringValue(external["base_url"])) == "" {
					return nil, errors.New("PlumeLog lifecycle connection is missing external_config.base_url")
				}
				configuration, pluginError := parseConnectionConfig(map[string]any{"connection": connection})
				if pluginError != nil {
					return nil, fmt.Errorf("PlumeLog lifecycle connection is invalid: %s", pluginError.Message)
				}
				client, err := newPlumeClient(configuration)
				if err != nil {
					return nil, err
				}
				return client, nil
			}
		}
	}
	if connectionID := strings.TrimSpace(stringValue(arguments["connectionId"])); connectionID != "" {
		if existing := p.connectedClient(connectionID); existing != nil {
			return existing, nil
		}
		return nil, fmt.Errorf("PlumeLog connection %q is not open; open or attach it first", connectionID)
	}
	p.mutex.RLock()
	defer p.mutex.RUnlock()
	var only *plumeClient
	count := 0
	for _, client := range p.clients {
		only = client
		count++
	}
	if count == 1 {
		return only, nil
	}
	return nil, errors.New("No PlumeLog connection is bound to this tool call; open or attach a PlumeLog connection first")
}

func (p *plugin) connectedClient(connectionID string) *plumeClient {
	p.mutex.RLock()
	defer p.mutex.RUnlock()
	return p.clients[connectionID]
}

func mcpIntArg(args map[string]any, key string, fallback int, minimum int, maximum int) (int, error) {
	raw, exists := args[key]
	if !exists || raw == nil || raw == "" {
		return fallback, nil
	}
	value, ok := int64Value(raw)
	if !ok {
		return 0, fmt.Errorf("%s must be an integer", key)
	}
	if int(value) < minimum || int(value) > maximum {
		return 0, fmt.Errorf("%s must be between %d and %d", key, minimum, maximum)
	}
	return int(value), nil
}

func mcpTimeWindow(args map[string]any, defaultRange string) (int64, int64, error) {
	now := time.Now()
	to := now
	if raw, exists := args["toMs"]; exists && raw != nil {
		value, ok := int64Value(raw)
		if !ok || value <= 0 {
			return 0, 0, errors.New("toMs must be a positive unix millisecond timestamp")
		}
		to = time.UnixMilli(value)
	}
	if to.After(now) {
		to = now
	}
	var from time.Time
	if raw, exists := args["fromMs"]; exists && raw != nil {
		value, ok := int64Value(raw)
		if !ok || value <= 0 {
			return 0, 0, errors.New("fromMs must be a positive unix millisecond timestamp")
		}
		from = time.UnixMilli(value)
	} else {
		rangeText := defaultRange
		if raw, exists := args["range"]; exists && raw != nil {
			text, ok := raw.(string)
			if !ok {
				return 0, 0, errors.New("range must be one of 15m, 1h, 3h, 6h, 24h, 7d, 30d")
			}
			if trimmed := strings.ToLower(strings.TrimSpace(text)); trimmed != "" {
				rangeText = trimmed
			}
		}
		window, ok := mcpRangeWindows[rangeText]
		if !ok {
			return 0, 0, errors.New("range must be one of 15m, 1h, 3h, 6h, 24h, 7d, 30d")
		}
		from = to.Add(-window)
	}
	if !from.Before(to) {
		return 0, 0, errors.New("start time must be earlier than end time")
	}
	return from.UnixMilli(), to.UnixMilli(), nil
}

func copyMCPArgValues(args map[string]any, target map[string]any, keys ...string) {
	for _, key := range keys {
		if value, exists := args[key]; exists && value != nil {
			target[key] = value
		}
	}
}

func mcpSearchLogs(ctx context.Context, client *plumeClient, args map[string]any) map[string]any {
	fromMs, toMs, err := mcpTimeWindow(args, "1h")
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	size, err := mcpIntArg(args, "size", 20, 1, 100)
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	offset, err := mcpIntArg(args, "offset", 0, 0, 9900)
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	searchValues := map[string]any{
		"fromMs":    fromMs,
		"toMs":      toMs,
		"size":      size,
		"offset":    offset,
		"highlight": false,
		"order":     "desc",
	}
	copyMCPArgValues(args, searchValues, "app", "env", "level", "traceId", "className", "serverName", "content", "excludeApp", "index", "extend")
	if order := strings.TrimSpace(stringValue(args["order"])); order != "" {
		searchValues["order"] = order
	}
	result, err := client.search(ctx, searchValues)
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	payload, ok := result.(map[string]any)
	if !ok {
		return mcpErrorResult("PlumeLog returned an unexpected search result")
	}
	return mcpTextResult(formatMCPHits(payload, "PlumeLog logs", 1800, 100))
}

func mcpGetTrace(ctx context.Context, client *plumeClient, args map[string]any) map[string]any {
	traceID, pluginError := requiredStringParam(args, "traceId", 256, "traceId")
	if pluginError != nil {
		return mcpErrorResult(pluginError.Message)
	}
	fromMs, toMs, err := mcpTimeWindow(args, "7d")
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	size, err := mcpIntArg(args, "size", 100, 1, 200)
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	traceValues := map[string]any{
		"traceId":   traceID,
		"fromMs":    fromMs,
		"toMs":      toMs,
		"size":      size,
		"highlight": false,
	}
	if app := strings.TrimSpace(stringValue(args["app"])); app != "" {
		traceValues["app"] = app
	}
	result, err := client.trace(ctx, traceValues)
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	payload, ok := result.(map[string]any)
	if !ok {
		return mcpErrorResult("PlumeLog returned an unexpected trace result")
	}
	return mcpTextResult(formatMCPTrace(payload, 1800))
}

func mcpListApps(ctx context.Context, client *plumeClient, args map[string]any) map[string]any {
	source, pluginError := trimmedStringParam(args, "source", 16, "source")
	if pluginError != nil {
		return mcpErrorResult(pluginError.Message)
	}
	values := map[string]any{}
	if source != "" {
		values["source"] = source
	}
	result, err := client.apps(ctx, values)
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	payload, ok := result.(map[string]any)
	if !ok {
		return mcpErrorResult("PlumeLog returned an unexpected application list")
	}
	return mcpTextResult(formatMCPApps(payload))
}

func mcpListExtendFields(ctx context.Context, client *plumeClient, args map[string]any) map[string]any {
	appName, pluginError := requiredStringParam(args, "appName", 256, "appName")
	if pluginError != nil {
		return mcpErrorResult(pluginError.Message)
	}
	result, err := client.extendFields(ctx, map[string]any{"appName": appName})
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	payload, ok := result.(map[string]any)
	if !ok {
		return mcpErrorResult("PlumeLog returned an unexpected extend-field list")
	}
	return mcpTextResult(formatMCPExtendFields(payload))
}

func mcpListAlarmRules(ctx context.Context, client *plumeClient) map[string]any {
	result, err := client.alarms(ctx)
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	payload, ok := result.(map[string]any)
	if !ok {
		return mcpErrorResult("PlumeLog returned an unexpected alert rule list")
	}
	return mcpTextResult(formatMCPAlarms(payload))
}

func mcpSearchAlarmMessages(ctx context.Context, client *plumeClient, args map[string]any) map[string]any {
	fromMs, toMs, err := mcpTimeWindow(args, "24h")
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	size, err := mcpIntArg(args, "size", 20, 1, 100)
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	offset, err := mcpIntArg(args, "offset", 0, 0, 9900)
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	result, err := client.search(ctx, map[string]any{
		"index":     monitorMessageIndex,
		"fromMs":    fromMs,
		"toMs":      toMs,
		"size":      size,
		"offset":    offset,
		"highlight": false,
		"order":     "desc",
	})
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	payload, ok := result.(map[string]any)
	if !ok {
		return mcpErrorResult("PlumeLog returned an unexpected monitor-message result")
	}
	return mcpTextResult(formatMCPHits(payload, "PlumeLog monitor messages", 1800, 100))
}

func mcpGetStatus(ctx context.Context, client *plumeClient) map[string]any {
	result, err := client.status(ctx)
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	payload, ok := result.(map[string]any)
	if !ok {
		return mcpErrorResult("PlumeLog returned an unexpected status result")
	}
	return mcpTextResult(formatMCPStatus(payload))
}

func mcpGetIndexInfo(ctx context.Context, client *plumeClient, args map[string]any) map[string]any {
	index, pluginError := requiredStringParam(args, "index", 256, "index")
	if pluginError != nil {
		return mcpErrorResult(pluginError.Message)
	}
	result, err := client.indexInfo(ctx, map[string]any{"index": index})
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	payload, ok := result.(map[string]any)
	if !ok {
		return mcpErrorResult("PlumeLog returned an unexpected index-info result")
	}
	return mcpTextResult(formatMCPIndexInfo(payload))
}

func formatMCPMillis(ms int64) string {
	if ms <= 0 {
		return "—"
	}
	return time.UnixMilli(ms).Format("2006-01-02 15:04:05.000")
}

func formatMCPValue(value any) string {
	if value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return typed
	case json.Number:
		return typed.String()
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case float64:
		return fmt.Sprint(typed)
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return fmt.Sprint(typed)
		}
		return string(encoded)
	}
}

func mcpHitContent(hit map[string]any, source map[string]any) string {
	if content, ok := hit["content"].(string); ok && content != "" {
		return content
	}
	if content, ok := source["content"].(string); ok {
		return content
	}
	if value, exists := source["content"]; exists && value != nil {
		return formatMCPValue(value)
	}
	if highlight, ok := hit["highlight"].(string); ok {
		return highlight
	}
	return ""
}

func writeMCPHitEntry(builder *strings.Builder, index int, rawHit any, maxContentRunes int) {
	hit, ok := rawHit.(map[string]any)
	if !ok {
		return
	}
	source, _ := hit["source"].(map[string]any)
	if source == nil {
		source = map[string]any{}
	}
	dtTime, _ := int64Value(source["dtTime"])
	level := strings.TrimSpace(formatMCPValue(source["logLevel"]))
	if level == "" {
		level = "-"
	}
	app := strings.TrimSpace(formatMCPValue(source["appName"]))
	if app == "" {
		app = "-"
	}
	env := strings.TrimSpace(formatMCPValue(source["env"]))
	if env == "" {
		env = "-"
	}
	fmt.Fprintf(builder, "%d. %s [%s] %s/%s", index, formatMCPMillis(dtTime), level, app, env)
	if server := strings.TrimSpace(formatMCPValue(source["serverName"])); server != "" {
		fmt.Fprintf(builder, " server=%s", server)
	}
	if className := strings.TrimSpace(formatMCPValue(source["className"])); className != "" {
		fmt.Fprintf(builder, " class=%s", className)
	}
	if traceID := strings.TrimSpace(formatMCPValue(source["traceId"])); traceID != "" {
		fmt.Fprintf(builder, " traceId=%s", traceID)
	}
	if seq := strings.TrimSpace(formatMCPValue(source["seq"])); seq != "" {
		fmt.Fprintf(builder, " seq=%s", seq)
	}
	if hitIndex := strings.TrimSpace(stringValue(hit["index"])); hitIndex != "" {
		fmt.Fprintf(builder, " index=%s", hitIndex)
	}
	if hitID := strings.TrimSpace(stringValue(hit["id"])); hitID != "" {
		fmt.Fprintf(builder, " id=%s", hitID)
	}
	builder.WriteString("\n")

	content := mcpHitContent(hit, source)
	truncatedContent, contentTruncated := truncateTextRunes(content, maxContentRunes)
	if truncatedContent == "" {
		builder.WriteString("   content: (empty)\n")
	} else {
		indented := strings.ReplaceAll(truncatedContent, "\r\n", "\n")
		indented = strings.ReplaceAll(indented, "\n", "\n      ")
		fmt.Fprintf(builder, "   content: %s\n", indented)
	}
	if contentTruncated || boolValue(hit["truncated"]) {
		builder.WriteString("   (content truncated)\n")
	}

	extraKeys := make([]string, 0, len(source))
	for key, value := range source {
		if _, standard := mcpStandardFields[key]; standard || value == nil {
			continue
		}
		if text, ok := value.(string); ok && text == "" {
			continue
		}
		extraKeys = append(extraKeys, key)
	}
	if len(extraKeys) > 0 {
		sort.Strings(extraKeys)
		parts := make([]string, 0, len(extraKeys))
		for _, key := range extraKeys {
			if len(parts) >= 16 {
				parts = append(parts, "…")
				break
			}
			value := formatMCPValue(source[key])
			value, _ = truncateTextRunes(value, 200)
			parts = append(parts, key+"="+value)
		}
		fmt.Fprintf(builder, "   fields: %s\n", strings.Join(parts, ", "))
	}
}

func truncateTextRunes(value string, maxRunes int) (string, bool) {
	runes := []rune(value)
	if len(runes) <= maxRunes {
		return value, false
	}
	return string(runes[:maxRunes]) + "…", true
}

func formatMCPHits(payload map[string]any, title string, maxContentRunes int, maxHits int) string {
	var builder strings.Builder
	total, _ := int64Value(payload["total"])
	relation := stringValue(payload["relation"])
	relationSuffix := ""
	if relation == "gte" {
		relationSuffix = "+"
	}
	returned := intValueOr(payload["returned"], 0)
	tookMs := intValueOr(payload["tookMs"], 0)
	fromMs, _ := int64Value(payload["fromMs"])
	toMs, _ := int64Value(payload["toMs"])
	fmt.Fprintf(&builder, "%s: total=%d%s returned=%d took=%dms window=%s .. %s\n",
		title, total, relationSuffix, returned, tookMs, formatMCPMillis(fromMs), formatMCPMillis(toMs))
	if boolValue(payload["empty"]) {
		builder.WriteString("No matching daily index or no collected logs exist in this time window.\n")
		return builder.String()
	}
	if boolValue(payload["truncated"]) {
		builder.WriteString("Note: the host response was truncated because some entries or the result set are very large.\n")
	}
	hits, _ := payload["hits"].([]any)
	returnedCount := 0
	for index, hit := range hits {
		if returnedCount >= maxHits {
			break
		}
		if builder.Len() > 50000 {
			builder.WriteString("Result truncated after 50000 characters; narrow the filters or lower the size.\n")
			break
		}
		writeMCPHitEntry(&builder, index+1, hit, maxContentRunes)
		returnedCount++
	}
	if len(hits) == 0 && total == 0 {
		builder.WriteString("No matching log entries.\n")
	}
	return builder.String()
}

func formatMCPTrace(payload map[string]any, maxContentRunes int) string {
	var builder strings.Builder
	traceID := strings.TrimSpace(stringValue(payload["traceId"]))
	total, _ := int64Value(payload["total"])
	returned := intValueOr(payload["returned"], 0)
	tookMs := intValueOr(payload["tookMs"], 0)
	fromMs, _ := int64Value(payload["fromMs"])
	toMs, _ := int64Value(payload["toMs"])
	fmt.Fprintf(&builder, "PlumeLog trace %s: total=%d returned=%d took=%dms window=%s .. %s\n",
		traceID, total, returned, tookMs, formatMCPMillis(fromMs), formatMCPMillis(toMs))
	hits, _ := payload["hits"].([]any)
	if len(hits) == 0 {
		builder.WriteString("No trace entries were found in the trace indices for this window.\n")
		if hint := stringValue(payload["hint"]); hint == "trace_empty" {
			fmt.Fprintf(&builder, "Hint: some deployments only index trace events in run logs; try search_logs with traceId=%q.\n", traceID)
		}
		return builder.String()
	}
	if boolValue(payload["truncated"]) {
		builder.WriteString("Note: the host response was truncated because some entries or the result set are very large.\n")
	}
	for index, hit := range hits {
		if builder.Len() > 50000 {
			builder.WriteString("Result truncated after 50000 characters; lower the size or narrow the window.\n")
			break
		}
		writeMCPHitEntry(&builder, index+1, hit, maxContentRunes)
	}
	return builder.String()
}

func formatMCPApps(payload map[string]any) string {
	source := stringValue(payload["source"])
	apps, _ := payload["apps"].([]any)
	envOrder := map[string][]string{}
	appSeen := map[string]bool{}
	appOrder := make([]string, 0, len(apps))
	for _, raw := range apps {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		app := strings.TrimSpace(stringValue(entry["app"]))
		env := strings.TrimSpace(stringValue(entry["env"]))
		if app == "" {
			app = strings.TrimSpace(stringValue(entry["key"]))
		}
		if app == "" {
			continue
		}
		if !appSeen[app] {
			appSeen[app] = true
			appOrder = append(appOrder, app)
		}
		if env != "" {
			duplicate := false
			for _, existing := range envOrder[app] {
				if existing == env {
					duplicate = true
					break
				}
			}
			if !duplicate {
				envOrder[app] = append(envOrder[app], env)
			}
		}
	}
	var builder strings.Builder
	fmt.Fprintf(&builder, "PlumeLog applications (source=%s): %d entries across %d applications\n", source, len(apps), len(appOrder))
	if len(appOrder) == 0 {
		builder.WriteString("No applications found.\n")
		return builder.String()
	}
	for index, app := range appOrder {
		if index >= 200 {
			fmt.Fprintf(&builder, "… %d more applications omitted\n", len(appOrder)-index)
			break
		}
		envs := envOrder[app]
		if len(envs) == 0 {
			fmt.Fprintf(&builder, "- %s\n", app)
		} else {
			fmt.Fprintf(&builder, "- %s (envs: %s)\n", app, strings.Join(envs, ", "))
		}
	}
	return builder.String()
}

func formatMCPExtendFields(payload map[string]any) string {
	appName := stringValue(payload["appName"])
	fields, _ := payload["fields"].([]any)
	if boolValue(payload["redisMissing"]) {
		return fmt.Sprintf("PlumeLog extend fields for %s are unavailable: the server has no Redis client.\n", appName)
	}
	var builder strings.Builder
	fmt.Fprintf(&builder, "PlumeLog extend fields for %s: %d\n", appName, len(fields))
	if len(fields) == 0 {
		builder.WriteString("No extend fields are configured for this application.\n")
		return builder.String()
	}
	for _, raw := range fields {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		field := strings.TrimSpace(stringValue(entry["field"]))
		name := strings.TrimSpace(stringValue(entry["name"]))
		if name != "" && name != field {
			fmt.Fprintf(&builder, "- %s (%s)\n", field, name)
		} else {
			fmt.Fprintf(&builder, "- %s\n", field)
		}
	}
	return builder.String()
}

func mcpHookLabel(value any) string {
	number, _ := int64Value(value)
	switch number {
	case 1:
		return "dingtalk"
	case 2:
		return "wecom"
	case 3:
		return "feishu"
	default:
		if value == nil || fmt.Sprint(value) == "" {
			return "unknown"
		}
		return "type " + fmt.Sprint(value)
	}
}

func formatMCPAlarms(payload map[string]any) string {
	if boolValue(payload["redisMissing"]) {
		return "PlumeLog alert rules are unavailable: the server has no Redis client.\n"
	}
	rules, _ := payload["rules"].([]any)
	var builder strings.Builder
	fmt.Fprintf(&builder, "PlumeLog alert rules: %d\n", len(rules))
	if len(rules) == 0 {
		builder.WriteString("No alert rules are configured.\n")
		return builder.String()
	}
	for index, raw := range rules {
		if index >= 100 {
			fmt.Fprintf(&builder, "… %d more rules omitted\n", len(rules)-index)
			break
		}
		rule, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		status := "disabled"
		if statusValue := rule["status"]; statusValue == true || fmt.Sprint(statusValue) == "1" || fmt.Sprint(statusValue) == "true" {
			status = "enabled"
		}
		classLabel := strings.TrimSpace(formatMCPValue(rule["className"]))
		if classLabel == "" {
			classLabel = "-"
		}
		receiver := strings.TrimSpace(formatMCPValue(rule["receiver"]))
		if receiver == "" {
			receiver = "-"
		}
		fmt.Fprintf(&builder, "- id=%s app=%s env=%s class=%s errorCount=%s time=%s status=%s hook=%s receiver=%s\n",
			formatMCPValue(rule["id"]),
			formatMCPValue(rule["appName"]),
			formatMCPValue(rule["env"]),
			classLabel,
			formatMCPValue(rule["errorCount"]),
			formatMCPValue(rule["time"]),
			status,
			mcpHookLabel(rule["hookServe"]),
			receiver,
		)
	}
	return builder.String()
}

func formatMCPStatus(payload map[string]any) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "PlumeLog status:\n")
	fmt.Fprintf(&builder, "- runModel: %s\n", formatMCPValue(payload["runModel"]))
	if payload["queueAvailable"] == true {
		fmt.Fprintf(&builder, "- queue: runSize=%s traceSize=%s\n", formatMCPValue(payload["runSize"]), formatMCPValue(payload["traceSize"]))
	} else {
		builder.WriteString("- queue: unavailable\n")
	}
	fmt.Fprintf(&builder, "- serverUrl: %s\n", formatMCPValue(payload["baseUrl"]))
	fmt.Fprintf(&builder, "- pathPrefix: %s\n", formatMCPValue(payload["pathPrefix"]))
	fmt.Fprintf(&builder, "- readOnly: %t\n", boolValue(payload["readOnly"]))
	if warnings, ok := payload["warnings"].([]string); ok {
		for _, warning := range warnings {
			fmt.Fprintf(&builder, "- warning: %s\n", warning)
		}
	} else if rawWarnings, ok := payload["warnings"].([]any); ok {
		for _, warning := range rawWarnings {
			fmt.Fprintf(&builder, "- warning: %v\n", warning)
		}
	}
	return builder.String()
}

func formatMCPIndexInfo(payload map[string]any) string {
	if boolValue(payload["empty"]) {
		return "PlumeLog index info: the server returned an empty response for this index.\n"
	}
	var text string
	if stringValue(payload["format"]) == "json" {
		encoded, err := json.MarshalIndent(payload["data"], "", "  ")
		if err != nil {
			text = formatMCPValue(payload["data"])
		} else {
			text = string(encoded)
		}
	} else {
		text = stringValue(payload["text"])
	}
	text, truncated := truncateTextRunes(text, 20000)
	if truncated {
		text += "\n(index info truncated)"
	}
	return "PlumeLog index info:\n" + text + "\n"
}
