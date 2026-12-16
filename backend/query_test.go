package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestNormalizeContent(t *testing.T) {
	cases := []struct {
		input    string
		wildcard bool
		want     string
	}{
		{"", false, ""},
		{"timeout", false, "timeout"},
		{"java.lang.NullPointerException", false, "*java.lang.NullPointerException*"},
		{"timeout AND retry", false, "timeout AND retry"},
		{"field:value", false, "field:value"},
		{"time*out", false, "time*out"},
		{"OutOfMemoryError", true, "*OutOfMemoryError*"},
	}
	for _, testCase := range cases {
		if got := normalizeContent(testCase.input, testCase.wildcard); got != testCase.want {
			t.Fatalf("normalizeContent(%q,%v)=%q want %q", testCase.input, testCase.wildcard, got, testCase.want)
		}
	}
}

func TestBuildSearchDSL(t *testing.T) {
	params, pluginError := parseSearchParams(map[string]any{
		"app":        "order,payment",
		"env":        "prod,cn",
		"level":      "ERROR",
		"traceId":    "trace-1",
		"className":  "com.example.OrderService",
		"serverName": "10.0.0.1",
		"content":    "timeout",
		"extend": []any{
			map[string]any{"field": "userId", "value": "42"},
		},
		"fromMs":    json.Number("1700000000000"),
		"toMs":      json.Number("1700003600000"),
		"size":      json.Number("50"),
		"offset":    json.Number("100"),
		"highlight": true,
	})
	if pluginError != nil {
		t.Fatalf("parse error: %v", pluginError.Message)
	}
	if params.size != 50 || params.offset != 100 {
		t.Fatalf("size/offset=%d/%d", params.size, params.offset)
	}
	body, err := buildSearchDSL(params, 1700000000000, 1700003600000)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(body, &root); err != nil {
		t.Fatal(err)
	}
	boolQuery := root["query"].(map[string]any)["bool"].(map[string]any)
	must := boolQuery["must"].([]any)
	if len(must) != 9 {
		t.Fatalf("must clauses=%d: %s", len(must), body)
	}
	foundQueryString := false
	for _, clause := range must {
		entry := clause.(map[string]any)
		if qs, ok := entry["query_string"].(map[string]any); ok {
			if qs["query"] != "timeout" || qs["default_field"] != "content" || qs["default_operator"] != "AND" {
				t.Fatalf("query_string=%v", qs)
			}
			foundQueryString = true
		}
	}
	if !foundQueryString {
		t.Fatal("missing query_string clause")
	}
	sortValue := root["sort"].([]any)
	if sortValue[0].(map[string]any)["dtTime"] != "asc" {
		t.Fatalf("trace sort should be ascending: %v", sortValue)
	}
	if _, ok := root["highlight"]; !ok {
		t.Fatal("missing highlight")
	}
	if !strings.Contains(string(body), `"appName":{"query":"order payment"}`) {
		t.Fatalf("appName query not normalized: %s", body)
	}
	if !strings.Contains(string(body), `"env":{"query":"prod,cn"}`) {
		t.Fatalf("env must keep commas: %s", body)
	}
}

func TestBuildSearchDSLExcludeApp(t *testing.T) {
	params, pluginError := parseSearchParams(map[string]any{
		"app":        "noisy,debug",
		"excludeApp": true,
		"size":       json.Number("10"),
		"offset":     json.Number("0"),
	})
	if pluginError != nil {
		t.Fatalf("parse error: %v", pluginError.Message)
	}
	body, err := buildSearchDSL(params, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	_ = json.Unmarshal(body, &root)
	boolQuery := root["query"].(map[string]any)["bool"].(map[string]any)
	mustNot := boolQuery["must_not"].([]any)
	if len(mustNot) != 2 {
		t.Fatalf("must_not=%v", mustNot)
	}
	if _, ok := boolQuery["must"]; !ok {
		t.Fatal("expected dtTime must clause")
	}
}

func TestParseSearchParamsValidation(t *testing.T) {
	badCases := []map[string]any{
		{"excludeApp": true},
		{"size": json.Number("0")},
		{"size": json.Number("501")},
		{"offset": json.Number("9999"), "size": json.Number("10")},
		{"range": "year"},
		{"order": "sideways"},
		{"fromMs": json.Number("200"), "toMs": json.Number("100")},
		{"extend": []any{map[string]any{"field": "userId"}}},
	}
	for _, values := range badCases {
		if _, pluginError := parseSearchParams(values); pluginError == nil {
			t.Fatalf("expected %v to fail validation", values)
		}
	}
	if _, pluginError := parseSearchParams(map[string]any{"size": "many"}); pluginError == nil {
		t.Fatal("expected non-numeric size to fail")
	}
}

func TestResolveSearchWindowIndexDayAlignment(t *testing.T) {
	loc := time.Local
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, loc)
	params := searchParams{index: "plume_log_run_20261016", size: 10, offset: 0, highlight: true}
	fromMs, toMs, err := resolveSearchWindow(params, now)
	if err != nil {
		t.Fatal(err)
	}
	expectedFrom := time.Date(2026, 10, 16, 0, 0, 0, 0, loc).UnixMilli()
	expectedTo := time.Date(2026, 10, 17, 0, 0, 0, 0, loc).UnixMilli()
	if fromMs != expectedFrom || toMs != expectedTo {
		t.Fatalf("window=%d..%d want %d..%d", fromMs, toMs, expectedFrom, expectedTo)
	}
}

