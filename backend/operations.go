package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	dbxpluginsdk "github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk"
)

const (
	monitorMessageIndex = "plumelog_monitor_message_key"
	appNamesAggBody     = `{"size":0,"aggregations":{"dataCount":{"terms":{"size":1000,"field":"appNameWithEnv"}}}}`
)

var errReadOnly = errors.New("Connection is read-only")

type appEntry struct {
	Key      string
	App      string
	Env      string
	Count    int64
	HasCount bool
}

func (c *plumeClient) search(ctx context.Context, values map[string]any) (any, error) {
	params, pluginError := parseSearchParams(values)
	if pluginError != nil {
		return nil, paramError(pluginError)
	}
	fromMs, toMs, err := resolveSearchWindow(params, time.Now())
	if err != nil {
		return nil, paramError(invalidParams(err.Error()))
	}
	body, err := buildSearchDSL(params, fromMs, toMs)
	if err != nil {
		return nil, paramError(invalidParams(err.Error()))
	}
	query := url.Values{}
	query.Set("size", strconv.Itoa(params.size))
	query.Set("from", strconv.Itoa(params.offset))

	var response plumeResponse
	if params.index != "" || params.rangeValue != "" {
		if params.index != "" {
			query.Set("index", params.index)
		}
		if params.rangeValue != "" {
			query.Set("range", params.rangeValue)
		}
		response, err = c.call(ctx, http.MethodPost, "/query", query, body)
	} else {
		query.Set("clientStartDate", strconv.FormatInt(fromMs, 10))
		query.Set("clientEndDate", strconv.FormatInt(toMs, 10))
		if params.trace {
			query.Set("trace", "true")
		}
		response, err = c.call(ctx, http.MethodPost, "/clientQuery", query, body)
	}
	if err != nil {
		return nil, err
	}
	result, err := normalizeESResponse(response.body)
	if err != nil {
		return nil, err
	}
	result["from"] = params.offset
	result["size"] = params.size
	result["fromMs"] = fromMs
	result["toMs"] = toMs
	result["pathPrefix"] = c.prefixForDisplay()
	return result, nil
}

func (c *plumeClient) trace(ctx context.Context, values map[string]any) (any, error) {
	params, pluginError := parseSearchParams(values)
	if pluginError != nil {
		return nil, paramError(pluginError)
	}
	if params.traceID == "" {
		return nil, paramError(invalidParams("traceId is required"))
	}
	if _, hasSize := values["size"]; !hasSize {
		params.size = 500
	}
	params.trace = true
	params.order = "asc"
	params.index = ""
	params.rangeValue = ""
	fromMs, toMs, err := resolveTraceWindow(params, time.Now())
	if err != nil {
		return nil, paramError(invalidParams(err.Error()))
	}
	body, err := buildSearchDSL(params, fromMs, toMs)
	if err != nil {
		return nil, paramError(invalidParams(err.Error()))
	}
	query := url.Values{}
	query.Set("clientStartDate", strconv.FormatInt(fromMs, 10))
	query.Set("clientEndDate", strconv.FormatInt(toMs, 10))
	query.Set("size", strconv.Itoa(params.size))
	query.Set("from", "0")
	query.Set("trace", "true")
	response, err := c.call(ctx, http.MethodPost, "/clientQuery", query, body)
	if err != nil {
		return nil, err
	}
	result, err := normalizeESResponse(response.body)
	if err != nil {
		return nil, err
	}
	total, _ := int64Value(result["total"])
	result["from"] = 0
	result["size"] = params.size
	result["fromMs"] = fromMs
	result["toMs"] = toMs
	result["traceId"] = params.traceID
	if total == 0 {
		result["hint"] = "trace_empty"
	}
	return result, nil
}

