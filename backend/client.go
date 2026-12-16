package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"

	dbxpluginsdk "github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk"
)

const (
	maxResponseBytes = 16 * 1024 * 1024
	userAgent        = "dbx-plugin-plumelog/" + pluginVersion
)

type connectionConfig struct {
	id             string
	baseURL        string
	pathPrefixMode string // "auto", "root", or "plumelog"
	username       string
	password       string
	connectTimeout time.Duration
	readOnly       bool
}

type plumeRequest struct {
	method string
	path   string
	query  url.Values
	body   []byte
}

type plumeResponse struct {
	statusCode int
	body       []byte
	path       string
}

type plumeClient struct {
	cfg     connectionConfig
	http    *http.Client
	jar     http.CookieJar
	loginMu sync.Mutex
	alarmMu sync.Mutex

	prefixMu       sync.RWMutex
	resolvedPrefix string
	resolved       bool
}

func parseConnectionConfig(values map[string]any) (connectionConfig, *dbxpluginsdk.PluginError) {
	connection, _ := values["connection"].(map[string]any)
	if connection == nil {
		return connectionConfig{}, invalidParams("Missing connection payload")
	}
	configuration := connectionConfig{
		id:       strings.TrimSpace(stringValue(connection["id"])),
		username: strings.TrimSpace(stringValue(connection["username"])),
		readOnly: boolValue(connection["read_only"]) || boolValue(connection["readOnly"]),
	}
	if configuration.id == "" {
		return connectionConfig{}, invalidParams("Missing connection id")
	}

	secrets, _ := connection["connection_secrets"].(map[string]any)
	configuration.password = stringValue(secrets["login_password"])
	if configuration.password == "" {
		configuration.password = stringValue(connection["password"])
	}
	if configuration.password == "null" {
		configuration.password = ""
	}

	external, _ := connection["external_config"].(map[string]any)
	rawBaseURL := trimInvisible(stringValue(external["base_url"]))
	if rawBaseURL == "" {
		rawBaseURL = defaultBaseURL
	}
	normalized, impliedPrefix, err := normalizeBaseURL(rawBaseURL)
	if err != nil {
		return connectionConfig{}, invalidParams(err.Error())
	}
	configuration.baseURL = normalized

	prefixMode := strings.ToLower(strings.TrimSpace(stringValue(external["path_prefix"])))
	switch prefixMode {
	case "", "auto":
		configuration.pathPrefixMode = "auto"
	case "root", "/":
		configuration.pathPrefixMode = "root"
	case "plumelog", "/plumelog":
		configuration.pathPrefixMode = "plumelog"
	default:
		return connectionConfig{}, invalidParams("path_prefix must be auto, root, or plumelog")
	}
	if impliedPrefix == "/plumelog" {
		configuration.pathPrefixMode = "plumelog"
	}

	timeoutSeconds := int64(defaultTimeout / time.Second)
	if rawSeconds, ok := int64Value(external["connect_timeout_secs"]); ok && rawSeconds > 0 {
		timeoutSeconds = rawSeconds
	}
	if timeoutSeconds < 1 {
		timeoutSeconds = 1
	}
	if timeoutSeconds > 120 {
		timeoutSeconds = 120
	}
	configuration.connectTimeout = time.Duration(timeoutSeconds) * time.Second
	return configuration, nil
}

func normalizeBaseURL(raw string) (baseURL string, impliedPrefix string, err error) {
	raw = trimInvisible(raw)
	if raw == "" {
		return "", "", fmt.Errorf("PlumeLog base URL is required")
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	parsed, parseErr := url.Parse(raw)
	if parseErr != nil {
		return "", "", fmt.Errorf("PlumeLog base URL is invalid: %v", parseErr)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", "", fmt.Errorf("PlumeLog base URL must use http or https")
	}
	if parsed.Host == "" {
		return "", "", fmt.Errorf("PlumeLog base URL is missing a host")
	}
	if parsed.User != nil {
		return "", "", fmt.Errorf("PlumeLog base URL must not contain credentials")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", "", fmt.Errorf("PlumeLog base URL must not contain a query or fragment")
	}
	path := strings.TrimRight(parsed.Path, "/")
	if strings.EqualFold(path, "/plumelog") {
		impliedPrefix = "/plumelog"
		path = ""
	}
	parsed.Path = path
	parsed.RawPath = ""
	return strings.TrimRight(parsed.String(), "/"), impliedPrefix, nil
}

func newPlumeClient(configuration connectionConfig) (*plumeClient, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, fmt.Errorf("could not initialize PlumeLog session store: %v", err)
	}
	return &plumeClient{
		cfg:  configuration,
		jar:  jar,
		http: &http.Client{Jar: jar, Timeout: queryTimeout},
	}, nil
}

