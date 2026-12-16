package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"flowsync/internal/auth"
)

func TestAuthenticateAndRequireRole(t *testing.T) {
	svc := auth.NewService(nil, "test-secret-key", 15*time.Minute, 24*time.Hour)
	customerToken, err := svc.GenerateAccessToken(uuid.New(), "cust@example.com", auth.RoleCustomer)
	if err != nil {
		t.Fatalf("GenerateAccessToken failed: %v", err)
	}
	adminToken, err := svc.GenerateAccessToken(uuid.New(), "admin@example.com", auth.RoleAdmin)
	if err != nil {
		t.Fatalf("GenerateAccessToken failed: %v", err)
	}

	protected := Authenticate(svc)(RequireRole(auth.RoleAdmin, auth.RoleManager)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))

	tests := []struct {
		name       string
		authHeader string
		wantStatus int
	}{
		{"missing header", "", http.StatusUnauthorized},
		{"invalid token", "Bearer invalid.jwt.token", http.StatusUnauthorized},
		{"customer forbidden", "Bearer " + customerToken, http.StatusForbidden},
		{"admin allowed", "Bearer " + adminToken, http.StatusOK},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/admin", nil)
			if tc.authHeader != "" {
				req.Header.Set("Authorization", tc.authHeader)
			}
			rec := httptest.NewRecorder()
			protected.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
		})
	}
}