func (c *plumeClient) apps(ctx context.Context, values map[string]any) (any, error) {
	source, pluginError := trimmedStringParam(values, "source", 16, "source")
	if pluginError != nil {
		return nil, paramError(pluginError)
	}
	source = strings.ToLower(source)
	if source == "" {
		source = "cache"
	}
	if source != "cache" && source != "es" {
		return nil, paramError(invalidParams("source must be cache or es"))
	}
	var response plumeResponse
	var err error
	if source == "es" {
		response, err = c.call(ctx, http.MethodPost, "/queryAppNames", nil, []byte(appNamesAggBody))
	} else {
		response, err = c.postJSON(ctx, "/getAppNames", nil, nil)
	}
	if err != nil {
		return nil, err
	}
	value, err := decodeFlexibleJSON(response.body)
	if err != nil {
		return nil, fmt.Errorf("PlumeLog returned an unexpected app list response")
	}
	entries, err := extractAppEntries(value)
	if err != nil {
		return nil, err
	}
	apps := make([]any, 0, len(entries))
	for _, entry := range entries {
		item := map[string]any{"key": entry.Key, "app": entry.App, "env": entry.Env}
		if entry.HasCount {
			item["count"] = entry.Count
		}
		apps = append(apps, item)
	}
	return map[string]any{
		"apps":   apps,
		"count":  len(apps),
		"source": source,
		"empty":  len(apps) == 0,
	}, nil
}

func extractAppEntries(value any) ([]appEntry, error) {
	var rawEntries []appEntry
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return nil, nil
		}
		rawEntries = append(rawEntries, makeAppEntry(trimmed, 0, false))
	case []any:
		for _, item := range typed {
			switch entry := item.(type) {
			case string:
				if trimmed := strings.TrimSpace(entry); trimmed != "" {
					rawEntries = append(rawEntries, makeAppEntry(trimmed, 0, false))
				}
			case map[string]any:
				if key := strings.TrimSpace(stringValueOrSprint(entry["key"])); key != "" {
					count, hasCount := int64Value(entry["doc_count"])
					rawEntries = append(rawEntries, makeAppEntry(key, count, hasCount))
				}
			}
		}
	case map[string]any:
		if aggregations, ok := typed["aggregations"].(map[string]any); ok {
			if dataCount, ok := aggregations["dataCount"].(map[string]any); ok {
				if buckets, ok := dataCount["buckets"].([]any); ok {
					return extractAppEntries(buckets)
				}
			}
		}
		for _, wrapper := range []string{"apps", "data", "result", "list"} {
			if nested, exists := typed[wrapper]; exists {
				return extractAppEntries(nested)
			}
		}
		// PlumeLog's AppNameCache returns {appName: [env, ...]}; some
		// deployments expose a plain {appName: count} map instead.
		for key, rawValue := range typed {
			appName := strings.TrimSpace(key)
			if appName == "" {
				continue
			}
			switch value := rawValue.(type) {
			case []any:
				added := false
				for _, item := range value {
					env, ok := item.(string)
					if !ok {
						continue
					}
					env = strings.TrimSpace(env)
					if env == "" {
						rawEntries = append(rawEntries, makeAppEntry(appName, 0, false))
					} else {
						rawEntries = append(rawEntries, makeAppEntry(appName+"-_-"+env, 0, false))
					}
					added = true
				}
				if !added {
					rawEntries = append(rawEntries, makeAppEntry(appName, 0, false))
				}
			case string:
				env := strings.TrimSpace(value)
				if env == "" {
					rawEntries = append(rawEntries, makeAppEntry(appName, 0, false))
				} else {
					rawEntries = append(rawEntries, makeAppEntry(appName+"-_-"+env, 0, false))
				}
			case nil:
				rawEntries = append(rawEntries, makeAppEntry(appName, 0, false))
			default:
				if count, ok := int64Value(value); ok {
					rawEntries = append(rawEntries, makeAppEntry(appName, count, true))
				}
			}
		}
		if len(typed) > 0 && len(rawEntries) == 0 {
			return nil, fmt.Errorf("PlumeLog returned an unrecognized app list shape")
		}
	default:
		return nil, fmt.Errorf("PlumeLog returned an unrecognized app list shape")
	}

	seen := map[string]int{}
	deduped := make([]appEntry, 0, len(rawEntries))
	for _, entry := range rawEntries {
		if entry.Key == "" {
			continue
		}
		if existingIndex, exists := seen[entry.Key]; exists {
			if entry.HasCount {
				deduped[existingIndex].Count += entry.Count
				deduped[existingIndex].HasCount = true
			}
			continue
		}
		seen[entry.Key] = len(deduped)
		deduped = append(deduped, entry)
	}
	sort.SliceStable(deduped, func(left, right int) bool {
		leftKey := strings.ToLower(deduped[left].Key)
		rightKey := strings.ToLower(deduped[right].Key)
		if leftKey == rightKey {
			return deduped[left].Key < deduped[right].Key
		}
		return leftKey < rightKey
	})
	return deduped, nil
}

