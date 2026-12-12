package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestUmamiClient_Authenticate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/auth/login" {
			t.Errorf("Expected path /api/auth/login, got %s", r.URL.Path)
		}

		var req map[string]string
		_ = json.NewDecoder(r.Body).Decode(&req)

		if req["username"] != "testuser" || req["password"] != "testpass" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"token": "test-token-123"})
	}))
	defer server.Close()

	client := NewUmamiClient(server.URL, "testuser", "testpass")

	err := client.Authenticate()
	if err != nil {
		t.Fatalf("Authentication failed: %v", err)
	}

	if client.token != "test-token-123" {
		t.Errorf("Expected token test-token-123, got %s", client.token)
	}
}

func TestUmamiClient_APIKey_NoLogin(t *testing.T) {
	loginCalled := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/auth/login" {
			loginCalled = true
			w.WriteHeader(http.StatusNotFound)
			return
		}

		if r.URL.Path != "/v1/websites" {
			t.Errorf("Expected path /v1/websites, got %s", r.URL.Path)
		}
		if r.Header.Get("x-umami-api-key") != "cloud-key" {
			t.Errorf("Expected x-umami-api-key=cloud-key, got %s", r.Header.Get("x-umami-api-key"))
		}
		if r.Header.Get("Authorization") != "" {
			t.Errorf("Expected no Authorization header, got %s", r.Header.Get("Authorization"))
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{
					"id":        "cloud-site-1",
					"name":      "Cloud Site",
					"domain":    "cloud.example.com",
					"createdAt": "2025-01-01T00:00:00Z",
				},
			},
		})
	}))
	defer server.Close()

	client := NewUmamiClientWithAPIKey(server.URL, "cloud-key")

	if err := client.Authenticate(); err != nil {
		t.Fatalf("Authenticate should be a no-op for API key mode, got: %v", err)
	}
	if loginCalled {
		t.Error("Expected no login request in API key mode")
	}

	websites, err := client.GetWebsites(false)
	if err != nil {
		t.Fatalf("GetWebsites failed: %v", err)
	}
	if len(websites) != 1 || websites[0].ID != "cloud-site-1" {
		t.Errorf("Unexpected websites: %+v", websites)
	}
}

func TestUmamiClient_GetWebsites(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/websites" {
			t.Errorf("Expected path /api/websites, got %s", r.URL.Path)
		}

		if r.Header.Get("Authorization") != "Bearer test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{
					"id":        "test-id-1",
					"name":      "Test Site 1",
					"domain":    "test1.com",
					"createdAt": "2025-01-01T00:00:00Z",
				},
				{
					"id":        "test-id-2",
					"name":      "Test Site 2",
					"domain":    "test2.com",
					"createdAt": "2025-01-02T00:00:00Z",
				},
			},
		})
	}))
	defer server.Close()

	client := &UmamiClient{
		baseURL:    server.URL,
		token:      "test-token",
		httpClient: &http.Client{},
	}

	websites, err := client.GetWebsites(false)
	if err != nil {
		t.Fatalf("GetWebsites failed: %v", err)
	}

	if len(websites) != 2 {
		t.Errorf("Expected 2 websites, got %d", len(websites))
	}

	if websites[0].ID != "test-id-1" {
		t.Errorf("Expected first website ID test-id-1, got %s", websites[0].ID)
	}
}

func TestUmamiClient_GetWebsites_IncludeTeams(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/websites" {
			t.Errorf("Expected path /api/websites, got %s", r.URL.Path)
		}

		includeTeams := r.URL.Query().Get("includeTeams")
		if includeTeams != "true" {
			t.Errorf("Expected includeTeams=true, got %s", includeTeams)
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{
					"id":        "test-id-1",
					"name":      "Team Site",
					"domain":    "team.com",
					"createdAt": "2025-01-01T00:00:00Z",
				},
			},
		})
	}))
	defer server.Close()

	client := &UmamiClient{
		baseURL:    server.URL,
		token:      "test-token",
		httpClient: &http.Client{},
	}

	websites, err := client.GetWebsites(true)
	if err != nil {
		t.Fatalf("GetWebsites with includeTeams failed: %v", err)
	}

	if len(websites) != 1 {
		t.Errorf("Expected 1 website, got %d", len(websites))
	}

	if websites[0].Name != "Team Site" {
		t.Errorf("Expected website name 'Team Site', got %s", websites[0].Name)
	}
}

