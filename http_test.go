package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func setupTestUmamiServer() *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/auth/login", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"token":"test-token"}`)
	})
	mux.HandleFunc("/api/websites", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"data":[]}`)
	})
	return httptest.NewServer(mux)
}

func initializeRequest(umamiURL string) *http.Request {
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize"}`
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("X-Umami-Host", umamiURL)
	req.Header.Set("X-Umami-Username", "admin")
	req.Header.Set("X-Umami-Password", "pass")
	return req
}

func initializeSession(
	t *testing.T, handler *HTTPHandler, umamiURL string,
) string {
	t.Helper()
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, initializeRequest(umamiURL))

	if w.Code != http.StatusOK {
		t.Fatalf("initialize returned %d: %s", w.Code, w.Body.String())
	}

	sessionID := w.Header().Get("Mcp-Session-Id")
	if sessionID == "" {
		t.Fatal("No Mcp-Session-Id in response")
	}
	return sessionID
}

func TestHTTP_Initialize(t *testing.T) {
	umami := setupTestUmamiServer()
	defer umami.Close()

	handler := NewHTTPHandler(nil, 0)
	_ = initializeSession(t, handler, umami.URL)

	w := httptest.NewRecorder()
	initBody := `{"jsonrpc":"2.0","id":1,"method":"initialize"}`
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(initBody))
	req.Header.Set("X-Umami-Host", umami.URL)
	req.Header.Set("X-Umami-Username", "admin")
	req.Header.Set("X-Umami-Password", "pass")
	handler.ServeHTTP(w, req)

	var resp Response
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	if resp.Error != nil {
		t.Errorf("Expected no error, got: %v", resp.Error)
	}

	result, ok := resp.Result.(map[string]any)
	if !ok {
		t.Fatal("Result is not a map")
	}
	if result["protocolVersion"] != "2025-03-26" {
		t.Errorf("Wrong protocol version: %v", result["protocolVersion"])
	}
}

func TestHTTP_InitializeQueryParamFallback(t *testing.T) {
	umami := setupTestUmamiServer()
	defer umami.Close()

	handler := NewHTTPHandler(nil, 0)
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize"}`
	url := "/mcp?umamiHost=" + umami.URL + "&umamiUsername=admin&umamiPassword=pass"
	req := httptest.NewRequest(http.MethodPost, url, strings.NewReader(body))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Mcp-Session-Id") == "" {
		t.Fatal("No Mcp-Session-Id in response")
	}
}

func TestHTTP_InitializeMissingCredentials(t *testing.T) {
	handler := NewHTTPHandler(nil, 0)
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize"}`
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	var resp Response
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}
	if resp.Error == nil || resp.Error.Code != -32602 {
		t.Errorf("Expected -32602 error, got: %v", resp.Error)
	}
}

func assertUpstreamError(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	var resp Response
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Error == nil || resp.Error.Code != -32603 {
		t.Fatalf("expected an upstream error, got %s", w.Body)
	}
}

func TestHTTP_RejectsEmptyLoginToken(t *testing.T) {
	umami := setupTestUmamiServer()
	defer umami.Close()
	for _, body := range []string{`{"partialToken":"pending"}`, `{"token":""}`, `{"token":"  "}`} {
		t.Run(body, func(t *testing.T) {
			incomplete := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprint(w, body)
			}))
			defer incomplete.Close()
			h := NewHTTPHandler(nil, 1)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, initializeRequest(incomplete.URL))

			assertUpstreamError(t, w)
			if w.Header().Get("Mcp-Session-Id") != "" {
				t.Fatalf("accepted login without a usable token: %s", w.Body)
			}
			_ = initializeSession(t, h, umami.URL)
		})
	}
}