func makeAppEntry(key string, count int64, hasCount bool) appEntry {
	appName, envName := key, ""
	if separator := strings.Index(key, "-_-"); separator >= 0 {
		appName = key[:separator]
		envName = key[separator+3:]
	}
	return appEntry{Key: key, App: appName, Env: envName, Count: count, HasCount: hasCount}
}

func stringValueOrSprint(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	switch typed := value.(type) {
	case json.Number:
		return typed.String()
	case nil:
		return ""
	default:
		return fmt.Sprint(typed)
	}
}

func (c *plumeClient) extendFields(ctx context.Context, values map[string]any) (any, error) {
	appName, pluginError := requiredStringParam(values, "appName", 256, "appName")
	if pluginError != nil {
		return nil, paramError(pluginError)
	}
	query := url.Values{}
	query.Set("appName", appName)
	response, err := c.postJSON(ctx, "/getExtendfieldList", query, nil)
	if err != nil {
		return nil, err
	}
	value, err := decodeFlexibleJSON(response.body)
	if err != nil {
		return nil, fmt.Errorf("PlumeLog returned an unexpected extend-field response")
	}
	fields := make([]any, 0)
	redisMissing := false
	switch typed := value.(type) {
	case nil:
		redisMissing = true
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, field := range keys {
			if field == "" {
				continue
			}
			fields = append(fields, map[string]any{"field": field, "name": stringValueOrSprint(typed[field])})
		}
	case []any:
		for _, item := range typed {
			switch entry := item.(type) {
			case string:
				if trimmed := strings.TrimSpace(entry); trimmed != "" {
					fields = append(fields, map[string]any{"field": trimmed, "name": trimmed})
				}
			case map[string]any:
				field := strings.TrimSpace(stringValueOrSprint(entry["field"]))
				if field == "" {
					continue
				}
				name := stringValueOrSprint(entry["fieldName"])
				if name == "" {
					name = stringValueOrSprint(entry["name"])
				}
				if name == "" {
					name = field
				}
				fields = append(fields, map[string]any{"field": field, "name": name})
			}
		}
	default:
		return nil, fmt.Errorf("PlumeLog returned an unexpected extend-field response")
	}
	return map[string]any{
		"appName":      appName,
		"fields":       fields,
		"count":        len(fields),
		"redisMissing": redisMissing,
	}, nil
}

func (c *plumeClient) extendAdd(ctx context.Context, values map[string]any) (any, error) {
	if c.cfg.readOnly {
		return nil, errReadOnly
	}
	appName, pluginError := requiredStringParam(values, "appName", 256, "appName")
	if pluginError != nil {
		return nil, paramError(pluginError)
	}
	field, pluginError := requiredStringParam(values, "field", 128, "field")
	if pluginError != nil {
		return nil, paramError(pluginError)
	}
	if pluginError := validateExtendFieldKey(field); pluginError != nil {
		return nil, paramError(pluginError)
	}
	fieldName, pluginError := requiredStringParam(values, "fieldName", 256, "fieldName")
	if pluginError != nil {
		return nil, paramError(pluginError)
	}
	query := url.Values{}
	query.Set("appName", appName)
	query.Set("field", field)
	query.Set("fieldName", fieldName)
	response, err := c.postJSON(ctx, "/addExtendfield", query, nil)
	if err != nil {
		return nil, err
	}
	if err := ensureMutationSucceeded(response.body); err != nil {
		return nil, err
	}
	return map[string]any{"success": true, "appName": appName, "field": field, "fieldName": fieldName}, nil
}