func TestUmamiClient_GetWebsites_TeamID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/teams/my-team-123/websites" {
			t.Errorf("Expected path /api/teams/my-team-123/websites, got %s", r.URL.Path)
		}

		if r.URL.Query().Get("includeTeams") != "" {
			t.Errorf("Expected no includeTeams param when teamID is set")
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{
					"id":        "team-site-1",
					"name":      "Team Website",
					"domain":    "team.example.com",
					"createdAt": "2025-01-01T00:00:00Z",
				},
			},
		})
	}))
	defer server.Close()

	client := &UmamiClient{
		baseURL:    server.URL,
		token:      "test-token",
		teamID:     "my-team-123",
		httpClient: &http.Client{},
	}

	websites, err := client.GetWebsites(true)
	if err != nil {
		t.Fatalf("GetWebsites with teamID failed: %v", err)
	}

	if len(websites) != 1 {
		t.Errorf("Expected 1 website, got %d", len(websites))
	}

	if websites[0].ID != "team-site-1" {
		t.Errorf("Expected website ID 'team-site-1', got %s", websites[0].ID)
	}
}

func TestUmamiClient_GetWebsites_AllPages(t *testing.T) {
	for _, tt := range []struct {
		team, path, includeTeams string
	}{
		{"", "/api/websites", "true"},
		{"team-1", "/api/teams/team-1/websites", ""},
	} {
		t.Run(tt.path, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				if r.URL.Path != tt.path || q.Get("includeTeams") != tt.includeTeams {
					t.Errorf("unexpected team query: %s", r.URL)
				}
				switch q.Get("page") {
				case "", "1":
					_, _ = w.Write([]byte(`{"data":[{"id":"a"},{"id":"b"}],"count":3,"page":1,"pageSize":2}`))
				case "2":
					_, _ = w.Write([]byte(`{"data":[{"id":"c"}],"count":3,"page":2,"pageSize":2}`))
				default:
					t.Errorf("unexpected page: %s", r.URL)
					w.WriteHeader(http.StatusBadRequest)
				}
			}))
			defer server.Close()
			client := NewUmamiClient(server.URL, "", "")
			client.teamID = tt.team
			sites, err := client.GetWebsites(true)
			if err != nil || len(sites) != 3 || sites[0].ID != "a" || sites[2].ID != "c" {
				t.Fatalf("GetWebsites() = %+v, %v", sites, err)
			}
		})
	}
}

func TestUmamiClient_GetWebsites_IncompletePage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "2" {
			_, _ = w.Write([]byte(`{"data":[],"count":2}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"a"}],"count":2}`))
	}))
	defer server.Close()
	if _, err := NewUmamiClient(server.URL, "", "").GetWebsites(false); err == nil {
		t.Error("expected an error for an empty page before all websites were returned")
	}
}

