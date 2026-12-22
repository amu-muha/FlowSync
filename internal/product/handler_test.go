package product

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestCreateProductValidation(t *testing.T) {
	h := NewHandler(NewService(nil, nil))

	r := chi.NewRouter()
	r.Post("/products", h.Create)
	r.Get("/products/{id}", h.Get)

	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		wantStatus int
	}{
		{"invalid json", http.MethodPost, "/products", "{bad", http.StatusBadRequest},
		{"missing sku", http.MethodPost, "/products", `{"name":"Widget","priceCents":100,"initialStock":5}`, http.StatusBadRequest},
		{"negative price", http.MethodPost, "/products", `{"sku":"SKU-1","name":"Widget","priceCents":-1,"initialStock":5}`, http.StatusBadRequest},
		{"negative stock", http.MethodPost, "/products", `{"sku":"SKU-1","name":"Widget","priceCents":100,"initialStock":-2}`, http.StatusBadRequest},
		{"invalid product id", http.MethodGet, "/products/not-a-uuid", "", http.StatusBadRequest},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}
}