func TestHTTP_UpstreamAuthFailure(t *testing.T) {
	const tool = `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_websites"}}`
	const resource = `{"jsonrpc":"2.0","id":2,"method":"resources/read","params":{"uri":"umami://websites"}}`
	const list = `{"jsonrpc":"2.0","id":3,"method":"tools/list"}`
	for _, tt := range []struct {
		name       string
		body       string
		apiKey     string
		upstream   int
		wantStatus int
	}{
		{"rejected token on tool", tool, "", 401, 404},
		{"rejected token on resource", resource, "", 401, 404},
		{"permission denied", tool, "", 403, 200},
		{"upstream error", tool, "", 500, 200},
		{"API key", tool, "test-key", 401, 200},
	} {
		t.Run(tt.name, func(t *testing.T) {
			umami := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/auth/login" {
					_, _ = fmt.Fprint(w, `{"token":"test-token"}`)
					return
				}
				http.Error(w, "API error 401", tt.upstream)
			}))
			defer umami.Close()
			h := NewHTTPHandler(nil, 1)
			req := initializeRequest(umami.URL)
			req.Header.Set("X-Umami-Api-Key", tt.apiKey)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			id := w.Header().Get("Mcp-Session-Id")
			if id == "" {
				t.Fatalf("initialize failed: %s", w.Body)
			}
			result := sessionPost(h, id, tt.body)
			if result.Code != tt.wantStatus {
				t.Errorf("upstream %d returned HTTP %d, want %d", tt.upstream, result.Code, tt.wantStatus)
			}
			if got := sessionPost(h, id, list).Code; got != tt.wantStatus {
				t.Fatalf("follow-up request returned HTTP %d, want %d", got, tt.wantStatus)
			}
			if tt.wantStatus == http.StatusNotFound {
				_ = initializeSession(t, h, umami.URL)
				return
			}
			assertUpstreamError(t, result)
		})
	}
}

func TestHTTP_InitializeHostMissingScheme(t *testing.T) {
	handler := NewHTTPHandler(nil, 0)
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize"}`
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("X-Umami-Host", "blank.com:8080")
	req.Header.Set("X-Umami-Username", "admin")
	req.Header.Set("X-Umami-Password", "pass")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	var resp Response
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}
	if resp.Error == nil {
		t.Fatal("Expected error, got none")
	}
	if !strings.Contains(resp.Error.Message, "scheme") {
		t.Errorf("Expected scheme-related error, got: %q", resp.Error.Message)
	}
}

func TestHTTP_InitializeHostIsRedactedPlaceholder(t *testing.T) {
	handler := NewHTTPHandler(nil, 0)
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize"}`
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("X-Umami-Host", "**********")
	req.Header.Set("X-Umami-Username", "admin")
	req.Header.Set("X-Umami-Password", "pass")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	var resp Response
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}
	if resp.Error == nil {
		t.Fatal("Expected error, got none")
	}
	if !strings.Contains(resp.Error.Message, "placeholder") {
		t.Errorf("Expected placeholder-related error, got: %q", resp.Error.Message)
	}
}

