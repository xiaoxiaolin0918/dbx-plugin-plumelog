package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
)

func mcpTextFromResult(t *testing.T, result any) string {
	t.Helper()
	payload, ok := result.(map[string]any)
	if !ok {
		t.Fatalf("unexpected MCP result type: %T", result)
	}
	if payload["isError"] == true {
		t.Fatalf("MCP tool returned an error: %v", payload["content"])
	}
	items, _ := payload["content"].([]any)
	if len(items) == 0 {
		t.Fatal("MCP result has no content")
	}
	item, _ := items[0].(map[string]any)
	text, _ := item["text"].(string)
	return text
}

func TestMCPToolDefinitionsMatchManifest(t *testing.T) {
	root := filepath.Join("..", "manifest.json")
	raw, err := os.ReadFile(root)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var manifest struct {
		Contributions []struct {
			Type     string         `json:"type"`
			ID       string         `json:"id"`
			AITools  *bool          `json:"ai_tools"`
			External bool           `json:"external_tools"`
			Tools    map[string]any `json:"tools"`
			Toolsets []any          `json:"toolsets"`
		} `json:"contributions"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("parse manifest: %v", err)
	}
	var mcpContribution *struct {
		Type     string         `json:"type"`
		ID       string         `json:"id"`
		AITools  *bool          `json:"ai_tools"`
		External bool           `json:"external_tools"`
		Tools    map[string]any `json:"tools"`
		Toolsets []any          `json:"toolsets"`
	}
	for index := range manifest.Contributions {
		if manifest.Contributions[index].Type == "mcp" {
			mcpContribution = &manifest.Contributions[index]
			break
		}
	}
	if mcpContribution == nil {
		t.Fatal("manifest has no mcp contribution")
	}
	if !mcpContribution.External {
		t.Fatal("mcp contribution must declare external_tools: true")
	}
	if mcpContribution.AITools != nil && !*mcpContribution.AITools {
		t.Fatal("mcp contribution must keep built-in AI tools enabled")
	}

	expectedAccess := map[string]string{
		"search_logs":           "read",
		"get_trace":             "read",
		"list_apps":             "read",
		"list_extend_fields":    "read",
		"list_alarm_rules":      "read",
		"search_alarm_messages": "read",
		"get_status":            "read",
		"get_index_info":        "read",
		"save_alarm_rule":       "write",
		"set_alarm_rule_status": "write",
		"delete_alarm_rule":     "full",
		"add_extend_field":      "write",
		"delete_extend_field":   "full",
	}
	defined := append(mcpToolDefinitions(), mcpWriteToolDefinitions()...)
	definedNames := map[string]bool{}
	for _, rawTool := range defined {
		tool := rawTool.(map[string]any)
		name, _ := tool["name"].(string)
		if name == "" {
			t.Fatal("tool definition missing name")
		}
		definedNames[name] = true
		annotations, _ := tool["annotations"].(map[string]any)
		access := expectedAccess[name]
		if access == "read" && annotations["readOnlyHint"] != true {
			t.Fatalf("read tool %s must be readOnlyHint=true", name)
		}
		if access != "read" && annotations["readOnlyHint"] != false {
			t.Fatalf("write tool %s must be readOnlyHint=false", name)
		}
		if access == "full" && annotations["destructiveHint"] != true {
			t.Fatalf("destructive tool %s must set destructiveHint=true", name)
		}
		schema, _ := tool["inputSchema"].(map[string]any)
		properties, _ := schema["properties"].(map[string]any)
		if _, ok := properties["connectionId"]; !ok {
			t.Fatalf("tool %s must declare connectionId so the host binds the connection", name)
		}
	}
	if len(definedNames) != len(mcpContribution.Tools) {
		t.Fatalf("manifest declares %d tools but sidecar defines %d", len(mcpContribution.Tools), len(definedNames))
	}
	if len(expectedAccess) != len(definedNames) {
		t.Fatalf("expected %d tools, sidecar defines %d", len(expectedAccess), len(definedNames))
	}
	for name := range mcpContribution.Tools {
		if !definedNames[name] {
			t.Fatalf("manifest declares tool %q that the sidecar does not define", name)
		}
		declaration := mcpContribution.Tools[name].(map[string]any)
		if declaration["access"] != expectedAccess[name] {
			t.Fatalf("tool %q access=%v want %s", name, declaration["access"], expectedAccess[name])
		}
	}
}

func TestMCPToolsListing(t *testing.T) {
	handler := &plugin{clients: map[string]*plumeClient{}}
	result, pluginError := invokeHandler(t, handler, "mcp/tools", map[string]any{})
	if pluginError != nil {
		t.Fatalf("mcp/tools error: %s", pluginError.Message)
	}
	payload := result.(map[string]any)
	tools := payload["tools"].([]any)
	if len(tools) != 13 {
		t.Fatalf("tool count=%d", len(tools))
	}
	expected := []string{
		"search_logs", "get_trace", "list_apps", "list_extend_fields",
		"list_alarm_rules", "search_alarm_messages", "get_status", "get_index_info",
		"save_alarm_rule", "set_alarm_rule_status", "delete_alarm_rule",
		"add_extend_field", "delete_extend_field",
	}
	seen := map[string]bool{}
	for _, raw := range tools {
		tool := raw.(map[string]any)
		name := tool["name"].(string)
		seen[name] = true
		if tool["description"] == "" {
			t.Fatalf("tool %s has no description", name)
		}
		schema := tool["inputSchema"].(map[string]any)
		if schema["type"] != "object" {
			t.Fatalf("tool %s schema type=%v", name, schema["type"])
		}
	}
	for _, name := range expected {
		if !seen[name] {
			t.Fatalf("missing tool %s", name)
		}
	}
}

func TestMCPCallUsesLifecycleConnection(t *testing.T) {
	fake := newFakePlumeServer(t)
	handler := &plugin{clients: map[string]*plumeClient{}}
	lifecycle := testLifecyclePayload(fake.server.URL, "admin", "secret", "auto")

	result, pluginError := invokeHandler(t, handler, "mcp/call", map[string]any{
		"tool":      "search_logs",
		"arguments": map[string]any{"app": "demo", "level": "ERROR", "size": json.Number("2"), "range": "1h"},
		"lifecycle": lifecycle,
	})
	if pluginError != nil {
		t.Fatalf("mcp/call error: %s", pluginError.Message)
	}
	text := mcpTextFromResult(t, result)
	if !strings.Contains(text, "PlumeLog logs: total=1 returned=1") {
		t.Fatalf("unexpected search output:\n%s", text)
	}
	if !strings.Contains(text, "timeout") || !strings.Contains(text, "demo/prod") {
		t.Fatalf("search output missing hit details:\n%s", text)
	}

	result, pluginError = invokeHandler(t, handler, "mcp/call", map[string]any{
		"tool":      "get_status",
		"arguments": map[string]any{},
		"lifecycle": lifecycle,
	})
	if pluginError != nil {
		t.Fatalf("status mcp/call error: %s", pluginError.Message)
	}
	statusText := mcpTextFromResult(t, result)
	if !strings.Contains(statusText, "- runModel: redis") || !strings.Contains(statusText, "runSize=5") {
		t.Fatalf("unexpected status output:\n%s", statusText)
	}
	if strings.Contains(statusText, "username") || strings.Contains(statusText, "admin") {
		t.Fatalf("MCP status output must not expose the login username:\n%s", statusText)
	}
}

func TestMCPCallReadOnlyTools(t *testing.T) {
	fake := newFakePlumeServer(t)
	handler := &plugin{clients: map[string]*plumeClient{}}
	lifecycle := testLifecyclePayload(fake.server.URL, "admin", "secret", "auto")
	call := func(tool string, arguments map[string]any) string {
		result, pluginError := invokeHandler(t, handler, "mcp/call", map[string]any{
			"tool": tool, "arguments": arguments, "lifecycle": lifecycle,
		})
		if pluginError != nil {
			t.Fatalf("%s mcp/call error: %s", tool, pluginError.Message)
		}
		return mcpTextFromResult(t, result)
	}

	traceText := call("get_trace", map[string]any{"traceId": "trace-1", "range": "7d"})
	if !strings.Contains(traceText, "PlumeLog trace trace-1: total=2 returned=2") || !strings.Contains(traceText, "seq=1") {
		t.Fatalf("unexpected trace output:\n%s", traceText)
	}

	appsText := call("list_apps", map[string]any{"source": "cache"})
	if !strings.Contains(appsText, "demo (envs: prod, uat)") || !strings.Contains(appsText, "plain") {
		t.Fatalf("unexpected apps output:\n%s", appsText)
	}

	extendText := call("list_extend_fields", map[string]any{"appName": "demo"})
	if !strings.Contains(extendText, "- userId (用户 ID)") || !strings.Contains(extendText, "- tenantId (租户)") {
		t.Fatalf("unexpected extend fields output:\n%s", extendText)
	}

	alarmsText := call("list_alarm_rules", map[string]any{})
	if !strings.Contains(alarmsText, "id=rule-1") || !strings.Contains(alarmsText, "hook=dingtalk") || !strings.Contains(alarmsText, "hook=wecom") {
		t.Fatalf("unexpected alarms output:\n%s", alarmsText)
	}
	if strings.Contains(alarmsText, "https://") {
		t.Fatal("alarm output must not expose webhook URLs")
	}

	monitorText := call("search_alarm_messages", map[string]any{"range": "24h"})
	if !strings.Contains(monitorText, "PlumeLog monitor messages: total=1") || !strings.Contains(monitorText, "alert fired") {
		t.Fatalf("unexpected monitor messages output:\n%s", monitorText)
	}

	indexText := call("get_index_info", map[string]any{"index": "plume_log_run_*"})
	if !strings.Contains(indexText, "plume_log_run_20261016") {
		t.Fatalf("unexpected index info output:\n%s", indexText)
	}
}

func TestMCPCallUsesOpenConnectionFallback(t *testing.T) {
	fake := newFakePlumeServer(t)
	handler := &plugin{clients: map[string]*plumeClient{}}
	payload := testLifecyclePayload(fake.server.URL, "admin", "secret", "auto")
	if _, pluginError := invokeHandler(t, handler, "connection/connect", payload); pluginError != nil {
		t.Fatalf("connect error: %s", pluginError.Message)
	}
	result, pluginError := invokeHandler(t, handler, "mcp/call", map[string]any{
		"tool":      "list_apps",
		"arguments": map[string]any{"connectionId": "conn-1"},
	})
	if pluginError != nil {
		t.Fatalf("mcp/call error: %s", pluginError.Message)
	}
	if text := mcpTextFromResult(t, result); !strings.Contains(text, "PlumeLog applications") {
		t.Fatalf("unexpected apps output:\n%s", text)
	}
}

func TestMCPCallErrorsReturnCallToolResult(t *testing.T) {
	handler := &plugin{clients: map[string]*plumeClient{}}
	result, pluginError := invokeHandler(t, handler, "mcp/call", map[string]any{
		"tool": "unknown_tool", "arguments": map[string]any{},
	})
	if pluginError != nil {
		t.Fatalf("unexpected rpc error: %s", pluginError.Message)
	}
	payload := result.(map[string]any)
	if payload["isError"] != true {
		t.Fatalf("expected isError=true: %v", payload)
	}

	result, _ = invokeHandler(t, handler, "mcp/call", map[string]any{
		"tool": "get_status", "arguments": map[string]any{},
	})
	payload = result.(map[string]any)
	if payload["isError"] != true {
		t.Fatalf("expected no-connection error: %v", payload)
	}
	items := payload["content"].([]any)
	text := items[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "No PlumeLog connection") {
		t.Fatalf("unexpected error text: %q", text)
	}

	result, _ = invokeHandler(t, handler, "mcp/call", map[string]any{
		"tool": "search_logs", "arguments": []any{},
	})
	payload = result.(map[string]any)
	if payload["isError"] != true {
		t.Fatalf("expected invalid arguments error: %v", payload)
	}
}

func mcpCallPayload(t *testing.T, handler *plugin, tool string, arguments map[string]any, lifecycle map[string]any) map[string]any {
	t.Helper()
	result, pluginError := invokeHandler(t, handler, "mcp/call", map[string]any{
		"tool": tool, "arguments": arguments, "lifecycle": lifecycle,
	})
	if pluginError != nil {
		t.Fatalf("%s mcp/call rpc error: %s", tool, pluginError.Message)
	}
	payload, ok := result.(map[string]any)
	if !ok {
		t.Fatalf("%s unexpected result type %T", tool, result)
	}
	return payload
}

func mcpResultText(t *testing.T, payload map[string]any) string {
	t.Helper()
	if payload["isError"] == true {
		t.Fatalf("unexpected MCP error result: %v", payload["content"])
	}
	items, _ := payload["content"].([]any)
	item, _ := items[0].(map[string]any)
	text, _ := item["text"].(string)
	return text
}

func decodeCapturedBody(t *testing.T, request capturedRequest) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal([]byte(request.Body), &body); err != nil {
		t.Fatalf("decode body %q: %v", request.Body, err)
	}
	return body
}

func TestMCPWriteTools(t *testing.T) {
	fake := newFakePlumeServer(t)
	handler := &plugin{clients: map[string]*plumeClient{}}
	lifecycle := testLifecyclePayload(fake.server.URL, "admin", "secret", "auto")

	// Create: id is generated and defaults are materialized.
	created := mcpCallPayload(t, handler, "save_alarm_rule", map[string]any{
		"appName":    "orders",
		"env":        "prod",
		"className":  "com.demo.OrderService",
		"receiver":   "ops",
		"webhookUrl": "https://example.invalid/hook",
		"errorCount": json.Number("3"),
		"time":       json.Number("5"),
		"status":     json.Number("1"),
		"hookServe":  json.Number("3"),
	}, lifecycle)
	createText := mcpResultText(t, created)
	if !strings.Contains(createText, "created") || !strings.Contains(createText, "id=") {
		t.Fatalf("unexpected create output: %q", createText)
	}
	saves := fake.requestsFor("/saveWarningRuleList")
	if len(saves) == 0 {
		t.Fatal("saveWarningRuleList was not called")
	}
	lastSave := saves[len(saves)-1]
	if lastSave.Query.Get("id") == "" {
		t.Fatal("generated rule id missing from save query")
	}
	createBody := decodeCapturedBody(t, lastSave)
	if createBody["appName"] != "orders" || createBody["env"] != "prod" || createBody["hookServe"] != float64(3) {
		t.Fatalf("unexpected created rule body: %v", createBody)
	}
	if createBody["errorCount"] != float64(3) || createBody["time"] != float64(5) || createBody["status"] != float64(1) {
		t.Fatalf("unexpected created rule numbers: %v", createBody)
	}
	if _, hasID := createBody["id"]; hasID {
		t.Fatal("saved rule body must not include id")
	}

	// Update existing rule-1: merge provided fields and preserve the rest.
	updated := mcpCallPayload(t, handler, "save_alarm_rule", map[string]any{
		"id": "rule-1", "errorCount": json.Number("7"),
	}, lifecycle)
	if text := mcpResultText(t, updated); !strings.Contains(text, "updated") || !strings.Contains(text, "id=rule-1") {
		t.Fatalf("unexpected update output: %q", text)
	}
	saves = fake.requestsFor("/saveWarningRuleList")
	lastSave = saves[len(saves)-1]
	if lastSave.Query.Get("id") != "rule-1" {
		t.Fatalf("update saved wrong id: %v", lastSave.Query)
	}
	updateBody := decodeCapturedBody(t, lastSave)
	if updateBody["appName"] != "demo" || updateBody["webhookUrl"] != "https://example.invalid/hook" || updateBody["errorCount"] != float64(7) {
		t.Fatalf("update did not merge existing fields: %v", updateBody)
	}

	// Saving an unknown id must not silently create a rule.
	missingRule := mcpCallPayload(t, handler, "save_alarm_rule", map[string]any{
		"id": "missing-rule", "appName": "orders",
	}, lifecycle)
	if missingRule["isError"] != true {
		t.Fatalf("expected missing rule error: %v", missingRule)
	}
	if text := missingRule["content"].([]any)[0].(map[string]any)["text"].(string); !strings.Contains(text, "Alert rule not found") {
		t.Fatalf("unexpected missing-rule error: %q", text)
	}
	largeCount := mcpCallPayload(t, handler, "save_alarm_rule", map[string]any{
		"appName": "orders", "errorCount": json.Number("1000000001"),
	}, lifecycle)
	if largeCount["isError"] != true {
		t.Fatalf("expected large errorCount rejection: %v", largeCount)
	}

	// Reject invalid webhook URL and missing appName on create.
	invalidWebhook := mcpCallPayload(t, handler, "save_alarm_rule", map[string]any{
		"appName": "orders", "webhookUrl": "ftp://example.invalid/hook",
	}, lifecycle)
	if invalidWebhook["isError"] != true {
		t.Fatalf("expected invalid webhook error: %v", invalidWebhook)
	}
	missingApp := mcpCallPayload(t, handler, "save_alarm_rule", map[string]any{"env": "prod"}, lifecycle)
	if missingApp["isError"] != true {
		t.Fatalf("expected missing appName error: %v", missingApp)
	}

	// Toggle status.
	toggled := mcpCallPayload(t, handler, "set_alarm_rule_status", map[string]any{
		"id": "rule-1", "status": json.Number("0"),
	}, lifecycle)
	if text := mcpResultText(t, toggled); !strings.Contains(text, "status: disabled") {
		t.Fatalf("unexpected status output: %q", text)
	}
	saves = fake.requestsFor("/saveWarningRuleList")
	lastSave = saves[len(saves)-1]
	statusBody := decodeCapturedBody(t, lastSave)
	if statusBody["status"] != float64(0) || statusBody["appName"] != "demo" {
		t.Fatalf("unexpected status save body: %v", statusBody)
	}

	// Delete rule.
	deleted := mcpCallPayload(t, handler, "delete_alarm_rule", map[string]any{"id": "rule-2"}, lifecycle)
	if text := mcpResultText(t, deleted); !strings.Contains(text, "deleted") {
		t.Fatalf("unexpected delete output: %q", text)
	}
	deletes := fake.requestsFor("/deleteWarningRule")
	if len(deletes) == 0 || deletes[len(deletes)-1].Query.Get("id") != "rule-2" {
		t.Fatalf("unexpected delete requests: %v", deletes)
	}

	// Extend fields add/delete.
	added := mcpCallPayload(t, handler, "add_extend_field", map[string]any{
		"appName": "demo", "field": "orderId", "fieldName": "订单号",
	}, lifecycle)
	if text := mcpResultText(t, added); !strings.Contains(text, "added") {
		t.Fatalf("unexpected add output: %q", text)
	}
	addRequests := fake.requestsFor("/addExtendfield")
	lastAdd := addRequests[len(addRequests)-1]
	if len(addRequests) == 0 || lastAdd.Query.Get("appName") != "demo" || lastAdd.Query.Get("field") != "orderId" || lastAdd.Query.Get("fieldName") != "订单号" {
		t.Fatalf("unexpected add requests: %v", addRequests)
	}
	removed := mcpCallPayload(t, handler, "delete_extend_field", map[string]any{
		"appName": "demo", "field": "orderId",
	}, lifecycle)
	if text := mcpResultText(t, removed); !strings.Contains(text, "deleted") {
		t.Fatalf("unexpected extend delete output: %q", text)
	}
	delRequests := fake.requestsFor("/delExtendfield")
	if len(delRequests) == 0 || delRequests[len(delRequests)-1].Query.Get("field") != "orderId" {
		t.Fatalf("unexpected del requests: %v", delRequests)
	}
}

func TestMCPWriteToolsRejectReadOnlyConnection(t *testing.T) {
	fake := newFakePlumeServer(t)
	handler := &plugin{clients: map[string]*plumeClient{}}
	lifecycle := testLifecyclePayload(fake.server.URL, "admin", "secret", "auto")
	lifecycle["connection"].(map[string]any)["read_only"] = true
	cases := []struct {
		tool string
		args map[string]any
	}{
		{"save_alarm_rule", map[string]any{"appName": "demo"}},
		{"set_alarm_rule_status", map[string]any{"id": "rule-1", "status": json.Number("0")}},
		{"delete_alarm_rule", map[string]any{"id": "rule-1"}},
		{"add_extend_field", map[string]any{"appName": "demo", "field": "x", "fieldName": "X"}},
		{"delete_extend_field", map[string]any{"appName": "demo", "field": "x"}},
	}
	for _, testCase := range cases {
		payload := mcpCallPayload(t, handler, testCase.tool, testCase.args, lifecycle)
		if payload["isError"] != true {
			t.Fatalf("%s on read-only connection must fail: %v", testCase.tool, payload)
		}
		items := payload["content"].([]any)
		text := items[0].(map[string]any)["text"].(string)
		if !strings.Contains(strings.ToLower(text), "read-only") {
			t.Fatalf("%s error should mention read-only: %q", testCase.tool, text)
		}
	}
}

func TestMCPExplicitUnknownConnectionDoesNotFallback(t *testing.T) {
	fake := newFakePlumeServer(t)
	handler := &plugin{clients: map[string]*plumeClient{}}
	payload := testLifecyclePayload(fake.server.URL, "admin", "secret", "auto")
	if _, pluginError := invokeHandler(t, handler, "connection/connect", payload); pluginError != nil {
		t.Fatalf("connect error: %s", pluginError.Message)
	}
	before := len(fake.requestsFor("/getRunModel"))
	result, pluginError := invokeHandler(t, handler, "mcp/call", map[string]any{
		"tool":      "get_status",
		"arguments": map[string]any{"connectionId": "conn-does-not-exist"},
	})
	if pluginError != nil {
		t.Fatalf("mcp/call rpc error: %s", pluginError.Message)
	}
	body := result.(map[string]any)
	if body["isError"] != true {
		t.Fatalf("expected error for unknown explicit connection: %v", body)
	}
	text := body["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "is not open") {
		t.Fatalf("unexpected error text: %q", text)
	}
	if after := len(fake.requestsFor("/getRunModel")); after != before {
		t.Fatalf("unknown explicit connection must not be redirected to the open connection (requests %d -> %d)", before, after)
	}
}

func TestMCPLifecycleMissingBaseURLRejected(t *testing.T) {
	fake := newFakePlumeServer(t)
	handler := &plugin{clients: map[string]*plumeClient{}}
	lifecycle := testLifecyclePayload(fake.server.URL, "admin", "secret", "auto")
	lifecycle["connection"].(map[string]any)["external_config"] = map[string]any{"path_prefix": "auto"}
	result, _ := invokeHandler(t, handler, "mcp/call", map[string]any{
		"tool":      "get_status",
		"arguments": map[string]any{},
		"lifecycle": lifecycle,
	})
	body := result.(map[string]any)
	if body["isError"] != true {
		t.Fatalf("expected missing base_url error: %v", body)
	}
	text := body["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "base_url") {
		t.Fatalf("unexpected error text: %q", text)
	}
}

func TestMCPTimeWindowExplicitTimesWinOverRange(t *testing.T) {
	fromMs := int64(1700000000000)
	toMs := int64(1700003600000)
	gotFrom, gotTo, err := mcpTimeWindow(map[string]any{
		"fromMs": fromMs,
		"toMs":   toMs,
		"range":  "7d",
	}, "1h")
	if err != nil {
		t.Fatal(err)
	}
	if gotFrom != fromMs || gotTo != toMs {
		t.Fatalf("explicit times should win: got %d..%d want %d..%d", gotFrom, gotTo, fromMs, toMs)
	}
	gotFrom, gotTo, err = mcpTimeWindow(map[string]any{"range": "24h"}, "1h")
	if err != nil {
		t.Fatal(err)
	}
	if gotTo-gotFrom != int64((24 * 60 * 60 * 1000)) {
		t.Fatalf("range 24h window = %d ms", gotTo-gotFrom)
	}
	if _, _, err := mcpTimeWindow(map[string]any{"range": "bad"}, "1h"); err == nil {
		t.Fatal("expected invalid range error")
	}
}

func collectDescriptions(value any, out *[]string) {
	switch typed := value.(type) {
	case map[string]any:
		if description, ok := typed["description"].(string); ok {
			*out = append(*out, description)
		}
		for _, child := range typed {
			collectDescriptions(child, out)
		}
	case []any:
		for _, child := range typed {
			collectDescriptions(child, out)
		}
	}
}

func hasHan(value string) bool {
	for _, r := range value {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func TestMCPDescriptionsAreChinese(t *testing.T) {
	for _, rawTool := range append(mcpToolDefinitions(), mcpWriteToolDefinitions()...) {
		tool := rawTool.(map[string]any)
		name := tool["name"].(string)
		var descriptions []string
		collectDescriptions(tool, &descriptions)
		if len(descriptions) == 0 {
			t.Fatalf("tool %s has no descriptions", name)
		}
		for _, description := range descriptions {
			if !hasHan(description) {
				t.Fatalf("tool %s has a non-Chinese description: %q", name, description)
			}
		}
	}

	raw, err := os.ReadFile(filepath.Join("..", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Contributions []map[string]any `json:"contributions"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, contribution := range manifest.Contributions {
		if contribution["type"] != "mcp" {
			continue
		}
		found = true
		var descriptions []string
		collectDescriptions(contribution, &descriptions)
		for _, description := range descriptions {
			if !hasHan(description) {
				t.Fatalf("manifest mcp description is not Chinese: %q", description)
			}
		}
	}
	if !found {
		t.Fatal("manifest has no mcp contribution")
	}
}

func TestMCPLifecycleReadOnlyOverridesOpenConnection(t *testing.T) {
	fake := newFakePlumeServer(t)
	handler := &plugin{clients: map[string]*plumeClient{}}
	normal := testLifecyclePayload(fake.server.URL, "admin", "secret", "auto")
	if _, pluginError := invokeHandler(t, handler, "connection/connect", normal); pluginError != nil {
		t.Fatalf("connect error: %s", pluginError.Message)
	}
	readOnly := testLifecyclePayload(fake.server.URL, "admin", "secret", "auto")
	readOnly["connection"].(map[string]any)["read_only"] = true
	payload := mcpCallPayload(t, handler, "delete_alarm_rule", map[string]any{"id": "rule-1"}, readOnly)
	if payload["isError"] != true {
		t.Fatalf("lifecycle read_only must override an open writable client: %v", payload)
	}
	text := payload["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(strings.ToLower(text), "read-only") {
		t.Fatalf("unexpected error text: %q", text)
	}
	if deletes := fake.requestsFor("/deleteWarningRule"); len(deletes) != 0 {
		t.Fatalf("read-only call must not reach upstream: %v", deletes)
	}
}