// connectTimeout reserves a small margin below the host's lifecycle RPC
// deadline, which mirrors connect_timeout_secs.
func (c *plumeClient) connectTimeout() time.Duration {
	timeout := c.cfg.connectTimeout
	if timeout > 2*time.Second {
		return timeout - time.Second
	}
	return timeout
}

func (c *plumeClient) prefixCandidates() []string {
	switch c.cfg.pathPrefixMode {
	case "root":
		return []string{""}
	case "plumelog":
		return []string{"/plumelog"}
	default:
		c.prefixMu.RLock()
		resolved := c.resolved
		prefix := c.resolvedPrefix
		c.prefixMu.RUnlock()
		if resolved {
			return []string{prefix}
		}
		return []string{"", "/plumelog"}
	}
}

func (c *plumeClient) rememberPrefix(prefix string) {
	if c.cfg.pathPrefixMode != "auto" {
		return
	}
	c.prefixMu.Lock()
	c.resolvedPrefix = prefix
	c.resolved = true
	c.prefixMu.Unlock()
}

func (c *plumeClient) prefixForDisplay() string {
	c.prefixMu.RLock()
	resolved := c.resolved
	prefix := c.resolvedPrefix
	c.prefixMu.RUnlock()
	if resolved {
		if prefix == "" {
			return "/"
		}
		return prefix
	}
	switch c.cfg.pathPrefixMode {
	case "root":
		return "/"
	case "plumelog":
		return "/plumelog"
	default:
		return "auto"
	}
}

func joinURL(base string, prefix string, path string, query url.Values) string {
	base = strings.TrimRight(base, "/")
	if path == "" {
		path = "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if prefix != "" {
		prefix = "/" + strings.Trim(prefix, "/")
	}
	raw := base + prefix + path
	if len(query) > 0 {
		raw += "?" + query.Encode()
	}
	return raw
}

func (c *plumeClient) doOnce(ctx context.Context, request plumeRequest) (plumeResponse, error) {
	method := strings.ToUpper(strings.TrimSpace(request.method))
	if method == "" {
		method = http.MethodPost
	}
	var last plumeResponse
	candidates := c.prefixCandidates()
	for index, prefix := range candidates {
		rawURL := joinURL(c.cfg.baseURL, prefix, request.path, request.query)
		var bodyReader io.Reader
		if len(request.body) > 0 {
			bodyReader = bytes.NewReader(request.body)
		}
		httpRequest, err := http.NewRequestWithContext(ctx, method, rawURL, bodyReader)
		if err != nil {
			return plumeResponse{}, fmt.Errorf("could not build PlumeLog request: %v", err)
		}
		httpRequest.Header.Set("Accept", "application/json, text/plain, */*")
		httpRequest.Header.Set("User-Agent", userAgent)
		if len(request.body) > 0 {
			httpRequest.Header.Set("Content-Type", "application/json")
		}
		httpResponse, err := c.http.Do(httpRequest)
		if err != nil {
			if ctx.Err() == context.DeadlineExceeded {
				return plumeResponse{}, fmt.Errorf("PlumeLog request timed out")
			}
			return plumeResponse{}, fmt.Errorf("could not reach PlumeLog: %v", sanitizeNetworkError(err))
		}
		body, readErr := io.ReadAll(io.LimitReader(httpResponse.Body, maxResponseBytes+1))
		_ = httpResponse.Body.Close()
		if readErr != nil {
			return plumeResponse{}, fmt.Errorf("could not read PlumeLog response: %v", readErr)
		}
		if len(body) > maxResponseBytes {
			return plumeResponse{}, fmt.Errorf("PlumeLog response is too large")
		}
		last = plumeResponse{statusCode: httpResponse.StatusCode, body: body, path: request.path}
		htmlResponse := httpResponse.StatusCode == http.StatusOK && looksLikeHTML(body)
		if (httpResponse.StatusCode == http.StatusNotFound || htmlResponse) && index < len(candidates)-1 {
			continue
		}
		if httpResponse.StatusCode != http.StatusNotFound && !htmlResponse {
			c.rememberPrefix(prefix)
		}
		return last, nil
	}
	return last, nil
}