func (c *plumeClient) extendDelete(ctx context.Context, values map[string]any) (any, error) {
	if c.cfg.readOnly {
		return nil, errReadOnly
	}
	appName, pluginError := requiredStringParam(values, "appName", 256, "appName")
	if pluginError != nil {
		return nil, paramError(pluginError)
	}
	field, pluginError := requiredStringParam(values, "field", 128, "field")
	if pluginError != nil {
		return nil, paramError(pluginError)
	}
	if pluginError := validateExtendFieldKey(field); pluginError != nil {
		return nil, paramError(pluginError)
	}
	query := url.Values{}
	query.Set("appName", appName)
	query.Set("field", field)
	response, err := c.postJSON(ctx, "/delExtendfield", query, nil)
	if err != nil {
		return nil, err
	}
	if err := ensureMutationSucceeded(response.body); err != nil {
		return nil, err
	}
	return map[string]any{"success": true, "appName": appName, "field": field}, nil
}

func validateExtendFieldKey(field string) *dbxpluginsdk.PluginError {
	for _, r := range field {
		if r <= 0x20 || r == 0x7f {
			return invalidParams("field must not contain whitespace or control characters")
		}
	}
	return nil
}

func ensureMutationSucceeded(body []byte) error {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil
	}
	value, err := decodeFlexibleJSON(trimmed)
	if err != nil {
		return nil
	}
	if value == nil {
		return errors.New("PlumeLog server has no Redis client; this management feature is unavailable")
	}
	if result, ok := value.(map[string]any); ok {
		if success, hasSuccess := result["success"].(bool); hasSuccess && !success {
			message := resultMessage(trimmed)
			if message == "" {
				message = "PlumeLog rejected the change"
			}
			return errors.New(message)
		}
	}
	return nil
}

func (c *plumeClient) alarms(ctx context.Context) (any, error) {
	response, err := c.postJSON(ctx, "/getWarningRuleList", nil, nil)
	if err != nil {
		return nil, err
	}
	value, err := decodeFlexibleJSON(response.body)
	if err != nil {
		return nil, fmt.Errorf("PlumeLog returned an unexpected alert rule response")
	}
	rules, redisMissing, err := normalizeRules(value)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"rules":        rules,
		"count":        len(rules),
		"redisMissing": redisMissing,
	}, nil
}

func normalizeRules(value any) ([]any, bool, error) {
	rules := make([]any, 0)
	switch typed := value.(type) {
	case nil:
		return rules, true, nil
	case []any:
		for _, item := range typed {
			rule, ok := item.(map[string]any)
			if !ok {
				continue
			}
			copied := cloneMap(rule)
			if id := strings.TrimSpace(stringValueOrSprint(copied["id"])); id != "" {
				copied["id"] = id
			}
			rules = append(rules, copied)
		}
	case map[string]any:
		// Defensive support for an id -> rule map shape.
		ids := make([]string, 0, len(typed))
		for id := range typed {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			rule, ok := typed[id].(map[string]any)
			if !ok {
				continue
			}
			copied := cloneMap(rule)
			if _, hasID := copied["id"]; !hasID {
				copied["id"] = id
			}
			rules = append(rules, copied)
		}
	default:
		return nil, false, fmt.Errorf("PlumeLog returned an unexpected alert rule response")
	}
	sort.SliceStable(rules, func(left, right int) bool {
		leftRule, _ := rules[left].(map[string]any)
		rightRule, _ := rules[right].(map[string]any)
		return stringValueOrSprint(leftRule["id"]) < stringValueOrSprint(rightRule["id"])
	})
	return rules, false, nil
}