func TestUmamiClient_GetWebsites_RepeatedPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "3" {
			t.Error("pagination continued past a repeated page")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"a"}],"count":4,"pageSize":1}`))
	}))
	defer server.Close()
	if _, err := NewUmamiClient(server.URL, "", "").GetWebsites(false); err == nil {
		t.Error("expected an error when Umami ignores the requested page")
	}
}

func TestUmamiClient_GetStats(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/websites/test-website-id/stats" {
			t.Errorf("Expected path /api/websites/test-website-id/stats, got %s", r.URL.Path)
		}

		startAt := r.URL.Query().Get("startAt")
		endAt := r.URL.Query().Get("endAt")

		if startAt != "1234567890" || endAt != "1234567899" {
			t.Errorf("Invalid date params: startAt=%s, endAt=%s", startAt, endAt)
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"pageviews": 15171,
			"visitors":  4415,
			"visits":    5680,
			"bounces":   3567,
			"totaltime": 809968,
			"comparison": map[string]int{
				"pageviews": 38675,
				"visitors":  12000,
				"visits":    15000,
				"bounces":   8000,
				"totaltime": 2000000,
			},
		})
	}))
	defer server.Close()

	client := &UmamiClient{
		baseURL:    server.URL,
		token:      "test-token",
		httpClient: &http.Client{},
	}

	stats, err := client.GetStats("test-website-id", "1234567890", "1234567899")
	if err != nil {
		t.Fatalf("GetStats failed: %v", err)
	}

	if stats.PageViews != 15171 {
		t.Errorf("Expected 15171 pageviews, got %d", stats.PageViews)
	}

	if stats.Visitors != 4415 {
		t.Errorf("Expected 4415 visitors, got %d", stats.Visitors)
	}

	if stats.Visits != 5680 {
		t.Errorf("Expected 5680 visits, got %d", stats.Visits)
	}

	if stats.Bounces != 3567 {
		t.Errorf("Expected 3567 bounces, got %d", stats.Bounces)
	}

	if stats.TotalTime != 809968 {
		t.Errorf("Expected 809968 totaltime, got %d", stats.TotalTime)
	}

	if stats.Comparison == nil {
		t.Fatal("Expected comparison to be present")
	}

	if stats.Comparison.PageViews != 38675 {
		t.Errorf("Expected comparison pageviews 38675, got %d", stats.Comparison.PageViews)
	}
}

func TestUmamiClient_GetStats_WithoutComparison(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"pageviews": 100,
			"visitors":  50,
			"visits":    60,
			"bounces":   20,
			"totaltime": 5000,
		})
	}))
	defer server.Close()

	client := &UmamiClient{
		baseURL:    server.URL,
		token:      "test-token",
		httpClient: &http.Client{},
	}

	stats, err := client.GetStats("test-website-id", "1234567890", "1234567899")
	if err != nil {
		t.Fatalf("GetStats failed: %v", err)
	}

	if stats.PageViews != 100 {
		t.Errorf("Expected 100 pageviews, got %d", stats.PageViews)
	}

	if stats.Comparison != nil {
		t.Error("Expected comparison to be nil when not present in response")
	}
}

func TestUmamiClient_GetMetrics_UrlToPathMapping(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/websites/test-website-id/metrics" {
			t.Errorf("Expected metrics path, got %s", r.URL.Path)
		}

		metricType := r.URL.Query().Get("type")
		if metricType != "path" {
			t.Errorf("Expected type=path (mapped from url), got %s", metricType)
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{"x": "/blog/post1", "y": 150},
			{"x": "/about", "y": 80}
		]`))
	}))
	defer server.Close()

	client := &UmamiClient{
		baseURL:    server.URL,
		token:      "test-token",
		httpClient: &http.Client{},
	}

	metrics, err := client.GetMetrics("test-website-id", "1234567890", "1234567899", "url", 10)
	if err != nil {
		t.Fatalf("GetMetrics failed: %v", err)
	}

	if len(metrics) != 2 {
		t.Errorf("Expected 2 metrics, got %d", len(metrics))
	}
}

func TestUmamiClient_GetMetrics_DirectArray(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/websites/test-website-id/metrics" {
			t.Errorf("Expected metrics path, got %s", r.URL.Path)
		}

		metricType := r.URL.Query().Get("type")
		if metricType != "path" {
			t.Errorf("Expected type=path, got %s", metricType)
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{"x": "/blog/post1", "y": 150},
			{"x": "/blog/post2", "y": 120},
			{"x": "/about", "y": 80}
		]`))
	}))
	defer server.Close()

	client := &UmamiClient{
		baseURL:    server.URL,
		token:      "test-token",
		httpClient: &http.Client{},
	}

	metrics, err := client.GetMetrics("test-website-id", "1234567890", "1234567899", "path", 10)
	if err != nil {
		t.Fatalf("GetMetrics failed: %v", err)
	}

	if len(metrics) != 3 {
		t.Errorf("Expected 3 metrics, got %d", len(metrics))
	}

	if metrics[0].X != "/blog/post1" || metrics[0].Y != 150 {
		t.Errorf("Expected /blog/post1 with 150 views, got %s with %d", metrics[0].X, metrics[0].Y)
	}
}

func TestUmamiClient_GetMetrics_WrappedInData(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"data": [
				{"x": "/blog/post1", "y": 150},
				{"x": "/blog/post2", "y": 120}
			]
		}`))
	}))
	defer server.Close()

	client := &UmamiClient{
		baseURL:    server.URL,
		token:      "test-token",
		httpClient: &http.Client{},
	}

	metrics, err := client.GetMetrics("test-website-id", "1234567890", "1234567899", "path", 10)
	if err == nil {
		t.Error("Expected error for wrapped data format, got nil")
	}

	if len(metrics) != 0 {
		t.Errorf("Expected 0 metrics on error, got %d", len(metrics))
	}
}

