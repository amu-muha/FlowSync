package order

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"flowsync/internal/auth"
)

func TestPlaceOrderValidation(t *testing.T) {
	uid := uuid.New()
	h := NewHandler(NewService(nil, nil), func(r *http.Request) (uuid.UUID, string, bool) {
		return uid, auth.RoleCustomer, true
	})

	tests := []struct {
		name       string
		body       string
		wantStatus int
	}{
		{"invalid json", "{bad", http.StatusBadRequest},
		{"empty items", `{"items":[]}`, http.StatusBadRequest},
		{"zero quantity", `{"items":[{"productId":"11111111-1111-1111-1111-111111111111","quantity":0}]}`, http.StatusBadRequest},
		{"nil product id", `{"items":[{"productId":"00000000-0000-0000-0000-000000000000","quantity":2}]}`, http.StatusBadRequest},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/orders", bytes.NewBufferString(tc.body))
			rec := httptest.NewRecorder()
			h.PlaceOrder(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
		})
	}
}

func TestBuildOutboxPayload(t *testing.T) {
	oid := uuid.New()
	uid := uuid.New()
	raw, err := BuildOutboxPayload(EventOrderCreated, OrderCreatedData{
		OrderID:     oid,
		UserID:      uid,
		TotalAmount: 2500,
		Items:       []ItemInput{{ProductID: uuid.New(), Quantity: 2}},
	})
	if err != nil {
		t.Fatalf("BuildOutboxPayload failed: %v", err)
	}

	var env OutboxEventEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("unmarshal envelope: %v", err)
	}
	if !strings.HasPrefix(env.EventID, "evt_") {
		t.Fatalf("expected evt_ prefix, got %q", env.EventID)
	}
	if env.EventType != EventOrderCreated {
		t.Fatalf("eventType = %q, want %q", env.EventType, EventOrderCreated)
	}
	if env.OccurredAt.IsZero() {
		t.Fatal("occurredAt should not be zero")
	}
}

func TestCanViewOrder(t *testing.T) {
	owner := uuid.New()
	other := uuid.New()

	if !canViewOrder(owner, owner, auth.RoleCustomer) {
		t.Fatal("owner should be able to view own order")
	}
	if canViewOrder(owner, other, auth.RoleCustomer) {
		t.Fatal("other customer should not view order")
	}
	if !canViewOrder(owner, other, auth.RoleManager) {
		t.Fatal("manager should view any order")
	}
	if !canViewOrder(owner, other, auth.RoleAdmin) {
		t.Fatal("admin should view any order")
	}
}

