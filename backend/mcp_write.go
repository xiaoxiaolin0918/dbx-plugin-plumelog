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
			"description": "Create or update a PlumeLog alert rule. Omit id to create a new rule (appName required; the id is generated); pass an existing id to merge the supplied fields into that rule (omitted fields keep their current values). Requires a non-read-only connection. hookServe: 1 DingTalk, 2 WeCom, 3 Feishu; status 0 disabled, 1 enabled; webhookUrl must be an http(s) URL.",
			"annotations": mcpWriteAnnotations(false, false),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"connectionId": mcpConnectionProperty(),
					"id":           map[string]any{"type": "string", "description": "Existing rule id to update; omit to create a new rule."},
					"appName":      map[string]any{"type": "string", "description": "Application name (required when creating)."},
					"env":          map[string]any{"type": "string", "description": "Environment such as prod or test."},
					"appCategory":  map[string]any{"type": "string", "description": "Optional application category."},
					"className":    map[string]any{"type": "string", "description": "Optional class name filter."},
					"receiver":     map[string]any{"type": "string", "description": "Notification receiver."},
					"webhookUrl":   map[string]any{"type": "string", "description": "Webhook URL (http or https) used for notifications."},
					"errorCount":   map[string]any{"type": "integer", "minimum": 0, "description": "Error count threshold."},
					"time":         map[string]any{"type": "integer", "minimum": 0, "description": "Rule time window parameter used by PlumeLog."},
					"status":       map[string]any{"type": "integer", "minimum": 0, "maximum": 1, "description": "0 disabled, 1 enabled."},
					"hookServe":    map[string]any{"type": "integer", "minimum": 1, "maximum": 3, "description": "Notification type: 1 DingTalk, 2 WeCom, 3 Feishu."},
				},
			},
		},
		map[string]any{
			"name":        "set_alarm_rule_status",
			"description": "Enable or disable an existing PlumeLog alert rule. Requires a non-read-only connection.",
			"annotations": mcpWriteAnnotations(false, true),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"connectionId": mcpConnectionProperty(),
					"id":           map[string]any{"type": "string", "description": "Alert rule id."},
					"status":       map[string]any{"type": "integer", "minimum": 0, "maximum": 1, "description": "0 to disable, 1 to enable."},
				},
				"required": []any{"id", "status"},
			},
		},
		map[string]any{
			"name":        "delete_alarm_rule",
			"description": "Delete a PlumeLog alert rule. Destructive: requires a non-read-only connection and full access or explicit user approval from the host.",
			"annotations": mcpWriteAnnotations(true, true),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"connectionId": mcpConnectionProperty(),
					"id":           map[string]any{"type": "string", "description": "Alert rule id to delete."},
				},
				"required": []any{"id"},
			},
		},
		map[string]any{
			"name":        "add_extend_field",
			"description": "Add or update an extend field (MDC key) for a PlumeLog application. Requires a non-read-only connection.",
			"annotations": mcpWriteAnnotations(false, true),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"connectionId": mcpConnectionProperty(),
					"appName":      map[string]any{"type": "string", "description": "Application name."},
					"field":        map[string]any{"type": "string", "description": "Extend field key."},
					"fieldName":    map[string]any{"type": "string", "description": "Human-readable field name."},
				},
				"required": []any{"appName", "field", "fieldName"},
			},
		},
		map[string]any{
			"name":        "delete_extend_field",
			"description": "Delete an extend field (MDC key) from a PlumeLog application. Destructive: requires a non-read-only connection and full access or explicit user approval from the host.",
			"annotations": mcpWriteAnnotations(true, true),
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"connectionId": mcpConnectionProperty(),
					"appName":      map[string]any{"type": "string", "description": "Application name."},
					"field":        map[string]any{"type": "string", "description": "Extend field key to delete."},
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