func TestNormalizeESResponse(t *testing.T) {
	body := []byte(`{
		"took": 12,
		"timed_out": false,
		"hits": {
			"total": {"value": 42, "relation": "eq"},
			"hits": [
				{
					"_id": "abc",
					"_index": "plume_log_run_20261016",
					"_source": {
						"dtTime": 1792400000000,
						"appName": "demo",
						"logLevel": "ERROR",
						"content": "java.lang.IllegalStateException: boom",
						"traceId": "trace-1"
					},
					"highlight": {"content": ["java.lang.<em>IllegalStateException</em>: boom"]}
				}
			]
		}
	}`)
	result, err := normalizeESResponse(body)
	if err != nil {
		t.Fatal(err)
	}
	if total, _ := int64Value(result["total"]); total != 42 {
		t.Fatalf("total=%v", result["total"])
	}
	if result["relation"] != "eq" || result["empty"] != false {
		t.Fatalf("result=%v", result)
	}
	hits := result["hits"].([]any)
	if len(hits) != 1 {
		t.Fatalf("hits=%d", len(hits))
	}
	hit := hits[0].(map[string]any)
	if hit["id"] != "abc" || hit["content"] != "java.lang.IllegalStateException: boom" {
		t.Fatalf("hit=%v", hit)
	}
	if hit["highlight"] != "java.lang.IllegalStateException: boom" {
		t.Fatalf("highlight=%q", hit["highlight"])
	}
}

func TestNormalizeESResponseEmptyAndErrors(t *testing.T) {
	result, err := normalizeESResponse(nil)
	if err != nil {
		t.Fatal(err)
	}
	if result["empty"] != true || len(result["hits"].([]any)) != 0 {
		t.Fatalf("empty result=%v", result)
	}

	result, err = normalizeESResponse([]byte(`{"took":1,"hits":{"total":0,"hits":[]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if result["empty"] != true {
		t.Fatalf("expected empty=true: %v", result)
	}

	_, err = normalizeESResponse([]byte(`{"error":{"type":"index_not_found_exception","reason":"no such index"}}`))
	if err == nil || !strings.Contains(err.Error(), "index_not_found_exception") {
		t.Fatalf("unexpected error: %v", err)
	}

	_, err = normalizeESResponse([]byte(`<html>`))
	if err == nil {
		t.Fatal("expected non-JSON error")
	}
}

func TestNormalizeESResponseTruncatesLargeContent(t *testing.T) {
	longContent := strings.Repeat("错", maxContentBytes) // multi-byte runes exceed byte limit
	hit := map[string]any{
		"_source": map[string]any{"content": longContent, "appName": "demo"},
	}
	body, _ := json.Marshal(map[string]any{"hits": map[string]any{"total": 1, "hits": []any{hit}}})
	result, err := normalizeESResponse(body)
	if err != nil {
		t.Fatal(err)
	}
	if result["truncated"] != true {
		t.Fatal("expected truncated=true")
	}
	normalizedHit := result["hits"].([]any)[0].(map[string]any)
	content := normalizedHit["content"].(string)
	if len(content) > maxContentBytes+len("…") {
		t.Fatalf("content bytes=%d", len(content))
	}
	if normalizedHit["truncated"] != true {
		t.Fatalf("expected per-hit truncated=true, got %v", normalizedHit["truncated"])
	}
}

func TestNormalizeESResponseTotalNumber(t *testing.T) {
	result, err := normalizeESResponse([]byte(`{"hits":{"total":2,"hits":[]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if total, _ := int64Value(result["total"]); total != 2 {
		t.Fatalf("total=%v", result["total"])
	}
}

func TestExtractAppEntries(t *testing.T) {
	value, err := decodeFlexibleJSON([]byte(`["demo-_-prod","demo-_-","plain"]`))
	if err != nil {
		t.Fatal(err)
	}
	entries, err := extractAppEntries(value)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("entries=%v", entries)
	}
	if entries[0].Key != "demo-_-" || entries[0].App != "demo" || entries[0].Env != "" {
		t.Fatalf("entry=%+v", entries[0])
	}
	if entries[1].Key != "demo-_-prod" || entries[1].App != "demo" || entries[1].Env != "prod" {
		t.Fatalf("entry=%+v", entries[1])
	}

	agg := map[string]any{
		"aggregations": map[string]any{
			"dataCount": map[string]any{
				"buckets": []any{
					map[string]any{"key": "svc-_-uat", "doc_count": json.Number("7")},
					map[string]any{"key": "svc-_-prod", "doc_count": json.Number("3")},
				},
			},
		},
	}
	entries, err = extractAppEntries(agg)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Key != "svc-_-prod" || !entries[0].HasCount || entries[0].Count != 3 {
		t.Fatalf("entries=%+v", entries)
	}

	// AppNameCache shape: appName -> [env, ...]
	cacheMap := map[string]any{
		"zhiyi-mgy":  []any{"prod", "test"},
		"blade-desk": []any{"test"},
		"plain":      []any{},
	}
	entries, err = extractAppEntries(cacheMap)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 4 {
		t.Fatalf("cache map entries=%+v", entries)
	}
	keys := make([]string, 0, len(entries))
	for _, entry := range entries {
		keys = append(keys, entry.Key)
	}
	wantKeys := []string{"blade-desk-_-test", "plain", "zhiyi-mgy-_-prod", "zhiyi-mgy-_-test"}
	for index, want := range wantKeys {
		if keys[index] != want {
			t.Fatalf("cache map keys=%v want %v", keys, wantKeys)
		}
	}
}
