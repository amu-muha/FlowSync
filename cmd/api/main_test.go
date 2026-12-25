package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"flowsync/internal/config"
)

func TestHealthEndpoints(t *testing.T) {
	cfg := &config.Config{
		AppEnv:      "test",
		APIPort:     "8080",
		RabbitMQURL: "amqp://invalid:invalid@127.0.0.1:59999/",
	}

	router := newRouter(cfg, nil, nil)

	for _, path := range []string{"/api/v1/health", "/api/v1/health/live"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("%s returned status %d, want 200", path, rec.Code)
		}

		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s invalid json: %v", path, err)
		}
		if body["status"] != "ok" {
			t.Fatalf("%s status = %v, want ok", path, body["status"])
		}
	}

	// Readiness should report 503 when dependencies are unavailable.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/health/ready", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("/api/v1/health/ready returned status %d, want 503", rec.Code)
	}
}

