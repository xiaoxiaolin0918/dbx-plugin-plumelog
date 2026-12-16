package main

import (
	"context"
	"fmt"
)

func mcpWriteAnnotations(destructive bool, idempotent bool) map[string]any {
	return map[string]any{
		"readOnlyHint":    false,
		"destructiveHint": destructive,
		"idempotentHint":  idempotent,
		"openWorldHint":   true,
	}
}

func mcpWriteToolDefinitions() []any {
	return []any{
		map[string]any{
			"name":        "save_alarm_rule",
			"description": "新建或更新 PlumeLog 告警规则。省略 id 创建新规则（必须提供 appName，ID 自动生成）；传入已有 id 时按提供字段合并更新（未提供字段保持原值；id 不存在会报错，不会新建）。需要非只读连接。hookServe：1 钉钉、2 企业微信、3 飞书；status：0 停用、1 启用；webhookUrl 必须是 http(s) 地址。",
			"annotations": mcpWriteAnnotations(false, false),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"connectionId": mcpConnectionProperty(),
					"id":           map[string]any{"type": "string", "description": "要更新的已有规则 ID；省略则创建新规则。"},
					"appName":      map[string]any{"type": "string", "description": "应用名（创建时必填）。"},
					"env":          map[string]any{"type": "string", "description": "环境名，例如 prod 或 test。"},
					"appCategory":  map[string]any{"type": "string", "description": "可选，应用分类。"},
					"className":    map[string]any{"type": "string", "description": "可选，类名过滤。"},
					"receiver":     map[string]any{"type": "string", "description": "通知接收人。"},
					"webhookUrl":   map[string]any{"type": "string", "description": "用于通知的 Webhook 地址（http 或 https）。"},
					"errorCount":   map[string]any{"type": "integer", "minimum": 0, "maximum": 1000000000, "description": "错误数阈值。"},
					"time":         map[string]any{"type": "integer", "minimum": 0, "maximum": 1000000000, "description": "PlumeLog 规则时间参数。"},
					"status":       map[string]any{"type": "integer", "minimum": 0, "maximum": 1, "description": "0 停用，1 启用。"},
					"hookServe":    map[string]any{"type": "integer", "minimum": 1, "maximum": 3, "description": "通知方式：1 钉钉，2 企业微信，3 飞书。"},
				},
			},
		},
		map[string]any{
			"name":        "set_alarm_rule_status",
			"description": "启用或停用已有 PlumeLog 告警规则。需要非只读连接。",
			"annotations": mcpWriteAnnotations(false, true),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"connectionId": mcpConnectionProperty(),
					"id":           map[string]any{"type": "string", "description": "告警规则 ID。"},
					"status":       map[string]any{"type": "integer", "minimum": 0, "maximum": 1, "description": "0 停用，1 启用。"},
				},
				"required": []any{"id", "status"},
			},
		},
		map[string]any{
			"name":        "delete_alarm_rule",
			"description": "删除 PlumeLog 告警规则。破坏性操作：需要非只读连接，并且需要完全访问权限或宿主中的用户显式确认。",
			"annotations": mcpWriteAnnotations(true, true),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"connectionId": mcpConnectionProperty(),
					"id":           map[string]any{"type": "string", "description": "要删除的告警规则 ID。"},
				},
				"required": []any{"id"},
			},
		},
		map[string]any{
			"name":        "add_extend_field",
			"description": "为 PlumeLog 应用添加或更新扩展字段（MDC 键）。需要非只读连接。",
			"annotations": mcpWriteAnnotations(false, true),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"connectionId": mcpConnectionProperty(),
					"appName":      map[string]any{"type": "string", "description": "应用名。"},
					"field":        map[string]any{"type": "string", "description": "扩展字段键。"},
					"fieldName":    map[string]any{"type": "string", "description": "可读的字段显示名称。"},
				},
				"required": []any{"appName", "field", "fieldName"},
			},
		},
		map[string]any{
			"name":        "delete_extend_field",
			"description": "删除 PlumeLog 应用的扩展字段（MDC 键）。破坏性操作：需要非只读连接，并且需要完全访问权限或宿主中的用户显式确认。",
			"annotations": mcpWriteAnnotations(true, true),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"connectionId": mcpConnectionProperty(),
					"appName":      map[string]any{"type": "string", "description": "应用名。"},
					"field":        map[string]any{"type": "string", "description": "要删除的扩展字段键。"},
				},
				"required": []any{"appName", "field"},
			},
		},
	}
}

