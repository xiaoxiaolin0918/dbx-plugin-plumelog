package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	dbxpluginsdk "github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk"
)

type capturedRequest struct {
	Method string
	Path   string
	Query  url.Values
	Body   string
}

type fakePlumeServer struct {
	server    *httptest.Server
	mutex     sync.Mutex
	requests  []capturedRequest
	emptyBody bool
	require   bool
}

func newFakePlumeServer(t *testing.T) *fakePlumeServer {
	t.Helper()
	fake := &fakePlumeServer{require: true}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(r.Body)
		fake.mutex.Lock()
		fake.requests = append(fake.requests, capturedRequest{
			Method: r.Method,
			Path:   r.URL.Path,
			Query:  r.URL.Query(),
			Body:   string(bodyBytes),
		})
		emptyBody := fake.emptyBody
		fake.mutex.Unlock()

		if r.URL.Path == "/login" {
			var credentials map[string]string
			_ = json.Unmarshal(bodyBytes, &credentials)
			if credentials["username"] != "admin" || credentials["password"] != "secret" {
				_, _ = io.WriteString(w, `{"code":402}`)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "JSESSIONID", Value: "ok", Path: "/"})
			_, _ = io.WriteString(w, `{"code":200}`)
			return
		}
		if fake.require {
			if cookie, err := r.Cookie("JSESSIONID"); err != nil || cookie.Value != "ok" {
				_, _ = io.WriteString(w, `{"code":401,"message":"not logged in"}`)
				return
			}
		}

		switch r.URL.Path {
		case "/getRunModel":
			_, _ = io.WriteString(w, `"redis"`)
		case "/getQueueCounts":
			_, _ = io.WriteString(w, `{"runSize":5,"traceSize":2}`)
		case "/clientQuery":
			if emptyBody {
				return
			}
			trace := r.URL.Query().Get("trace")
			if trace == "true" {
				_, _ = io.WriteString(w, `{"took":2,"hits":{"total":{"value":2,"relation":"eq"},"hits":[
					{"_id":"t1","_source":{"dtTime":1700000000000,"seq":1,"appName":"demo","logLevel":"INFO","content":"start","traceId":"trace-1"}},
					{"_id":"t2","_source":{"dtTime":1700000001000,"seq":2,"appName":"demo","logLevel":"ERROR","content":"fail","traceId":"trace-1"}}
				]}}`)
				return
			}
			_, _ = io.WriteString(w, `{"took":5,"hits":{"total":1,"hits":[
				{"_id":"h1","_source":{"dtTime":1700000000000,"appName":"demo","env":"prod","logLevel":"ERROR","className":"com.demo.Service","content":"timeout","traceId":"trace-1"}}
			]}}`)
		case "/query":
			index := r.URL.Query().Get("index")
			if index == monitorMessageIndex {
				_, _ = io.WriteString(w, `{"took":1,"hits":{"total":1,"hits":[{"_id":"m1","_source":{"dtTime":1700000000000,"content":"alert fired"}}]}}`)
				return
			}
			_, _ = io.WriteString(w, `{"took":1,"hits":{"total":0,"hits":[]}}`)
		case "/getAppNames":
			_, _ = io.WriteString(w, `"[\"demo-_-prod\",\"demo-_-uat\",\"plain\"]"`)
		case "/queryAppNames":
			_, _ = io.WriteString(w, `{"aggregations":{"dataCount":{"buckets":[
				{"key":"demo-_-prod","doc_count":10},
				{"key":"other-_-","doc_count":3}
			]}}}`)
		case "/getExtendfieldList":
			if r.URL.Query().Get("appName") == "noredis" {
				_, _ = io.WriteString(w, `null`)
				return
			}
			_, _ = io.WriteString(w, `{"userId":"用户 ID","tenantId":"租户"}`)
		case "/addExtendfield", "/delExtendfield", "/saveWarningRuleList", "/deleteWarningRule":
			if r.URL.Query().Get("appName") == "noredis" || r.URL.Query().Get("id") == "noredis" {
				_, _ = io.WriteString(w, `null`)
				return
			}
			_, _ = io.WriteString(w, `{"success":true}`)
		case "/getWarningRuleList":
			_, _ = io.WriteString(w, `[
				{"id":"rule-1","appName":"demo","env":"prod","className":"com.demo.Service","errorCount":5,"time":1,"status":1,"hookServe":1,"webhookUrl":"https://example.invalid/hook"},
				{"id":"rule-2","appName":"other","env":"uat","className":"","errorCount":2,"time":2,"status":0,"hookServe":2,"webhookUrl":""}
			]`)
		case "/getServerInfo":
			if r.URL.Query().Get("index") == "plain" {
				_, _ = io.WriteString(w, "index state docs.count\nplume_log_run_20261016 open 10\n")
				return
			}
			_, _ = io.WriteString(w, `[{"health":"green","index":"plume_log_run_20261016"}]`)
		default:
			http.NotFound(w, r)
		}
	})
	fake.server = httptest.NewServer(handler)
	t.Cleanup(fake.server.Close)
	return fake
}

