package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testLifecyclePayload(baseURL, username, password, prefix string) map[string]any {
	return map[string]any{
		"provider": map[string]any{"id": connectionProviderID, "databaseType": connectionDatabaseType},
		"connection": map[string]any{
			"id":       "conn-1",
			"name":     "Test PlumeLog",
			"username": username,
			"connection_secrets": map[string]any{
				"login_password": password,
			},
			"external_config": map[string]any{
				"base_url":             baseURL,
				"path_prefix":          prefix,
				"connect_timeout_secs": json.Number("5"),
			},
		},
	}
}

func TestNormalizeBaseURL(t *testing.T) {
	base, implied, err := normalizeBaseURL("http://127.0.0.1:8891/")
	if err != nil || base != "http://127.0.0.1:8891" || implied != "" {
		t.Fatalf("base=%q implied=%q err=%v", base, implied, err)
	}
	base, implied, err = normalizeBaseURL("plumelog.internal:8891")
	if err != nil || base != "http://plumelog.internal:8891" || implied != "" {
		t.Fatalf("schemeless base=%q implied=%q err=%v", base, implied, err)
	}
	base, implied, err = normalizeBaseURL("https://example.com/plumelog/")
	if err != nil || base != "https://example.com" || implied != "/plumelog" {
		t.Fatalf("plumelog suffix base=%q implied=%q err=%v", base, implied, err)
	}
	for _, invalid := range []string{"ftp://example.com", "http://user:pass@example.com", "http://example.com?x=1", "http://"} {
		if _, _, err := normalizeBaseURL(invalid); err == nil {
			t.Fatalf("expected %q to be rejected", invalid)
		}
	}
}

func TestParseConnectionConfig(t *testing.T) {
	values := testLifecyclePayload("http://plumelog.test:8891/plumelog", "admin", "secret", "auto")
	configuration, pluginError := parseConnectionConfig(values)
	if pluginError != nil {
		t.Fatalf("unexpected error: %v", pluginError.Message)
	}
	if configuration.baseURL != "http://plumelog.test:8891" {
		t.Fatalf("baseURL=%q", configuration.baseURL)
	}
	if configuration.pathPrefixMode != "plumelog" {
		t.Fatalf("pathPrefixMode=%q", configuration.pathPrefixMode)
	}
	if configuration.username != "admin" || configuration.password != "secret" {
		t.Fatalf("credentials not parsed")
	}
	if configuration.connectTimeout != 5*time.Second {
		t.Fatalf("timeout=%v", configuration.connectTimeout)
	}

	values["connection"].(map[string]any)["external_config"].(map[string]any)["path_prefix"] = "bad"
	if _, pluginError := parseConnectionConfig(values); pluginError == nil {
		t.Fatal("expected invalid path prefix to fail")
	}
}

func newAuthServer(t *testing.T, loginPath string, expectedUser, expectedPass string) (*httptest.Server, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	var logins, probes atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		expectedPrefix := ""
		if loginPath == "/plumelog/login" {
			expectedPrefix = "/plumelog"
		}
		if path == loginPath {
			logins.Add(1)
			if r.Method != http.MethodPost {
				http.Error(w, "method", http.StatusMethodNotAllowed)
				return
			}
			body, _ := io.ReadAll(r.Body)
			var credentials map[string]string
			_ = json.Unmarshal(body, &credentials)
			if expectedUser != "" || expectedPass != "" {
				if credentials["username"] != expectedUser || credentials["password"] != expectedPass {
					_, _ = io.WriteString(w, `{"code":402,"message":"invalid login"}`)
					return
				}
			}
			http.SetCookie(w, &http.Cookie{Name: "JSESSIONID", Value: "session-ok", Path: "/"})
			_, _ = io.WriteString(w, `{"code":200}`)
			return
		}
		if path == expectedPrefix+"/getRunModel" {
			probes.Add(1)
			cookie, err := r.Cookie("JSESSIONID")
			if err != nil || cookie.Value != "session-ok" {
				_, _ = io.WriteString(w, "{\"code\":401}")
				return
			}
			_, _ = io.WriteString(w, `"redis"`)
			return
		}
		http.NotFound(w, r)
	})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server, &logins, &probes
}

