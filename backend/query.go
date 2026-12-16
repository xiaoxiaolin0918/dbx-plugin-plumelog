package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	dbxpluginsdk "github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk"
)

const (
	maxContentBytes     = 16 * 1024
	maxFieldBytes       = 4 * 1024
	maxNestedItems      = 200
	maxNestedDepth      = 8
	maxReturnedHits     = 300
	maxSearchSize       = 500
	maxSearchOffset     = 10000
	maxResponseBudget   = 6 * 1024 * 1024
	defaultSearchWindow = time.Hour
	traceSearchWindow   = 7 * 24 * time.Hour
)

var indexDateRE = regexp.MustCompile(`(?:^|_)((?:19|20)\d{6})(?:$|_)`)

type extendFilter struct {
	Field string `json:"field"`
	Value string `json:"value"`
}

type searchParams struct {
	app             string
	excludeApp      bool
	env             string
	level           string
	traceID         string
	className       string
	serverName      string
	content         string
	contentWildcard bool
	extend          []extendFilter
	fromMs          int64
	toMs            int64
	hadFrom         bool
	hadTo           bool
	size            int
	offset          int
	order           string
	highlight       bool
	index           string
	rangeValue      string
	trace           bool
}

func parseSearchParams(values map[string]any) (searchParams, *dbxpluginsdk.PluginError) {
	params := searchParams{size: 100, order: "desc", highlight: true}
	var pluginError *dbxpluginsdk.PluginError
	if params.app, pluginError = trimmedStringParam(values, "app", 256, "app"); pluginError != nil {
		return params, pluginError
	}
	if params.env, pluginError = trimmedStringParam(values, "env", 128, "env"); pluginError != nil {
		return params, pluginError
	}
	if params.level, pluginError = trimmedStringParam(values, "level", 32, "level"); pluginError != nil {
		return params, pluginError
	}
	if params.traceID, pluginError = trimmedStringParam(values, "traceId", 256, "traceId"); pluginError != nil {
		return params, pluginError
	}
	if params.className, pluginError = trimmedStringParam(values, "className", 512, "className"); pluginError != nil {
		return params, pluginError
	}
	if params.serverName, pluginError = trimmedStringParam(values, "serverName", 256, "serverName"); pluginError != nil {
		return params, pluginError
	}
	if params.content, pluginError = trimmedStringParam(values, "content", 8192, "content"); pluginError != nil {
		return params, pluginError
	}
	if params.index, pluginError = trimmedStringParam(values, "index", 512, "index"); pluginError != nil {
		return params, pluginError
	}
	if params.rangeValue, pluginError = trimmedStringParam(values, "range", 16, "range"); pluginError != nil {
		return params, pluginError
	}
	params.rangeValue = strings.ToLower(params.rangeValue)
	switch params.rangeValue {
	case "", "day", "week", "month":
	default:
		return params, invalidParams("range must be day, week, or month")
	}

	params.excludeApp = boolValue(values["excludeApp"])
	params.contentWildcard = boolValue(values["contentWildcard"])
	params.highlight = boolValueOr(values["highlight"], true)
	params.trace = boolValue(values["trace"])
	if params.excludeApp && strings.TrimSpace(params.app) == "" {
		return params, invalidParams("Exclude app requires an app name")
	}

	if rawOrder, ok := values["order"]; ok && rawOrder != nil {
		orderText, isString := rawOrder.(string)
		if !isString {
			return params, invalidParams("order must be asc or desc")
		}
		orderText = strings.ToLower(strings.TrimSpace(orderText))
		if orderText != "" && orderText != "asc" && orderText != "desc" {
			return params, invalidParams("order must be asc or desc")
		}
		if orderText != "" {
			params.order = orderText
		}
	}

	if raw, ok := values["fromMs"]; ok && raw != nil {
		value, parsed := int64Value(raw)
		if !parsed || value <= 0 {
			return params, invalidParams("fromMs must be a positive unix millisecond timestamp")
		}
		if value > 253402300799000 {
			return params, invalidParams("fromMs is out of range")
		}
		params.fromMs, params.hadFrom = value, true
	}
	if raw, ok := values["toMs"]; ok && raw != nil {
		value, parsed := int64Value(raw)
		if !parsed || value <= 0 {
			return params, invalidParams("toMs must be a positive unix millisecond timestamp")
		}
		if value > 253402300799000 {
			return params, invalidParams("toMs is out of range")
		}
		params.toMs, params.hadTo = value, true
	}
	if params.hadFrom && params.hadTo && params.fromMs >= params.toMs {
		return params, invalidParams("fromMs must be earlier than toMs")
	}

	if raw, ok := values["size"]; ok && raw != nil {
		value, parsed := int64Value(raw)
		if !parsed || value < 1 || value > maxSearchSize {
			return params, invalidParams(fmt.Sprintf("size must be between 1 and %d", maxSearchSize))
		}
		params.size = int(value)
	}
	if raw, ok := values["offset"]; ok && raw != nil {
		value, parsed := int64Value(raw)
		if !parsed || value < 0 || value > maxSearchOffset {
			return params, invalidParams(fmt.Sprintf("offset must be between 0 and %d", maxSearchOffset))
		}
		params.offset = int(value)
	}
	if params.offset+params.size > maxSearchOffset {
		return params, invalidParams(fmt.Sprintf("offset + size must not exceed %d", maxSearchOffset))
	}

	extend, pluginError := parseExtendFilters(values["extend"])
	if pluginError != nil {
		return params, pluginError
	}
	params.extend = extend
	return params, nil
}