func (f *fakePlumeServer) requestsFor(path string) []capturedRequest {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	var matches []capturedRequest
	for _, request := range f.requests {
		if request.Path == path {
			matches = append(matches, request)
		}
	}
	return matches
}

func newConnectedClient(t *testing.T, baseURL string) *plumeClient {
	t.Helper()
	values := testLifecyclePayload(baseURL, "admin", "secret", "auto")
	configuration, pluginError := parseConnectionConfig(values)
	if pluginError != nil {
		t.Fatalf("parse config: %v", pluginError.Message)
	}
	client, err := newPlumeClient(configuration)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.checkConnection(context.Background()); err != nil {
		t.Fatalf("connect: %v", err)
	}
	return client
}

func TestStatusOperation(t *testing.T) {
	fake := newFakePlumeServer(t)
	client := newConnectedClient(t, fake.server.URL)
	result, err := client.status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	status := result.(map[string]any)
	if status["runModel"] != "redis" {
		t.Fatalf("runModel=%v", status["runModel"])
	}
	if fmt.Sprint(status["runSize"]) != "5" || fmt.Sprint(status["traceSize"]) != "2" {
		t.Fatalf("queue sizes=%v/%v", status["runSize"], status["traceSize"])
	}
	if status["queueAvailable"] != true {
		t.Fatalf("queueAvailable=%v", status["queueAvailable"])
	}
	if status["pathPrefix"] != "/" {
		t.Fatalf("pathPrefix=%v", status["pathPrefix"])
	}
}

func TestSearchOperationAndQueryParams(t *testing.T) {
	fake := newFakePlumeServer(t)
	client := newConnectedClient(t, fake.server.URL)
	result, err := client.search(context.Background(), map[string]any{
		"app":     "demo",
		"level":   "ERROR",
		"content": "timeout",
		"fromMs":  json.Number("1700000000000"),
		"toMs":    json.Number("1700003600000"),
		"size":    json.Number("20"),
		"offset":  json.Number("40"),
	})
	if err != nil {
		t.Fatal(err)
	}
	payload := result.(map[string]any)
	if total, _ := int64Value(payload["total"]); total != 1 {
		t.Fatalf("total=%v", payload["total"])
	}
	if payload["from"] != 40 || payload["size"] != 20 {
		t.Fatalf("page metadata=%v", payload)
	}
	requests := fake.requestsFor("/clientQuery")
	if len(requests) != 1 {
		t.Fatalf("clientQuery calls=%d", len(requests))
	}
	query := requests[0].Query
	if query.Get("clientStartDate") != "1700000000000" || query.Get("clientEndDate") != "1700003600000" {
		t.Fatalf("clientQuery query=%v", query)
	}
	if query.Get("size") != "20" || query.Get("from") != "40" {
		t.Fatalf("paging query=%v", query)
	}
	if !strings.Contains(requests[0].Body, `"match_phrase":{"appName":{"query":"demo"}}`) {
		t.Fatalf("body=%s", requests[0].Body)
	}
}

func TestSearchOperationEmptyBody(t *testing.T) {
	fake := newFakePlumeServer(t)
	fake.emptyBody = true
	client := newConnectedClient(t, fake.server.URL)
	result, err := client.search(context.Background(), map[string]any{"app": "demo"})
	if err != nil {
		t.Fatal(err)
	}
	payload := result.(map[string]any)
	if payload["empty"] != true {
		t.Fatalf("expected empty result: %v", payload)
	}
	if len(payload["hits"].([]any)) != 0 {
		t.Fatalf("hits=%v", payload["hits"])
	}
}