func mcpSaveAlarmRule(ctx context.Context, client *plumeClient, args map[string]any) map[string]any {
	values := map[string]any{}
	copyMCPArgValues(args, values, "id", "appName", "env", "appCategory", "className", "receiver", "webhookUrl", "errorCount", "time", "status", "hookServe")
	result, err := client.alarmSave(ctx, values)
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	payload, ok := result.(map[string]any)
	if !ok {
		return mcpErrorResult("PlumeLog returned an unexpected alert rule save result")
	}
	outcome := "updated"
	if boolValue(payload["created"]) {
		outcome = "created"
	}
	return mcpTextResult(fmt.Sprintf("PlumeLog alert rule %s: id=%s\n", outcome, formatMCPValue(payload["id"])))
}

func mcpSetAlarmRuleStatus(ctx context.Context, client *plumeClient, args map[string]any) map[string]any {
	id, pluginError := requiredStringParam(args, "id", 256, "id")
	if pluginError != nil {
		return mcpErrorResult(pluginError.Message)
	}
	status, ok := int64Value(args["status"])
	if !ok || (status != 0 && status != 1) {
		return mcpErrorResult("status must be 0 (disabled) or 1 (enabled)")
	}
	if _, err := client.alarmSetStatus(ctx, map[string]any{"id": id, "status": status}); err != nil {
		return mcpErrorResult(err.Error())
	}
	label := "disabled"
	if status == 1 {
		label = "enabled"
	}
	return mcpTextResult(fmt.Sprintf("PlumeLog alert rule %s status: %s\n", id, label))
}

func mcpDeleteAlarmRule(ctx context.Context, client *plumeClient, args map[string]any) map[string]any {
	id, pluginError := requiredStringParam(args, "id", 256, "id")
	if pluginError != nil {
		return mcpErrorResult(pluginError.Message)
	}
	if _, err := client.alarmDelete(ctx, map[string]any{"id": id}); err != nil {
		return mcpErrorResult(err.Error())
	}
	return mcpTextResult(fmt.Sprintf("PlumeLog alert rule %s deleted.\n", id))
}

func mcpAddExtendField(ctx context.Context, client *plumeClient, args map[string]any) map[string]any {
	appName, pluginError := requiredStringParam(args, "appName", 256, "appName")
	if pluginError != nil {
		return mcpErrorResult(pluginError.Message)
	}
	field, pluginError := requiredStringParam(args, "field", 128, "field")
	if pluginError != nil {
		return mcpErrorResult(pluginError.Message)
	}
	fieldName, pluginError := requiredStringParam(args, "fieldName", 256, "fieldName")
	if pluginError != nil {
		return mcpErrorResult(pluginError.Message)
	}
	if _, err := client.extendAdd(ctx, map[string]any{"appName": appName, "field": field, "fieldName": fieldName}); err != nil {
		return mcpErrorResult(err.Error())
	}
	return mcpTextResult(fmt.Sprintf("PlumeLog extend field %s added to %s (display name: %s).\n", field, appName, fieldName))
}

func mcpDeleteExtendField(ctx context.Context, client *plumeClient, args map[string]any) map[string]any {
	appName, pluginError := requiredStringParam(args, "appName", 256, "appName")
	if pluginError != nil {
		return mcpErrorResult(pluginError.Message)
	}
	field, pluginError := requiredStringParam(args, "field", 128, "field")
	if pluginError != nil {
		return mcpErrorResult(pluginError.Message)
	}
	if _, err := client.extendDelete(ctx, map[string]any{"appName": appName, "field": field}); err != nil {
		return mcpErrorResult(err.Error())
	}
	return mcpTextResult(fmt.Sprintf("PlumeLog extend field %s deleted from %s.\n", field, appName))
}