func parseExtendFilters(raw any) ([]extendFilter, *dbxpluginsdk.PluginError) {
	if raw == nil {
		return nil, nil
	}
	var filters []extendFilter
	switch typed := raw.(type) {
	case []any:
		if len(typed) > 32 {
			return nil, invalidParams("At most 32 extend filters are allowed")
		}
		for _, item := range typed {
			entry, ok := item.(map[string]any)
			if !ok {
				return nil, invalidParams("Each extend filter must have field and value")
			}
			field := strings.TrimSpace(stringValue(entry["field"]))
			value := strings.TrimSpace(stringValue(entry["value"]))
			if field == "" && value == "" {
				continue
			}
			if field == "" || value == "" {
				return nil, invalidParams("Extend filter requires both field and value")
			}
			if pluginError := validateFilterText(field, 128, "extend field"); pluginError != nil {
				return nil, pluginError
			}
			if pluginError := validateFilterText(value, 1024, "extend value"); pluginError != nil {
				return nil, pluginError
			}
			filters = append(filters, extendFilter{Field: field, Value: value})
		}
	case map[string]any:
		if len(typed) > 32 {
			return nil, invalidParams("At most 32 extend filters are allowed")
		}
		for field, rawValue := range typed {
			value, ok := rawValue.(string)
			if !ok {
				return nil, invalidParams("Extend filter values must be strings")
			}
			field = strings.TrimSpace(field)
			value = strings.TrimSpace(value)
			if field == "" && value == "" {
				continue
			}
			if field == "" || value == "" {
				return nil, invalidParams("Extend filter requires both field and value")
			}
			if pluginError := validateFilterText(field, 128, "extend field"); pluginError != nil {
				return nil, pluginError
			}
			if pluginError := validateFilterText(value, 1024, "extend value"); pluginError != nil {
				return nil, pluginError
			}
			filters = append(filters, extendFilter{Field: field, Value: value})
		}
	default:
		return nil, invalidParams("extend must be an array of filter objects")
	}
	return filters, nil
}

func validateFilterText(value string, maxLength int, label string) *dbxpluginsdk.PluginError {
	if len([]rune(value)) > maxLength {
		return invalidParams(label + " is too long")
	}
	for _, r := range value {
		if r == '\x00' || (r < 0x20 && r != '\t') {
			return invalidParams(label + " contains unsupported control characters")
		}
	}
	return nil
}

func parseIndexDate(index string, loc *time.Location) (time.Time, bool) {
	if loc == nil {
		loc = time.Local
	}
	matches := indexDateRE.FindAllStringSubmatch(strings.TrimSpace(index), -1)
	if len(matches) == 0 {
		return time.Time{}, false
	}
	raw := matches[len(matches)-1][1]
	parsed, err := time.ParseInLocation("20060102", raw, loc)
	if err != nil {
		return time.Time{}, false
	}
	return time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, loc), true
}

func rangeWindow(rangeValue string) (time.Duration, error) {
	switch rangeValue {
	case "day":
		return 24 * time.Hour, nil
	case "week":
		return 7 * 24 * time.Hour, nil
	case "month":
		return 30 * 24 * time.Hour, nil
	default:
		return 0, fmt.Errorf("range must be day, week, or month")
	}
}