func TestHTTP_ToolsList(t *testing.T) {
	umami := setupTestUmamiServer()
	defer umami.Close()

	handler := NewHTTPHandler(nil, 0)
	sessionID := initializeSession(t, handler, umami.URL)

	body := `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
	req := httptest.NewRequest(
		http.MethodPost, "/mcp", strings.NewReader(body),
	)
	req.Header.Set("Mcp-Session-Id", sessionID)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("tools/list returned %d", w.Code)
	}

	var resp Response
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}
	if resp.Error != nil {
		t.Fatalf("Unexpected error: %v", resp.Error)
	}
}

func TestHTTP_Notification(t *testing.T) {
	handler := NewHTTPHandler(nil, 0)
	body := `{"jsonrpc":"2.0","method":"notifications/initialized"}`
	req := httptest.NewRequest(
		http.MethodPost, "/mcp", strings.NewReader(body),
	)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusAccepted {
		t.Errorf("Expected 202, got %d", w.Code)
	}
}

func TestHTTP_MissingSessionHeader(t *testing.T) {
	handler := NewHTTPHandler(nil, 0)
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	req := httptest.NewRequest(
		http.MethodPost, "/mcp", strings.NewReader(body),
	)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected 400, got %d", w.Code)
	}
}

func TestHTTP_DeleteSession(t *testing.T) {
	umami := setupTestUmamiServer()
	defer umami.Close()

	handler := NewHTTPHandler(nil, 0)
	sessionID := initializeSession(t, handler, umami.URL)

	req := httptest.NewRequest(http.MethodDelete, "/mcp", http.NoBody)
	req.Header.Set("Mcp-Session-Id", sessionID)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected 200, got %d", w.Code)
	}

	body := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	req2 := httptest.NewRequest(
		http.MethodPost, "/mcp", strings.NewReader(body),
	)
	req2.Header.Set("Mcp-Session-Id", sessionID)
	w2 := httptest.NewRecorder()
	handler.ServeHTTP(w2, req2)

	if w2.Code != http.StatusNotFound {
		t.Errorf("Expected 404 after delete, got %d", w2.Code)
	}
}

func TestHTTP_OptionsPreflight(t *testing.T) {
	handler := NewHTTPHandler(nil, 0)
	req := httptest.NewRequest(http.MethodOptions, "/mcp", http.NoBody)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Errorf("Expected 204, got %d", w.Code)
	}
	if w.Header().Get("Access-Control-Allow-Origin") == "" {
		t.Error("Missing Access-Control-Allow-Origin header")
	}
	if w.Header().Get("Access-Control-Expose-Headers") == "" {
		t.Error("Missing Access-Control-Expose-Headers header")
	}
}

func TestHTTP_ServerCard(t *testing.T) {
	handler := NewHTTPHandler(nil, 0)
	req := httptest.NewRequest(http.MethodGet, "/.well-known/mcp/server-card.json", http.NoBody)
	w := httptest.NewRecorder()
	handler.handleServerCard(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Expected application/json, got %s", ct)
	}

	var card map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &card); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	for _, key := range []string{"serverInfo", "tools", "prompts", "resources"} {
		if _, ok := card[key]; !ok {
			t.Errorf("Missing key %q in server card", key)
		}
	}

	var tools []json.RawMessage
	if err := json.Unmarshal(card["tools"], &tools); err != nil {
		t.Fatalf("Failed to parse tools: %v", err)
	}
	if len(tools) != 8 {
		t.Errorf("Expected 8 tools, got %d", len(tools))
	}

	var prompts []json.RawMessage
	if err := json.Unmarshal(card["prompts"], &prompts); err != nil {
		t.Fatalf("Failed to parse prompts: %v", err)
	}
	if len(prompts) != 5 {
		t.Errorf("Expected 5 prompts, got %d", len(prompts))
	}
}

func TestHTTP_GetMethodNotAllowed(t *testing.T) {
	handler := NewHTTPHandler(nil, 0)
	req := httptest.NewRequest(http.MethodGet, "/mcp", http.NoBody)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("Expected 405, got %d", w.Code)
	}
}

func TestHTTP_BodyTooLarge(t *testing.T) {
	handler := NewHTTPHandler(nil, 0)
	largeBody := strings.Repeat("x", maxBodySize+1)
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(largeBody))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("Expected 413, got %d", w.Code)
	}
}

func TestHTTP_CORSAllowedOrigins(t *testing.T) {
	handler := NewHTTPHandler([]string{"https://claude.ai", "https://example.com"}, 0)

	req := httptest.NewRequest(http.MethodOptions, "/mcp", http.NoBody)
	req.Header.Set("Origin", "https://claude.ai")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "https://claude.ai" {
		t.Errorf("Expected origin https://claude.ai, got %q", got)
	}
	if w.Header().Get("Vary") != "Origin" {
		t.Error("Expected Vary: Origin header")
	}

	req2 := httptest.NewRequest(http.MethodOptions, "/mcp", http.NoBody)
	req2.Header.Set("Origin", "https://evil.com")
	w2 := httptest.NewRecorder()
	handler.ServeHTTP(w2, req2)

	if got := w2.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Expected no Access-Control-Allow-Origin for disallowed origin, got %q", got)
	}
}

func TestHTTP_SessionLimit(t *testing.T) {
	umami := setupTestUmamiServer()
	defer umami.Close()

	handler := NewHTTPHandler(nil, 2)

	_ = initializeSession(t, handler, umami.URL)
	_ = initializeSession(t, handler, umami.URL)
	assertSessionLimit(t, handler, umami.URL)
}

func assertSessionLimit(t *testing.T, handler *HTTPHandler, umamiURL string) {
	t.Helper()
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, initializeRequest(umamiURL))

	var resp Response
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}
	if resp.Error == nil || resp.Error.Code != -32603 || resp.Error.Message != "Maximum sessions reached" {
		t.Errorf("Expected -32603 error for session limit, got: %v", resp.Error)
	}
}

func sessionPost(handler *HTTPHandler, id, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Mcp-Session-Id", id)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w
}

func TestHTTP_IdleSessionExpiry(t *testing.T) {
	umami := setupTestUmamiServer()
	defer umami.Close()
	h := NewHTTPHandler(nil, 1)
	now := time.Now()
	h.now = func() time.Time { return now }
	id := initializeSession(t, h, umami.URL)
	const list = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
	const notify = `{"jsonrpc":"2.0","method":"notifications/initialized"}`

	now = now.Add(20 * time.Minute)
	if got := sessionPost(h, id, list).Code; got != http.StatusOK {
		t.Fatalf("active request returned %d", got)
	}
	now = now.Add(20 * time.Minute)
	if got := sessionPost(h, id, notify).Code; got != http.StatusAccepted {
		t.Fatalf("notification returned %d", got)
	}
	now = now.Add(20 * time.Minute)
	assertSessionLimit(t, h, umami.URL)
	now = now.Add(10 * time.Minute)
	_ = initializeSession(t, h, umami.URL)
	if got := sessionPost(h, id, list).Code; got != http.StatusNotFound {
		t.Fatalf("expired session returned %d", got)
	}
}

func TestHTTP_ExpiredSessionBeforeSweep(t *testing.T) {
	umami := setupTestUmamiServer()
	defer umami.Close()
	h := NewHTTPHandler(nil, 1)
	h.idleTimeout = time.Minute
	now := time.Now()
	h.now = func() time.Time { return now }
	id := initializeSession(t, h, umami.URL)
	now = now.Add(time.Minute)
	const list = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
	if got := sessionPost(h, id, list).Code; got != http.StatusNotFound {
		t.Fatalf("expired session returned %d", got)
	}
	_ = initializeSession(t, h, umami.URL)
}

func TestHTTP_ConcurrentLoginAndCancellation(t *testing.T) {
	started := make(chan struct{})
	unblock := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		close(started)
		<-unblock
	}))
	defer slow.Close()
	defer close(unblock)
	umami := setupTestUmamiServer()
	defer umami.Close()
	h := NewHTTPHandler(nil, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.ServeHTTP(httptest.NewRecorder(), initializeRequest(slow.URL).WithContext(ctx))
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("login did not reach Umami")
	}
	assertSessionLimit(t, h, umami.URL)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("canceled login did not release its slot")
	}
	_ = initializeSession(t, h, umami.URL)
}

func TestHTTP_SessionLimitAfterDelete(t *testing.T) {
	umami := setupTestUmamiServer()
	defer umami.Close()

	handler := NewHTTPHandler(nil, 2)

	sessionID := initializeSession(t, handler, umami.URL)
	_ = initializeSession(t, handler, umami.URL)

	req := httptest.NewRequest(http.MethodDelete, "/mcp", http.NoBody)
	req.Header.Set("Mcp-Session-Id", sessionID)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Delete returned %d", w.Code)
	}

	newSessionID := initializeSession(t, handler, umami.URL)
	if newSessionID == "" {
		t.Error("Should be able to create session after deleting one")
	}
}

func TestParseOrigins(t *testing.T) {
	tests := []struct {
		input    string
		expected []string
	}{
		{"", nil},
		{"https://claude.ai", []string{"https://claude.ai"}},
		{"https://a.com, https://b.com", []string{"https://a.com", "https://b.com"}},
		{" https://a.com , , https://b.com ", []string{"https://a.com", "https://b.com"}},
	}

	for _, tt := range tests {
		result := parseOrigins(tt.input)
		if len(result) != len(tt.expected) {
			t.Errorf("parseOrigins(%q) = %v, want %v", tt.input, result, tt.expected)
			continue
		}
		for i := range result {
			if result[i] != tt.expected[i] {
				t.Errorf("parseOrigins(%q)[%d] = %q, want %q", tt.input, i, result[i], tt.expected[i])
			}
		}
	}
}