func TestSearchIndexRoute(t *testing.T) {
	fake := newFakePlumeServer(t)
	client := newConnectedClient(t, fake.server.URL)
	result, err := client.search(context.Background(), map[string]any{
		"index":  monitorMessageIndex,
		"fromMs": json.Number("1700000000000"),
		"toMs":   json.Number("1700003600000"),
		"size":   json.Number("10"),
		"offset": json.Number("0"),
	})
	if err != nil {
		t.Fatal(err)
	}
	payload := result.(map[string]any)
	if total, _ := int64Value(payload["total"]); total != 1 {
		t.Fatalf("total=%v", payload["total"])
	}
	requests := fake.requestsFor("/query")
	if len(requests) != 1 || requests[0].Query.Get("index") != monitorMessageIndex {
		t.Fatalf("query requests=%v", requests)
	}
}

func TestTraceOperation(t *testing.T) {
	fake := newFakePlumeServer(t)
	client := newConnectedClient(t, fake.server.URL)
	result, err := client.trace(context.Background(), map[string]any{
		"traceId": "trace-1",
		"fromMs":  json.Number("1700000000000"),
		"toMs":    json.Number("1700003600000"),
	})
	if err != nil {
		t.Fatal(err)
	}
	payload := result.(map[string]any)
	if payload["traceId"] != "trace-1" {
		t.Fatalf("traceId=%v", payload["traceId"])
	}
	if total, _ := int64Value(payload["total"]); total != 2 {
		t.Fatalf("total=%v", payload["total"])
	}
	requests := fake.requestsFor("/clientQuery")
	if len(requests) != 1 {
		t.Fatalf("clientQuery calls=%d", len(requests))
	}
	if requests[0].Query.Get("trace") != "true" {
		t.Fatalf("trace query=%v", requests[0].Query)
	}
	if requests[0].Query.Get("size") != "500" {
		t.Fatalf("default trace size=%q", requests[0].Query.Get("size"))
	}
	if !strings.Contains(requests[0].Body, `"dtTime":{"gte":1700000000000,"lt":1700003600000}`) {
		t.Fatalf("trace range missing: %s", requests[0].Body)
	}
	if !strings.Contains(requests[0].Body, `"seq":"asc"`) {
		t.Fatalf("trace sort missing seq: %s", requests[0].Body)
	}
	if _, err := client.trace(context.Background(), map[string]any{}); err == nil || !strings.Contains(err.Error(), "traceId is required") {
		t.Fatalf("unexpected trace validation error: %v", err)
	}
}

func TestTraceEmptyHint(t *testing.T) {
	fake := newFakePlumeServer(t)
	fake.emptyBody = true
	client := newConnectedClient(t, fake.server.URL)
	result, err := client.trace(context.Background(), map[string]any{"traceId": "missing"})
	if err != nil {
		t.Fatal(err)
	}
	if result.(map[string]any)["hint"] != "trace_empty" {
		t.Fatalf("hint=%v", result.(map[string]any)["hint"])
	}
}

