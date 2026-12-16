package main

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	dbxpluginsdk "github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk"
)

const (
	queryTimeout    = 55 * time.Second
	defaultBaseURL  = "http://127.0.0.1:8891"
	defaultTimeout  = 15 * time.Second
	maxStringLength = 32768
)

func invalidParams(message string) *dbxpluginsdk.PluginError {
	return dbxpluginsdk.NewError(-32602, message)
}

func remoteError(message string) *dbxpluginsdk.PluginError {
	return dbxpluginsdk.NewError(-32010, message)
}

type requestError struct {
	pluginError *dbxpluginsdk.PluginError
}

func (e *requestError) Error() string {
	return e.pluginError.Message
}

// paramError carries an invalid-params PluginError through operations that
// return plain Go errors so withClient can preserve its JSON-RPC error code.
func paramError(pluginError *dbxpluginsdk.PluginError) error {
	if pluginError == nil {
		return nil
	}
	return &requestError{pluginError: pluginError}
}

func requestContext(timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout < time.Second {
		timeout = time.Second
	}
	return context.WithTimeout(context.Background(), timeout)
}

func stringValue(value any) string {
	result, _ := value.(string)
	return result
}

func boolValue(value any) bool {
	result, _ := value.(bool)
	return result
}

func boolValueOr(value any, fallback bool) bool {
	if result, ok := value.(bool); ok {
		return result
	}
	return fallback
}

func int64Value(value any) (int64, bool) {
	switch typed := value.(type) {
	case json.Number:
		if n, err := typed.Int64(); err == nil {
			return n, true
		}
		if f, err := typed.Float64(); err == nil {
			return int64(f), true
		}
	case float64:
		return int64(typed), true
	case float32:
		return int64(typed), true
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case string:
		if strings.TrimSpace(typed) == "" {
			return 0, false
		}
		n, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		if err == nil {
			return n, true
		}
	}
	return 0, false
}

func intValueOr(value any, fallback int) int {
	if n, ok := int64Value(value); ok {
		return int(n)
	}
	return fallback
}

func requireConnectionID(values map[string]any) (string, *dbxpluginsdk.PluginError) {
	connectionID := strings.TrimSpace(stringValue(values["connectionId"]))
	if connectionID == "" {
		if connection, ok := values["connection"].(map[string]any); ok {
			connectionID = strings.TrimSpace(stringValue(connection["id"]))
		}
	}
	if connectionID == "" {
		return "", invalidParams("Missing connection id")
	}
	return connectionID, nil
}

func requireProvider(values map[string]any) *dbxpluginsdk.PluginError {
	provider, _ := values["provider"].(map[string]any)
	if stringValue(provider["id"]) != connectionProviderID || stringValue(provider["databaseType"]) != connectionDatabaseType {
		return invalidParams("Unknown PlumeLog connection provider")
	}
	return nil
}

func trimmedStringParam(values map[string]any, key string, maxLength int, label string) (string, *dbxpluginsdk.PluginError) {
	raw, exists := values[key]
	if !exists || raw == nil {
		return "", nil
	}
	value, ok := raw.(string)
	if !ok {
		return "", invalidParams("Invalid " + label + ": expected a string")
	}
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) > maxLength {
		return "", invalidParams(label + " is too long")
	}
	for _, r := range value {
		if r == '\x00' || (r < 0x20 && r != '\t' && r != '\n' && r != '\r') {
			return "", invalidParams(label + " contains unsupported control characters")
		}
	}
	return value, nil
}

func requiredStringParam(values map[string]any, key string, maxLength int, label string) (string, *dbxpluginsdk.PluginError) {
	value, pluginError := trimmedStringParam(values, key, maxLength, label)
	if pluginError != nil {
		return "", pluginError
	}
	if value == "" {
		return "", invalidParams(label + " is required")
	}
	return value, nil
}

func trimInvisible(value string) string {
	return strings.TrimFunc(strings.TrimSpace(value), func(r rune) bool {
		return unicode.IsSpace(r) || r == '\u200b' || r == '\ufeff'
	})
}

// truncateUTF8 cuts value to at most maxBytes without splitting a UTF-8 rune.
func truncateUTF8(value string, maxBytes int) (string, bool) {
	if len(value) <= maxBytes {
		return value, false
	}
	if maxBytes <= 0 {
		return "", true
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return strings.ToValidUTF8(value[:cut], ""), true
}