func resolveSearchWindow(params searchParams, now time.Time) (int64, int64, error) {
	loc := now.Location()
	// A historical explicit index with no time filter falls back to that
	// index's calendar day, matching plumelog-cli and avoiding silent 0 hits.
	if params.index != "" && !params.hadFrom && !params.hadTo && params.rangeValue == "" {
		if day, ok := parseIndexDate(params.index, loc); ok {
			from := day.UnixMilli()
			to := day.Add(24 * time.Hour).UnixMilli()
			return from, to, nil
		}
	}

	to := now
	if params.hadTo {
		to = time.UnixMilli(params.toMs)
	}
	if to.After(now) {
		to = now
	}
	var from time.Time
	if params.hadFrom {
		from = time.UnixMilli(params.fromMs)
	} else if params.rangeValue != "" {
		window, err := rangeWindow(params.rangeValue)
		if err != nil {
			return 0, 0, err
		}
		from = to.Add(-window)
	} else {
		from = to.Add(-defaultSearchWindow)
	}
	if !from.Before(to) {
		return 0, 0, fmt.Errorf("fromMs must be earlier than toMs")
	}
	return from.UnixMilli(), to.UnixMilli(), nil
}

func resolveTraceWindow(params searchParams, now time.Time) (int64, int64, error) {
	to := now
	if params.hadTo {
		to = time.UnixMilli(params.toMs)
	}
	if to.After(now) {
		to = now
	}
	from := to.Add(-traceSearchWindow)
	if params.hadFrom {
		from = time.UnixMilli(params.fromMs)
	}
	if !from.Before(to) {
		return 0, 0, fmt.Errorf("fromMs must be earlier than toMs")
	}
	return from.UnixMilli(), to.UnixMilli(), nil
}

func buildSearchDSL(params searchParams, fromMs int64, toMs int64) ([]byte, error) {
	must := make([]any, 0, 8)
	mustNot := make([]any, 0, 2)

	if params.app != "" {
		if params.excludeApp {
			for _, part := range strings.Split(params.app, ",") {
				part = strings.TrimSpace(part)
				if part == "" {
					continue
				}
				mustNot = append(mustNot, matchPhrase("appName", part))
			}
			if len(mustNot) == 0 {
				return nil, fmt.Errorf("exclude app requires a non-empty app name")
			}
		} else {
			query := strings.TrimSpace(strings.ReplaceAll(params.app, ",", " "))
			if query != "" {
				must = append(must, matchPhrase("appName", query))
			}
		}
	}
	if value := strings.TrimSpace(params.env); value != "" {
		must = append(must, matchPhrase("env", value))
	}
	if value := phraseValue(params.level); value != "" {
		must = append(must, matchPhrase("logLevel", value))
	}
	if value := phraseValue(params.traceID); value != "" {
		must = append(must, matchPhrase("traceId", value))
	}
	if value := phraseValue(params.className); value != "" {
		must = append(must, matchPhrase("className", value))
	}
	if value := phraseValue(params.serverName); value != "" {
		must = append(must, matchPhrase("serverName", value))
	}
	for _, extend := range params.extend {
		must = append(must, matchPhrase(extend.Field, extend.Value))
	}
	if content := normalizeContent(params.content, params.contentWildcard); content != "" {
		must = append(must, map[string]any{
			"query_string": map[string]any{
				"query":            content,
				"default_field":    "content",
				"default_operator": "AND",
			},
		})
	}
	if fromMs > 0 || toMs > 0 {
		dtRange := map[string]any{}
		if fromMs > 0 {
			dtRange["gte"] = fromMs
		}
		if toMs > 0 {
			dtRange["lt"] = toMs
		}
		must = append(must, map[string]any{"range": map[string]any{"dtTime": dtRange}})
	}

	body := map[string]any{}
	if len(must) == 0 && len(mustNot) == 0 {
		body["query"] = map[string]any{"match_all": map[string]any{}}
	} else {
		boolQuery := map[string]any{}
		if len(must) > 0 {
			boolQuery["must"] = must
		}
		if len(mustNot) > 0 {
			boolQuery["must_not"] = mustNot
		}
		body["query"] = map[string]any{"bool": boolQuery}
	}
	if params.highlight {
		body["highlight"] = map[string]any{
			"fields": map[string]any{
				"content": map[string]any{"fragment_size": 2147483647},
			},
		}
	}
	switch {
	case params.trace || strings.TrimSpace(params.traceID) != "":
		body["sort"] = []any{
			map[string]string{"dtTime": "asc"},
			map[string]string{"seq": "asc"},
		}
	case params.order == "asc":
		body["sort"] = []any{map[string]string{"dtTime": "asc"}}
	default:
		body["sort"] = []any{map[string]string{"dtTime": "desc"}}
	}
	return json.Marshal(body)
}