func TestAppsOperation(t *testing.T) {
	fake := newFakePlumeServer(t)
	client := newConnectedClient(t, fake.server.URL)
	result, err := client.apps(context.Background(), map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	payload := result.(map[string]any)
	if payload["count"] != 3 || payload["source"] != "cache" {
		t.Fatalf("apps payload=%v", payload)
	}
	apps := payload["apps"].([]any)
	first := apps[0].(map[string]any)
	if first["key"] != "demo-_-prod" || first["app"] != "demo" || first["env"] != "prod" {
		t.Fatalf("first app=%v", first)
	}

	result, err = client.apps(context.Background(), map[string]any{"source": "es"})
	if err != nil {
		t.Fatal(err)
	}
	payload = result.(map[string]any)
	if payload["count"] != 2 || payload["source"] != "es" {
		t.Fatalf("es apps payload=%v", payload)
	}
	first = payload["apps"].([]any)[0].(map[string]any)
	if first["key"] != "demo-_-prod" || fmt.Sprint(first["count"]) != "10" {
		t.Fatalf("es first app=%v", first)
	}
	if _, err := client.apps(context.Background(), map[string]any{"source": "bad"}); err == nil {
		t.Fatal("expected invalid source error")
	}
}

func TestExtendFieldsAndMutations(t *testing.T) {
	fake := newFakePlumeServer(t)
	client := newConnectedClient(t, fake.server.URL)
	result, err := client.extendFields(context.Background(), map[string]any{"appName": "demo"})
	if err != nil {
		t.Fatal(err)
	}
	payload := result.(map[string]any)
	if payload["count"] != 2 || payload["redisMissing"] != false {
		t.Fatalf("extend fields=%v", payload)
	}
	fields := payload["fields"].([]any)
	if fields[0].(map[string]any)["field"] != "tenantId" || fields[0].(map[string]any)["name"] != "租户" {
		t.Fatalf("sorted fields=%v", fields)
	}

	result, err = client.extendFields(context.Background(), map[string]any{"appName": "noredis"})
	if err != nil {
		t.Fatal(err)
	}
	if result.(map[string]any)["redisMissing"] != true {
		t.Fatalf("expected redisMissing: %v", result)
	}

	if _, err := client.extendAdd(context.Background(), map[string]any{
		"appName": "demo", "field": "tenantId", "fieldName": "租户",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.extendDelete(context.Background(), map[string]any{"appName": "demo", "field": "tenantId"}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.extendAdd(context.Background(), map[string]any{
		"appName": "demo", "field": "bad field", "fieldName": "bad",
	}); err == nil {
		t.Fatal("expected invalid field key error")
	}
	if _, err := client.extendDelete(context.Background(), map[string]any{"appName": "noredis", "field": "x"}); err == nil ||
		!strings.Contains(err.Error(), "no Redis client") {
		t.Fatalf("expected Redis missing error: %v", err)
	}
	addRequests := fake.requestsFor("/addExtendfield")
	if len(addRequests) != 1 || addRequests[0].Query.Get("fieldName") != "租户" {
		t.Fatalf("add requests=%v", addRequests)
	}
}

func TestAlarmsOperations(t *testing.T) {
	fake := newFakePlumeServer(t)
	client := newConnectedClient(t, fake.server.URL)
	result, err := client.alarms(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	payload := result.(map[string]any)
	if payload["count"] != 2 || payload["redisMissing"] != false {
		t.Fatalf("alarms=%v", payload)
	}
	rules := payload["rules"].([]any)
	if rules[0].(map[string]any)["id"] != "rule-1" {
		t.Fatalf("rules=%v", rules)
	}

	if _, err := client.alarmSetStatus(context.Background(), map[string]any{
		"id": "rule-1", "status": json.Number("0"),
	}); err != nil {
		t.Fatal(err)
	}
	saveRequests := fake.requestsFor("/saveWarningRuleList")
	if len(saveRequests) != 1 {
		t.Fatalf("save requests=%d", len(saveRequests))
	}
	if saveRequests[0].Query.Get("id") != "rule-1" {
		t.Fatalf("save query=%v", saveRequests[0].Query)
	}
	var saved map[string]any
	if err := json.Unmarshal([]byte(saveRequests[0].Body), &saved); err != nil {
		t.Fatal(err)
	}
	if _, hasID := saved["id"]; hasID {
		t.Fatal("saved rule body must not include id")
	}
	if saved["status"] != float64(0) {
		t.Fatalf("saved status=%v", saved["status"])
	}
	if saved["appName"] != "demo" || saved["webhookUrl"] != "https://example.invalid/hook" {
		t.Fatalf("saved rule lost fields: %v", saved)
	}

	if _, err := client.alarmSetStatus(context.Background(), map[string]any{
		"id": "missing", "status": json.Number("1"),
	}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not found error: %v", err)
	}
	if _, err := client.alarmSetStatus(context.Background(), map[string]any{
		"id": "rule-1", "status": json.Number("2"),
	}); err == nil {
		t.Fatal("expected invalid status error")
	}
	if _, err := client.alarmDelete(context.Background(), map[string]any{"id": "rule-2"}); err != nil {
		t.Fatal(err)
	}
	deleteRequests := fake.requestsFor("/deleteWarningRule")
	if len(deleteRequests) != 1 || deleteRequests[0].Query.Get("id") != "rule-2" {
		t.Fatalf("delete requests=%v", deleteRequests)
	}
}

func TestIndexInfoOperation(t *testing.T) {
	fake := newFakePlumeServer(t)
	client := newConnectedClient(t, fake.server.URL)
	result, err := client.indexInfo(context.Background(), map[string]any{"index": "plume_log_run_*"})
	if err != nil {
		t.Fatal(err)
	}
	payload := result.(map[string]any)
	if payload["format"] != "json" || payload["empty"] != false {
		t.Fatalf("index info=%v", payload)
	}
	if _, ok := payload["data"].([]any); !ok {
		t.Fatalf("data=%T", payload["data"])
	}

	result, err = client.indexInfo(context.Background(), map[string]any{"index": "plain"})
	if err != nil {
		t.Fatal(err)
	}
	payload = result.(map[string]any)
	if payload["format"] != "text" || !strings.Contains(payload["text"].(string), "docs.count") {
		t.Fatalf("text index info=%v", payload)
	}
	if _, err := client.indexInfo(context.Background(), map[string]any{"index": "bad index"}); err == nil {
		t.Fatal("expected invalid index error")
	}
}

func TestReadOnlyBlocksMutations(t *testing.T) {
	fake := newFakePlumeServer(t)
	values := testLifecyclePayload(fake.server.URL, "admin", "secret", "auto")
	values["connection"].(map[string]any)["read_only"] = true
	configuration, pluginError := parseConnectionConfig(values)
	if pluginError != nil {
		t.Fatalf("parse config: %v", pluginError.Message)
	}
	client, _ := newPlumeClient(configuration)
	if _, err := client.checkConnection(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := client.alarmDelete(context.Background(), map[string]any{"id": "rule-1"}); err != errReadOnly {
		t.Fatalf("expected read-only error, got %v", err)
	}
	if _, err := client.alarmSetStatus(context.Background(), map[string]any{"id": "rule-1", "status": json.Number("0")}); err != errReadOnly {
		t.Fatalf("expected read-only error, got %v", err)
	}
	if _, err := client.extendAdd(context.Background(), map[string]any{
		"appName": "demo", "field": "x", "fieldName": "X",
	}); err != errReadOnly {
		t.Fatalf("expected read-only error, got %v", err)
	}
	if _, err := client.extendDelete(context.Background(), map[string]any{"appName": "demo", "field": "x"}); err != errReadOnly {
		t.Fatalf("expected read-only error, got %v", err)
	}
}

func TestHandlerLifecycleAndSearch(t *testing.T) {
	fake := newFakePlumeServer(t)
	handler := &plugin{clients: map[string]*plumeClient{}}
	payload := testLifecyclePayload(fake.server.URL, "admin", "secret", "auto")

	result, pluginError := invokeHandler(t, handler, "connection/test", payload)
	if pluginError != nil {
		t.Fatalf("connection/test error: %s", pluginError.Message)
	}
	testResult := result.(map[string]any)
	if testResult["success"] != true || testResult["runModel"] != "redis" {
		t.Fatalf("test result=%v", testResult)
	}

	if _, pluginError := invokeHandler(t, handler, "connection/connect", payload); pluginError != nil {
		t.Fatalf("connection/connect error: %s", pluginError.Message)
	}
	status, pluginError := invokeHandler(t, handler, "plumelog/status", map[string]any{"connectionId": "conn-1"})
	if pluginError != nil {
		t.Fatalf("status error: %s", pluginError.Message)
	}
	if status.(map[string]any)["runModel"] != "redis" {
		t.Fatalf("status=%v", status)
	}

	search, pluginError := invokeHandler(t, handler, "plumelog/search", map[string]any{
		"connectionId": "conn-1",
		"app":          "demo",
	})
	if pluginError != nil {
		t.Fatalf("search error: %s", pluginError.Message)
	}
	if total, _ := int64Value(search.(map[string]any)["total"]); total != 1 {
		t.Fatalf("search=%v", search)
	}

	_, pluginError = invokeHandler(t, handler, "plumelog/search", map[string]any{
		"connectionId": "conn-1",
		"size":         json.Number("0"),
	})
	if pluginError == nil || pluginError.Code != -32602 {
		t.Fatalf("expected invalid params error, got %#v", pluginError)
	}

	if _, pluginError := invokeHandler(t, handler, "plumelog/ping", map[string]any{"connectionId": "conn-1"}); pluginError != nil {
		t.Fatalf("ping error: %s", pluginError.Message)
	}

	if _, pluginError := invokeHandler(t, handler, "connection/disconnect", payload); pluginError != nil {
		t.Fatalf("disconnect error: %s", pluginError.Message)
	}
	_, pluginError = invokeHandler(t, handler, "plumelog/status", map[string]any{"connectionId": "conn-1"})
	if pluginError == nil || !strings.Contains(pluginError.Message, "not open") {
		t.Fatalf("expected not open error, got %#v", pluginError)
	}
	_, pluginError = invokeHandler(t, handler, "unknown/method", map[string]any{})
	if pluginError == nil || pluginError.Code != -32601 {
		t.Fatalf("expected method not found, got %#v", pluginError)
	}
}

func invokeHandler(t *testing.T, handler *plugin, method string, payload any) (any, *dbxpluginsdk.PluginError) {
	t.Helper()
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return handler.Handle(dbxpluginsdk.RequestContext{}, method, encoded, nil)
}