func TestUmamiClient_GetMetrics_ChannelLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("limit") != "1" || r.URL.Query().Get("type") != "channel" {
			t.Errorf("unexpected query: %s", r.URL)
		}
		_, _ = w.Write([]byte(`[{"x":"direct","y":6},{"x":"referral","y":3}]`))
	}))
	defer server.Close()
	metrics, err := NewUmamiClient(server.URL, "", "").GetMetrics("abcd", "1000", "2000", "channel", 1)
	if err != nil || len(metrics) != 1 || metrics[0].X != "direct" || metrics[0].Y != 6 {
		t.Fatalf("GetMetrics() = %+v, %v", metrics, err)
	}
}

func TestUmamiClient_GetPageViews_ObjectResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/websites/test-website-id/pageviews" {
			t.Errorf("Expected pageviews path, got %s", r.URL.Path)
		}

		unit := r.URL.Query().Get("unit")
		if unit != "day" {
			t.Errorf("Expected unit=day, got %s", unit)
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"pageviews": [
				{"t": "2025-01-01", "y": 100},
				{"t": "2025-01-02", "y": 150},
				{"t": "2025-01-03", "y": 200}
			],
			"sessions": []
		}`))
	}))
	defer server.Close()

	client := &UmamiClient{
		baseURL:    server.URL,
		token:      "test-token",
		httpClient: &http.Client{},
	}

	pageviews, err := client.GetPageViews("test-website-id", "1234567890", "1234567899", "day")
	if err != nil {
		t.Fatalf("GetPageViews failed: %v", err)
	}

	if len(pageviews) != 3 {
		t.Errorf("Expected 3 pageviews, got %d", len(pageviews))
	}

	if pageviews[0].T != "2025-01-01" || pageviews[0].Y != 100 {
		t.Errorf("Expected 2025-01-01 with 100 views, got %s with %d", pageviews[0].T, pageviews[0].Y)
	}
}

func TestUmamiClient_GetPageViews_XTimestamp(t *testing.T) {
	const points = `[{"x":"2025-01-02 00:00:00","y":150}]`
	for _, tt := range []struct {
		name string
		body string
	}{
		{"object", `{"pageviews":` + points + `,"sessions":[]}`},
		{"array", points},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()

			client := NewUmamiClient(server.URL, "", "")
			got, err := client.GetPageViews("test-website-id", "1234567890", "1234567899", "day")
			if err != nil {
				t.Fatal(err)
			}
			want := PageView{T: "2025-01-02 00:00:00", Y: 150}
			if len(got) != 1 || got[0] != want {
				t.Errorf("GetPageViews() = %+v, want [%+v]", got, want)
			}
		})
	}
}

func TestUmamiClient_GetActive_SingleValue(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/websites/test-website-id/active" {
			t.Errorf("Expected active path, got %s", r.URL.Path)
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"x": 10}`))
	}))
	defer server.Close()

	client := &UmamiClient{
		baseURL:    server.URL,
		token:      "test-token",
		httpClient: &http.Client{},
	}

	active, err := client.GetActive("test-website-id")
	if err != nil {
		t.Fatalf("GetActive failed: %v", err)
	}

	if len(active) != 1 {
		t.Errorf("Expected 1 active metric, got %d", len(active))
	}

	if active[0].X != "10" || active[0].Y != 10 {
		t.Errorf("Expected 10 active users, got %s with %d", active[0].X, active[0].Y)
	}
}

func TestUmamiClient_GetActive_Visitors(t *testing.T) {
	for _, tt := range []struct {
		body string
		want Metric
	}{
		{`{"visitors":7}`, Metric{X: "7", Y: 7}},
		{`{"visitors":0}`, Metric{X: "0", Y: 0}},
		{`[{"x":3,"y":1}]`, Metric{X: "3", Y: 1}},
		{`{"unrelated":12}`, Metric{}},
	} {
		t.Run(tt.body, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()
			got, err := NewUmamiClient(server.URL, "", "").GetActive("abcd")
			if tt.want.X == "" {
				if err == nil {
					t.Fatalf("missing visitor count reported as %+v", got)
				}
				return
			}
			if err != nil || len(got) != 1 || got[0] != tt.want {
				t.Fatalf("GetActive() = %+v, %v, want [%+v]", got, err, tt.want)
			}
		})
	}
}