func cloneMap(source map[string]any) map[string]any {
	cloned := make(map[string]any, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

func (c *plumeClient) alarmSetStatus(ctx context.Context, values map[string]any) (any, error) {
	if c.cfg.readOnly {
		return nil, errReadOnly
	}
	c.alarmMu.Lock()
	defer c.alarmMu.Unlock()
	id, pluginError := requiredStringParam(values, "id", 256, "id")
	if pluginError != nil {
		return nil, paramError(pluginError)
	}
	statusValue, ok := int64Value(values["status"])
	if !ok || (statusValue != 0 && statusValue != 1) {
		return nil, paramError(invalidParams("status must be 0 or 1"))
	}
	response, err := c.postJSON(ctx, "/getWarningRuleList", nil, nil)
	if err != nil {
		return nil, err
	}
	value, err := decodeFlexibleJSON(response.body)
	if err != nil {
		return nil, fmt.Errorf("PlumeLog returned an unexpected alert rule response")
	}
	rules, redisMissing, err := normalizeRules(value)
	if err != nil {
		return nil, err
	}
	if redisMissing {
		return nil, errors.New("PlumeLog server has no Redis client; alert rules are unavailable")
	}
	var target map[string]any
	for _, item := range rules {
		rule, ok := item.(map[string]any)
		if ok && stringValueOrSprint(rule["id"]) == id {
			target = cloneMap(rule)
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("Alert rule not found: %s", id)
	}
	delete(target, "id")
	target["status"] = int(statusValue)
	query := url.Values{}
	query.Set("id", id)
	saveResponse, err := c.postJSON(ctx, "/saveWarningRuleList", query, target)
	if err != nil {
		return nil, err
	}
	if err := ensureMutationSucceeded(saveResponse.body); err != nil {
		return nil, err
	}
	return map[string]any{"success": true, "id": id, "status": int(statusValue)}, nil
}

func (c *plumeClient) alarmDelete(ctx context.Context, values map[string]any) (any, error) {
	if c.cfg.readOnly {
		return nil, errReadOnly
	}
	c.alarmMu.Lock()
	defer c.alarmMu.Unlock()
	id, pluginError := requiredStringParam(values, "id", 256, "id")
	if pluginError != nil {
		return nil, paramError(pluginError)
	}
	query := url.Values{}
	query.Set("id", id)
	response, err := c.postJSON(ctx, "/deleteWarningRule", query, nil)
	if err != nil {
		return nil, err
	}
	if err := ensureMutationSucceeded(response.body); err != nil {
		return nil, err
	}
	return map[string]any{"success": true, "id": id}, nil
}

func (c *plumeClient) indexInfo(ctx context.Context, values map[string]any) (any, error) {
	index, pluginError := requiredStringParam(values, "index", 256, "index")
	if pluginError != nil {
		return nil, paramError(pluginError)
	}
	for _, r := range index {
		if r <= 0x20 || r == 0x7f {
			return nil, paramError(invalidParams("index must not contain whitespace or control characters"))
		}
	}
	query := url.Values{}
	query.Set("index", index)
	response, err := c.postJSON(ctx, "/getServerInfo", query, nil)
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(response.body)
	if len(trimmed) == 0 {
		return map[string]any{"format": "text", "text": "", "empty": true}, nil
	}
	if trimmed[0] == '{' || trimmed[0] == '[' {
		if parsed, parseErr := decodeJSONValue(trimmed); parseErr == nil {
			return map[string]any{"format": "json", "data": parsed, "empty": false}, nil
		}
	}
	text, _ := truncateUTF8(string(response.body), 2*1024*1024)
	return map[string]any{"format": "text", "text": text, "empty": false}, nil
}

func (c *plumeClient) status(ctx context.Context) (any, error) {
	result := map[string]any{
		"baseUrl":    c.cfg.baseURL,
		"pathPrefix": c.prefixForDisplay(),
		"readOnly":   c.cfg.readOnly,
		"username":   c.cfg.username,
	}
	response, err := c.postJSON(ctx, "/getRunModel", nil, nil)
	if err != nil {
		return nil, err
	}
	value, err := decodeFlexibleJSON(response.body)
	if err != nil {
		// Some deployments return START_MODEL as bare text such as "redis".
		result["runModel"] = parseLooseLabel(response.body)
	} else {
		result["runModel"] = strings.TrimSpace(stringValueOrSprint(value))
	}
	result["pathPrefix"] = c.prefixForDisplay()

	warnings := make([]string, 0)
	queueResponse, queueErr := c.postJSON(ctx, "/getQueueCounts", nil, nil)
	if queueErr != nil {
		warnings = append(warnings, "Queue statistics are unavailable: "+queueErr.Error())
		result["queueAvailable"] = false
	} else {
		queueValue, parseErr := decodeFlexibleJSON(queueResponse.body)
		queue, ok := queueValue.(map[string]any)
		if parseErr != nil || !ok {
			warnings = append(warnings, "Queue statistics response was not recognized")
			result["queueAvailable"] = false
		} else {
			result["queueAvailable"] = true
			if runSize, exists := queue["runSize"]; exists {
				result["runSize"] = runSize
			} else {
				result["runSize"] = int64(0)
			}
			if traceSize, exists := queue["traceSize"]; exists {
				result["traceSize"] = traceSize
			} else {
				result["traceSize"] = int64(0)
			}
		}
	}
	result["warnings"] = warnings
	return result, nil
}

func (c *plumeClient) alarmSave(ctx context.Context, values map[string]any) (any, error) {
	if c.cfg.readOnly {
		return nil, errReadOnly
	}
	c.alarmMu.Lock()
	defer c.alarmMu.Unlock()
	id := strings.TrimSpace(stringValue(values["id"]))
	if id != "" {
		if pluginError := validateFilterText(id, 256, "id"); pluginError != nil {
			return nil, paramError(pluginError)
		}
	}

	response, err := c.postJSON(ctx, "/getWarningRuleList", nil, nil)
	if err != nil {
		return nil, err
	}
	value, err := decodeFlexibleJSON(response.body)
	if err != nil {
		return nil, fmt.Errorf("PlumeLog returned an unexpected alert rule response")
	}
	rules, redisMissing, err := normalizeRules(value)
	if err != nil {
		return nil, err
	}
	if redisMissing {
		return nil, errors.New("PlumeLog server has no Redis client; alert rules are unavailable")
	}

	var rule map[string]any
	created := id == ""
	if id == "" {
		id = strconv.FormatInt(time.Now().UnixMilli(), 10)
		rule = map[string]any{}
	} else {
		for _, item := range rules {
			candidate, ok := item.(map[string]any)
			if ok && stringValueOrSprint(candidate["id"]) == id {
				rule = cloneMap(candidate)
				delete(rule, "id")
				break
			}
		}
		if rule == nil {
			return nil, fmt.Errorf("Alert rule not found: %s", id)
		}
	}

	stringLimits := map[string]int{
		"appName": 256, "env": 128, "appCategory": 128, "className": 512, "receiver": 256, "webhookUrl": 1024,
	}
	for _, field := range []string{"appName", "env", "appCategory", "className", "receiver", "webhookUrl"} {
		raw, exists := values[field]
		if !exists || raw == nil {
			continue
		}
		text, ok := raw.(string)
		if !ok {
			return nil, paramError(invalidParams(field + " must be a string"))
		}
		text = strings.TrimSpace(text)
		if pluginError := validateFilterText(text, stringLimits[field], field); pluginError != nil {
			return nil, paramError(pluginError)
		}
		rule[field] = text
	}
	if appName, _ := rule["appName"].(string); strings.TrimSpace(appName) == "" {
		return nil, paramError(invalidParams("appName is required"))
	}
	if webhook, _ := rule["webhookUrl"].(string); webhook != "" {
		parsed, parseErr := url.Parse(webhook)
		if parseErr != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return nil, paramError(invalidParams("webhookUrl must be an http(s) URL"))
		}
	}

	intDefaults := map[string]int64{"errorCount": 1, "time": 10, "status": 1, "hookServe": 1}
	for _, field := range []string{"errorCount", "time", "status", "hookServe"} {
		raw, exists := values[field]
		if !exists || raw == nil {
			if created {
				rule[field] = intDefaults[field]
			}
			continue
		}
		number, ok := int64Value(raw)
		if !ok {
			return nil, paramError(invalidParams(field + " must be an integer"))
		}
		switch field {
		case "status":
			if number != 0 && number != 1 {
				return nil, paramError(invalidParams("status must be 0 or 1"))
			}
		case "hookServe":
			if number < 1 || number > 3 {
				return nil, paramError(invalidParams("hookServe must be 1 (DingTalk), 2 (WeCom), or 3 (Feishu)"))
			}
		default:
			if number < 0 || number > 1000000000 {
				return nil, paramError(invalidParams(field + " must be between 0 and 1000000000"))
			}
		}
		rule[field] = number
	}

	query := url.Values{}
	query.Set("id", id)
	saveResponse, err := c.postJSON(ctx, "/saveWarningRuleList", query, rule)
	if err != nil {
		return nil, err
	}
	if err := ensureMutationSucceeded(saveResponse.body); err != nil {
		return nil, err
	}
	return map[string]any{"success": true, "id": id, "created": created}, nil
}