func matchPhrase(field string, query string) map[string]any {
	return map[string]any{
		"match_phrase": map[string]any{
			field: map[string]any{"query": query},
		},
	}
}

func phraseValue(raw string) string {
	return strings.TrimSpace(strings.ReplaceAll(raw, ",", " "))
}

// normalizeContent prepares content for an ES query_string, matching the
// behavior of plumelog-cli / Home.vue for dotted identifiers and wildcards.
func normalizeContent(content string, wildcard bool) string {
	value := strings.TrimSpace(content)
	if value == "" {
		return ""
	}
	if strings.ContainsAny(value, "*?") {
		return value
	}
	if isStructuredQueryString(value) {
		return value
	}
	if wildcard || isDottedIdentifier(value) {
		return "*" + value + "*"
	}
	return value
}

func isStructuredQueryString(value string) bool {
	upper := strings.ToUpper(value)
	for _, operator := range []string{" AND ", " OR ", " NOT ", "&&", "||"} {
		if strings.Contains(upper, operator) {
			return true
		}
	}
	return strings.ContainsAny(value, " \t\r\n\"':()[]{}\\/")
}

func isDottedIdentifier(value string) bool {
	return strings.Contains(value, ".") && !isStructuredQueryString(value)
}

func normalizeESResponse(body []byte) (map[string]any, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return emptySearchResult(), nil
	}
	rootValue, err := decodeJSONValue(trimmed)
	if err != nil {
		return nil, fmt.Errorf("PlumeLog returned a non-JSON query response")
	}
	root, ok := rootValue.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("PlumeLog returned an unexpected query response")
	}
	if errorValue, exists := root["error"]; exists && errorValue != nil {
		return nil, fmt.Errorf("Elasticsearch error: %s", describeESError(errorValue))
	}

	hitsObject, _ := root["hits"].(map[string]any)
	if hitsObject == nil {
		return nil, fmt.Errorf("PlumeLog query response is missing hits")
	}
	total, relation := parseTotal(hitsObject["total"])
	rawHits, _ := hitsObject["hits"].([]any)

	normalizedHits := make([]any, 0, len(rawHits))
	anyTruncated := false
	for _, rawHit := range rawHits {
		item, ok := rawHit.(map[string]any)
		if !ok {
			continue
		}
		source, _ := item["_source"].(map[string]any)
		sanitizedSource := map[string]any{}
		hitTruncated := false
		for key, value := range source {
			limit := maxFieldBytes
			if key == "content" {
				limit = maxContentBytes
			}
			sanitized, truncated := sanitizeJSONValue(value, 0, limit)
			sanitizedSource[key] = sanitized
			if truncated {
				hitTruncated = true
				anyTruncated = true
			}
		}
		contentText, _ := sanitizedSource["content"].(string)
		highlightText := extractHighlight(item["highlight"])
		if len(highlightText) > maxContentBytes {
			highlightText, _ = truncateUTF8(highlightText, maxContentBytes)
			hitTruncated = true
			anyTruncated = true
		}
		hit := map[string]any{
			"id":        stringValue(item["_id"]),
			"index":     stringValue(item["_index"]),
			"source":    sanitizedSource,
			"content":   contentText,
			"highlight": highlightText,
			"truncated": hitTruncated,
		}
		normalizedHits = append(normalizedHits, hit)
	}

	returned := normalizedHits
	sizeTruncated := false
	if len(returned) > maxReturnedHits {
		returned = returned[:maxReturnedHits]
		sizeTruncated = true
	}

	result := map[string]any{
		"hits":      nonNilSlice(returned),
		"total":     total,
		"relation":  relation,
		"returned":  len(returned),
		"tookMs":    intValueOr(root["took"], 0),
		"timedOut":  boolValue(root["timed_out"]),
		"empty":     len(returned) == 0 && total == 0,
		"truncated": anyTruncated || sizeTruncated,
	}
	for len(returned) > 0 {
		encoded, marshalErr := json.Marshal(result)
		if marshalErr != nil {
			return nil, fmt.Errorf("could not encode query result")
		}
		if len(encoded) <= maxResponseBudget {
			break
		}
		returned = returned[:len(returned)-1]
		result["hits"] = nonNilSlice(returned)
		result["returned"] = len(returned)
		result["truncated"] = true
	}
	return result, nil
}