func looksLikeHTML(body []byte) bool {
	trimmed := bytes.TrimSpace(body)
	return len(trimmed) > 0 && trimmed[0] == '<'
}

func sanitizeNetworkError(err error) string {
	if urlError, ok := err.(*url.Error); ok && urlError.Err != nil {
		return urlError.Err.Error()
	}
	return err.Error()
}

func resultCode(body []byte) (int, bool) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return 0, false
	}
	var probe struct {
		Code json.RawMessage `json:"code"`
	}
	if err := json.Unmarshal(trimmed, &probe); err != nil || len(bytes.TrimSpace(probe.Code)) == 0 {
		return 0, false
	}
	raw := bytes.TrimSpace(probe.Code)
	if len(raw) > 0 && raw[0] == '"' {
		var text string
		if err := json.Unmarshal(raw, &text); err == nil {
			if n, ok := int64Value(text); ok {
				return int(n), true
			}
		}
		return 0, false
	}
	if n, ok := int64Value(json.Number(string(raw))); ok {
		return int(n), true
	}
	return 0, false
}

func resultMessage(body []byte) string {
	var probe struct {
		Message string `json:"message"`
		Msg     string `json:"msg"`
	}
	if err := json.Unmarshal(body, &probe); err != nil {
		return ""
	}
	message := strings.TrimSpace(probe.Message)
	if message == "" {
		message = strings.TrimSpace(probe.Msg)
	}
	if len(message) > 200 {
		message = message[:200] + "…"
	}
	return message
}

func isUnauthorized(response plumeResponse) bool {
	if response.statusCode == http.StatusUnauthorized {
		return true
	}
	code, ok := resultCode(response.body)
	return ok && code == http.StatusUnauthorized
}

func isLoginPath(path string) bool {
	normalized := strings.TrimRight(path, "/")
	return normalized == "/login" || strings.HasSuffix(normalized, "/login")
}

func (c *plumeClient) login(ctx context.Context) error {
	c.loginMu.Lock()
	defer c.loginMu.Unlock()

	payload, _ := json.Marshal(map[string]string{
		"username": c.cfg.username,
		"password": c.cfg.password,
	})
	response, err := c.doOnce(ctx, plumeRequest{method: http.MethodPost, path: "/login", body: payload})
	if err != nil {
		return err
	}
	code, hasCode := resultCode(response.body)
	if response.statusCode >= 500 {
		return fmt.Errorf("PlumeLog login failed: server returned HTTP %d", response.statusCode)
	}
	if hasCode && code == 402 {
		if c.cfg.username == "" && c.cfg.password == "" {
			return fmt.Errorf("PlumeLog requires login: configure username and password")
		}
		return fmt.Errorf("PlumeLog login failed: invalid username or password (402)")
	}
	if hasCode && code >= 400 {
		message := resultMessage(response.body)
		if message != "" {
			return fmt.Errorf("PlumeLog login failed (code %d): %s", code, message)
		}
		return fmt.Errorf("PlumeLog login failed (code %d)", code)
	}
	if response.statusCode >= 400 {
		if response.statusCode == http.StatusNotFound {
			return fmt.Errorf("PlumeLog login endpoint was not found (HTTP 404); check the base URL and path prefix")
		}
		return fmt.Errorf("PlumeLog login failed: HTTP %d", response.statusCode)
	}
	return nil
}

