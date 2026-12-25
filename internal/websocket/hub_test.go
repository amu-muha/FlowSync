package websocket

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"flowsync/internal/auth"
)

func TestServeWSUnauthorizedRejected(t *testing.T) {
	authSvc := auth.NewService(nil, "test-secret", 15*time.Minute, 24*time.Hour)
	hub := NewHub(nil)

	srv := httptest.NewServer(ServeWS(authSvc, hub))
	defer srv.Close()

	// Missing token
	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatalf("http get failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing token status = %d, want 401", resp.StatusCode)
	}

	// Invalid token
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "?token=invalid.jwt.token"
	_, wsResp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err == nil {
		t.Fatal("expected dial to fail for invalid token")
	}
	if wsResp == nil || wsResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid token status = %v, want 401", wsResp)
	}
}

func TestServeWSUserRoomIsolation(t *testing.T) {
	authSvc := auth.NewService(nil, "test-secret", 15*time.Minute, 24*time.Hour)
	hub := NewHub(nil)

	srv := httptest.NewServer(ServeWS(authSvc, hub))
	defer srv.Close()

	userA := uuid.New()
	userB := uuid.New()
	tokA, err := authSvc.GenerateAccessToken(userA, "a@example.com", auth.RoleCustomer)
	if err != nil {
		t.Fatalf("GenerateAccessToken A: %v", err)
	}
	tokB, err := authSvc.GenerateAccessToken(userB, "b@example.com", auth.RoleCustomer)
	if err != nil {
		t.Fatalf("GenerateAccessToken B: %v", err)
	}

	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")
	connA, _, err := websocket.DefaultDialer.Dial(wsBase+"?token="+tokA, nil)
	if err != nil {
		t.Fatalf("dial A failed: %v", err)
	}
	defer func() { _ = connA.Close() }()

	connB, _, err := websocket.DefaultDialer.Dial(wsBase+"?token="+tokB, nil)
	if err != nil {
		t.Fatalf("dial B failed: %v", err)
	}
	defer func() { _ = connB.Close() }()

	// Wait briefly for hub registration.
	time.Sleep(25 * time.Millisecond)

	// Broadcast via fanout payload helper targeted only at userA.
	fanoutRaw, _ := json.Marshal(map[string]any{
		"eventId": "ws_1",
		"event":   "order.status.updated",
		"userId":  userA,
		"data":    map[string]any{"status": "CONFIRMED"},
	})
	dispatchFanoutPayload(hub, fanoutRaw, nil)

	_ = connA.SetReadDeadline(time.Now().Add(time.Second))
	_, msgA, err := connA.ReadMessage()
	if err != nil {
		t.Fatalf("userA expected message, got err: %v", err)
	}
	if !strings.Contains(string(msgA), "CONFIRMED") {
		t.Fatalf("userA got unexpected message: %s", string(msgA))
	}

	// User B must NOT receive user A's event.
	_ = connB.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	if _, msgB, err := connB.ReadMessage(); err == nil {
		t.Fatalf("userB should not receive userA message, but got: %s", string(msgB))
	}
}