func emptySearchResult() map[string]any {
	return map[string]any{
		"hits":      []any{},
		"total":     int64(0),
		"relation":  "eq",
		"returned":  0,
		"tookMs":    0,
		"timedOut":  false,
		"empty":     true,
		"truncated": false,
	}
}

func nonNilSlice(values []any) []any {
	if values == nil {
		return []any{}
	}
	return values
}

func parseTotal(value any) (int64, string) {
	switch typed := value.(type) {
	case map[string]any:
		total, _ := int64Value(typed["value"])
		relation := stringValue(typed["relation"])
		if relation == "" {
			relation = "eq"
		}
		return total, relation
	default:
		total, _ := int64Value(value)
		return total, "eq"
	}
}

func describeESError(value any) string {
	switch typed := value.(type) {
	case string:
		return truncateText(typed, 200)
	case map[string]any:
		reason := stringValue(typed["reason"])
		rootCause, _ := typed["root_cause"].([]any)
		if reason == "" && len(rootCause) > 0 {
			if first, ok := rootCause[0].(map[string]any); ok {
				reason = stringValue(first["reason"])
			}
		}
		errorType := stringValue(typed["type"])
		if reason != "" && errorType != "" {
			return errorType + ": " + truncateText(reason, 200)
		}
		if reason != "" {
			return truncateText(reason, 200)
		}
		if errorType != "" {
			return errorType
		}
		return "unknown error"
	default:
		encoded, _ := json.Marshal(typed)
		return truncateText(string(encoded), 200)
	}
}

func truncateText(value string, maxLength int) string {
	if len([]rune(value)) <= maxLength {
		return value
	}
	runes := []rune(value)
	return string(runes[:maxLength]) + "…"
}

func extractHighlight(value any) string {
	highlight, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	content, ok := highlight["content"]
	if !ok || content == nil {
		return ""
	}
	var parts []string
	switch typed := content.(type) {
	case []any:
		for _, part := range typed {
			if text, ok := part.(string); ok {
				parts = append(parts, text)
			}
		}
	case string:
		parts = append(parts, typed)
	}
	joined := strings.Join(parts, "")
	// Elasticsearch wraps matches in <em> tags; plugin UI renders plain text,
	// so strip only those tags and leave any user content escaped by Svelte.
	joined = strings.ReplaceAll(joined, "<em>", "")
	joined = strings.ReplaceAll(joined, "</em>", "")
	return joined
}

func sanitizeJSONValue(value any, depth int, maxBytes int) (any, bool) {
	if depth > maxNestedDepth {
		return "…", true
	}
	switch typed := value.(type) {
	case string:
		cut, truncated := truncateUTF8(typed, maxBytes)
		if truncated {
			return cut + "…", true
		}
		return cut, false
	case map[string]any:
		result := map[string]any{}
		truncated := false
		count := 0
		for key, nested := range typed {
			if count >= maxNestedItems {
				truncated = true
				break
			}
			sanitized, nestedTruncated := sanitizeJSONValue(nested, depth+1, maxFieldBytes)
			result[key] = sanitized
			if nestedTruncated {
				truncated = true
			}
			count++
		}
		return result, truncated
	case []any:
		if len(typed) > maxNestedItems {
			truncated := true
			typed = typed[:maxNestedItems]
			result := make([]any, 0, len(typed))
			for _, nested := range typed {
				sanitized, _ := sanitizeJSONValue(nested, depth+1, maxFieldBytes)
				result = append(result, sanitized)
			}
			return result, truncated
		}
		result := make([]any, 0, len(typed))
		truncated := false
		for _, nested := range typed {
			sanitized, nestedTruncated := sanitizeJSONValue(nested, depth+1, maxFieldBytes)
			result = append(result, sanitized)
			if nestedTruncated {
				truncated = true
			}
		}
		return result, truncated
	default:
		return value, false
	}
}