func TestUmamiClient_ErrorHandling(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		response   string
		expectErr  bool
	}{
		{
			name:       "404 Not Found",
			statusCode: 404,
			response:   "Not Found",
			expectErr:  true,
		},
		{
			name:       "500 Server Error",
			statusCode: 500,
			response:   "Internal Server Error",
			expectErr:  true,
		},
		{
			name:       "Invalid JSON",
			statusCode: 200,
			response:   "{invalid json",
			expectErr:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.statusCode)
				_, _ = w.Write([]byte(tt.response))
			}))
			defer server.Close()

			client := &UmamiClient{
				baseURL:    server.URL,
				token:      "test-token",
				httpClient: &http.Client{},
			}

			_, err := client.GetWebsites(false)
			if (err != nil) != tt.expectErr {
				t.Errorf("Expected error=%v, got error=%v", tt.expectErr, err != nil)
			}
		})
	}
}

func TestUmamiClient_GetSessions(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/websites/web-1/sessions" {
			t.Errorf("Expected path /api/websites/web-1/sessions, got %s", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("startAt") != "1000" || q.Get("endAt") != "2000" {
			t.Errorf("Expected startAt=1000 endAt=2000, got %s/%s", q.Get("startAt"), q.Get("endAt"))
		}
		if q.Get("search") != "SE" {
			t.Errorf("Expected search=SE, got %s", q.Get("search"))
		}
		if q.Get("pageSize") != "50" {
			t.Errorf("Expected pageSize=50, got %s", q.Get("pageSize"))
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"id": "sess-1", "browser": "chrome", "country": "SE", "views": 7, "events": 0},
			},
			"count":    407,
			"isCapped": true,
			"page":     1,
			"pageSize": 50,
		})
	}))
	defer server.Close()

	client := &UmamiClient{baseURL: server.URL, token: "test-token", httpClient: &http.Client{}}

	result, err := client.GetSessions("web-1", "1000", "2000", "SE", 0, 50)
	if err != nil {
		t.Fatalf("GetSessions failed: %v", err)
	}
	if result.Count != 407 {
		t.Errorf("Expected count 407, got %d", result.Count)
	}
	if len(result.Data) != 1 || result.Data[0].ID != "sess-1" || result.Data[0].Views != 7 {
		t.Fatalf("Unexpected session data: %+v", result.Data)
	}
	if result.IsCapped == nil || !*result.IsCapped || result.Data[0].Events == nil || *result.Data[0].Events != 0 {
		t.Error("missing the cap indicator or zero event count")
	}
}

func TestUmamiClient_GetSessionStats(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/websites/web-1/sessions/stats" {
			t.Errorf("Expected path /api/websites/web-1/sessions/stats, got %s", r.URL.Path)
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"pageviews": map[string]int{"value": 3653},
			"visitors":  map[string]int{"value": 252},
			"visits":    map[string]int{"value": 569},
			"countries": map[string]int{"value": 8},
			"events":    map[string]int{"value": 12},
		})
	}))
	defer server.Close()

	client := &UmamiClient{baseURL: server.URL, token: "test-token", httpClient: &http.Client{}}

	stats, err := client.GetSessionStats("web-1", "1000", "2000")
	if err != nil {
		t.Fatalf("GetSessionStats failed: %v", err)
	}
	if stats.PageViews != 3653 || stats.Visitors != 252 || stats.Visits != 569 ||
		stats.Countries != 8 || stats.Events != 12 {
		t.Errorf("Unexpected stats: %+v", stats)
	}
}

func TestUmamiClient_GetSessionActivity(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/websites/web-1/sessions/sess-1/activity" {
			t.Errorf("Expected path /api/websites/web-1/sessions/sess-1/activity, got %s", r.URL.Path)
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"urlPath": "/predict", "hostname": "example.org", "eventType": 1, "eventName": ""},
			{"urlPath": "/pay", "eventType": 2, "eventName": "pay-click"},
		})
	}))
	defer server.Close()

	client := &UmamiClient{baseURL: server.URL, token: "test-token", httpClient: &http.Client{}}

	activity, err := client.GetSessionActivity("web-1", "sess-1", "", "")
	if err != nil {
		t.Fatalf("GetSessionActivity failed: %v", err)
	}
	if len(activity) != 2 || activity[0].URLPath != "/predict" ||
		activity[0].Hostname != "example.org" || activity[1].EventName != "pay-click" {
		t.Errorf("Unexpected activity: %+v", activity)
	}
}

func TestValidateSessionID(t *testing.T) {
	if err := validateSessionID("550e8400-e29b-41d4-a716-446655440000"); err != nil {
		t.Errorf("expected valid session ID, got %v", err)
	}
	if err := validateSessionID("../../etc"); err == nil {
		t.Error("expected error for path traversal session ID")
	}
}