func evaluateResponse(response plumeResponse) error {
	if response.statusCode >= 400 {
		message := resultMessage(response.body)
		switch response.statusCode {
		case http.StatusUnauthorized:
			return fmt.Errorf("PlumeLog authentication required (HTTP 401); check username and password")
		case http.StatusNotFound:
			return fmt.Errorf("PlumeLog endpoint %s was not found (HTTP 404); check the base URL and path prefix", response.path)
		default:
			if message != "" {
				return fmt.Errorf("PlumeLog returned HTTP %d: %s", response.statusCode, message)
			}
			return fmt.Errorf("PlumeLog returned HTTP %d", response.statusCode)
		}
	}
	if code, ok := resultCode(response.body); ok && code >= 400 {
		message := resultMessage(response.body)
		switch code {
		case http.StatusUnauthorized:
			return fmt.Errorf("PlumeLog authentication required (401); check username and password")
		case 402:
			return fmt.Errorf("PlumeLog login failed: invalid username or password (402)")
		default:
			if message != "" {
				return fmt.Errorf("PlumeLog returned code %d: %s", code, message)
			}
			return fmt.Errorf("PlumeLog returned code %d", code)
		}
	}
	trimmed := bytes.TrimSpace(response.body)
	if len(trimmed) > 0 && trimmed[0] == '<' {
		return fmt.Errorf("PlumeLog returned HTML instead of JSON; check the base URL and path prefix")
	}
	return nil
}

func (c *plumeClient) call(ctx context.Context, method string, path string, query url.Values, body []byte) (plumeResponse, error) {
	request := plumeRequest{method: method, path: path, query: query, body: body}
	response, err := c.doOnce(ctx, request)
	if err != nil {
		return response, err
	}
	if isUnauthorized(response) && !isLoginPath(path) {
		if err := c.login(ctx); err != nil {
			return response, err
		}
		response, err = c.doOnce(ctx, request)
		if err != nil {
			return response, err
		}
		if isUnauthorized(response) {
			return response, fmt.Errorf("PlumeLog authentication failed (401) after login")
		}
	}
	if err := evaluateResponse(response); err != nil {
		return response, err
	}
	return response, nil
}

func (c *plumeClient) postJSON(ctx context.Context, path string, query url.Values, payload any) (plumeResponse, error) {
	var body []byte
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return plumeResponse{}, fmt.Errorf("could not encode PlumeLog request: %v", err)
		}
		body = encoded
	}
	return c.call(ctx, http.MethodPost, path, query, body)
}

func (c *plumeClient) checkConnection(ctx context.Context) (string, error) {
	response, err := c.postJSON(ctx, "/getRunModel", nil, nil)
	if err != nil {
		return "", err
	}
	return parseLooseLabel(response.body), nil
}

// parseLooseLabel reads a small value endpoint such as /getRunModel. Older
// PlumeLog builds serialize START_MODEL as a JSON string ("redis"), while
// some deployments return the bare text (redis); accept both.
func parseLooseLabel(body []byte) string {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return ""
	}
	value, err := decodeFlexibleJSON(trimmed)
	if err != nil {
		text, _ := truncateUTF8(strings.TrimSpace(string(trimmed)), 120)
		return text
	}
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(typed)
	default:
		encoded, _ := json.Marshal(typed)
		text, _ := truncateUTF8(string(encoded), 120)
		return text
	}
}

// decodeFlexibleJSON decodes JSON and unwraps legacy endpoints that return a
// JSON string containing another JSON document.
func decodeFlexibleJSON(body []byte) (any, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, nil
	}
	value, err := decodeJSONValue(trimmed)
	if err != nil {
		return nil, err
	}
	for depth := 0; depth < 2; depth++ {
		text, ok := value.(string)
		if !ok {
			break
		}
		inner := strings.TrimSpace(text)
		if inner == "" {
			return nil, nil
		}
		if inner[0] != '{' && inner[0] != '[' && inner[0] != '"' {
			break
		}
		nested, nestedErr := decodeJSONValue([]byte(inner))
		if nestedErr != nil {
			break
		}
		value = nested
	}
	return value, nil
}

func decodeJSONValue(body []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	return value, nil
}