func TestConnectionAutoLoginAndSessionReuse(t *testing.T) {
	server, logins, probes := newAuthServer(t, "/login", "admin", "secret")
	values := testLifecyclePayload(server.URL, "admin", "secret", "auto")
	configuration, pluginError := parseConnectionConfig(values)
	if pluginError != nil {
		t.Fatalf("parse error: %v", pluginError.Message)
	}
	client, err := newPlumeClient(configuration)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	runModel, err := client.checkConnection(ctx)
	if err != nil {
		t.Fatalf("checkConnection: %v", err)
	}
	if runModel != "redis" {
		t.Fatalf("runModel=%q", runModel)
	}
	if logins.Load() != 1 || probes.Load() != 2 {
		t.Fatalf("logins=%d probes=%d", logins.Load(), probes.Load())
	}
	if _, err := client.checkConnection(ctx); err != nil {
		t.Fatalf("second checkConnection: %v", err)
	}
	if logins.Load() != 1 {
		t.Fatalf("session was not reused; logins=%d", logins.Load())
	}
}

func TestConnectionWrongCredentialsAndMissingCredentials(t *testing.T) {
	server, _, _ := newAuthServer(t, "/login", "admin", "secret")
	values := testLifecyclePayload(server.URL, "admin", "wrong", "auto")
	configuration, _ := parseConnectionConfig(values)
	client, _ := newPlumeClient(configuration)
	_, err := client.checkConnection(context.Background())
	if err == nil || !strings.Contains(err.Error(), "invalid username or password") {
		t.Fatalf("unexpected error: %v", err)
	}

	values = testLifecyclePayload(server.URL, "", "", "auto")
	configuration, _ = parseConnectionConfig(values)
	client, _ = newPlumeClient(configuration)
	_, err = client.checkConnection(context.Background())
	if err == nil || !strings.Contains(err.Error(), "requires login") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestConnectionPathPrefixFallback(t *testing.T) {
	server, _, _ := newAuthServer(t, "/plumelog/login", "", "")
	// Open server: empty credentials succeed because loginPath accepts anything.
	values := testLifecyclePayload(server.URL, "admin", "secret", "auto")
	configuration, _ := parseConnectionConfig(values)
	client, _ := newPlumeClient(configuration)
	runModel, err := client.checkConnection(context.Background())
	if err != nil {
		t.Fatalf("checkConnection: %v", err)
	}
	if runModel != "redis" {
		t.Fatalf("runModel=%q", runModel)
	}
	if got := client.prefixForDisplay(); got != "/plumelog" {
		t.Fatalf("resolved prefix=%q", got)
	}
}

func TestJoinURLAndPrefixCandidates(t *testing.T) {
	client := &plumeClient{cfg: connectionConfig{baseURL: "http://example.com/base", pathPrefixMode: "auto"}}
	if got := joinURL(client.cfg.baseURL, "/plumelog", "/clientQuery", nil); got != "http://example.com/base/plumelog/clientQuery" {
		t.Fatalf("joinURL=%q", got)
	}
	if candidates := client.prefixCandidates(); len(candidates) != 2 || candidates[0] != "" || candidates[1] != "/plumelog" {
		t.Fatalf("candidates=%v", candidates)
	}
	client.rememberPrefix("/plumelog")
	if candidates := client.prefixCandidates(); len(candidates) != 1 || candidates[0] != "/plumelog" {
		t.Fatalf("resolved candidates=%v", candidates)
	}
}

func TestResultCode(t *testing.T) {
	cases := []struct {
		body string
		code int
		ok   bool
	}{
		{`{"code":401}`, 401, true},
		{`{"code":"402"}`, 402, true},
		{`{"code":200.0}`, 200, true},
		{`{"hits":{}}`, 0, false},
		{`"redis"`, 0, false},
		{`<html>`, 0, false},
	}
	for _, testCase := range cases {
		code, ok := resultCode([]byte(testCase.body))
		if code != testCase.code || ok != testCase.ok {
			t.Fatalf("body=%s got code=%d ok=%v, want %d %v", testCase.body, code, ok, testCase.code, testCase.ok)
		}
	}
}

func TestDecodeFlexibleJSONUnwrapsDoubleEncoded(t *testing.T) {
	value, err := decodeFlexibleJSON([]byte(`"[\"a\",\"b\"]"`))
	if err != nil {
		t.Fatal(err)
	}
	list, ok := value.([]any)
	if !ok || len(list) != 2 || fmt.Sprint(list[0]) != "a" {
		t.Fatalf("unexpected value: %#v", value)
	}
	value, err = decodeFlexibleJSON([]byte(`"redis"`))
	if err != nil || value != "redis" {
		t.Fatalf("unexpected run model value: %#v err=%v", value, err)
	}
}

func TestConnectionAcceptsPlainTextRunModel(t *testing.T) {
	var logins, probes int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			logins++
			http.SetCookie(w, &http.Cookie{Name: "JSESSIONID", Value: "ok", Path: "/"})
			_, _ = io.WriteString(w, "{\"code\":null}")
		case "/getRunModel":
			probes++
			if cookie, err := r.Cookie("JSESSIONID"); err != nil || cookie.Value != "ok" {
				_, _ = io.WriteString(w, "{\"code\":401}")
				return
			}
			w.Header().Set("Content-Type", "text/plain;charset=utf-8")
			_, _ = io.WriteString(w, "redis")
		case "/getQueueCounts":
			if cookie, err := r.Cookie("JSESSIONID"); err != nil || cookie.Value != "ok" {
				_, _ = io.WriteString(w, "{\"code\":401}")
				return
			}
			_, _ = io.WriteString(w, `{"runSize":3,"traceSize":0}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	values := testLifecyclePayload(server.URL, "plumelog", "secret", "auto")
	configuration, pluginError := parseConnectionConfig(values)
	if pluginError != nil {
		t.Fatalf("parse config: %v", pluginError.Message)
	}
	client, err := newPlumeClient(configuration)
	if err != nil {
		t.Fatal(err)
	}
	runModel, err := client.checkConnection(context.Background())
	if err != nil {
		t.Fatalf("checkConnection: %v", err)
	}
	if runModel != "redis" {
		t.Fatalf("runModel=%q", runModel)
	}
	status, err := client.status(context.Background())
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	payload := status.(map[string]any)
	if payload["runModel"] != "redis" {
		t.Fatalf("status runModel=%v", payload["runModel"])
	}
	if fmt.Sprint(payload["runSize"]) != "3" || fmt.Sprint(payload["traceSize"]) != "0" {
		t.Fatalf("status queue=%v/%v", payload["runSize"], payload["traceSize"])
	}
	if logins != 1 {
		t.Fatalf("logins=%d", logins)
	}
	if probes < 3 {
		t.Fatalf("probes=%d", probes)
	}
}

func TestConnectionSkipsHTMLRootForPlumelogPrefix(t *testing.T) {
	var loginCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/plumelog/login" {
			loginCalls++
			http.SetCookie(w, &http.Cookie{Name: "JSESSIONID", Value: "plume", Path: "/"})
			_, _ = io.WriteString(w, "{\"code\":null}")
			return
		}
		if r.URL.Path == "/plumelog/getRunModel" {
			if cookie, err := r.Cookie("JSESSIONID"); err != nil || cookie.Value != "plume" {
				_, _ = io.WriteString(w, "{\"code\":401}")
				return
			}
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, "redis")
			return
		}
		// The root path serves an unrelated SPA page for every route.
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html><body>other app</body></html>")
	}))
	defer server.Close()

	values := testLifecyclePayload(server.URL, "plume", "secret", "auto")
	configuration, pluginError := parseConnectionConfig(values)
	if pluginError != nil {
		t.Fatalf("parse config: %v", pluginError.Message)
	}
	client, err := newPlumeClient(configuration)
	if err != nil {
		t.Fatal(err)
	}
	runModel, err := client.checkConnection(context.Background())
	if err != nil {
		t.Fatalf("checkConnection: %v", err)
	}
	if runModel != "redis" {
		t.Fatalf("runModel=%q", runModel)
	}
	if loginCalls != 1 {
		t.Fatalf("loginCalls=%d", loginCalls)
	}
	if got := client.prefixForDisplay(); got != "/plumelog" {
		t.Fatalf("resolved prefix=%q", got)
	}
}
