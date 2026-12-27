package notification

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"flowsync/internal/database/db"
)

type mockNotifQuerier struct {
	db.Querier
	items       []db.Notification
	unreadCount int64
	markRows    int64
	markAllUser uuid.UUID
}

func (m *mockNotifQuerier) ListUserNotifications(_ context.Context, _ db.ListUserNotificationsParams) ([]db.Notification, error) {
	return m.items, nil
}

func (m *mockNotifQuerier) CountUnreadNotifications(_ context.Context, _ uuid.UUID) (int64, error) {
	return m.unreadCount, nil
}

func (m *mockNotifQuerier) MarkNotificationRead(_ context.Context, _ db.MarkNotificationReadParams) (int64, error) {
	return m.markRows, nil
}

func (m *mockNotifQuerier) MarkAllNotificationsRead(_ context.Context, userID uuid.UUID) error {
	m.markAllUser = userID
	return nil
}

func TestNotificationHandlers(t *testing.T) {
	uid := uuid.New()
	nid := uuid.New()
	q := &mockNotifQuerier{
		items: []db.Notification{
			{
				ID:        nid,
				UserID:    uid,
				EventID:   "evt_1",
				Title:     "Order Confirmed",
				Message:   "Confirmed",
				Type:      "order.status.updated",
				Metadata:  []byte(`{}`),
				IsRead:    false,
				CreatedAt: time.Now().UTC(),
			},
		},
		unreadCount: 3,
		markRows:    1,
	}

	h := NewHandler(q, func(r *http.Request) (uuid.UUID, bool) {
		return uid, true
	})

	r := chi.NewRouter()
	r.Get("/notifications", h.List)
	r.Get("/notifications/unread-count", h.UnreadCount)
	r.Patch("/notifications/{id}/read", h.MarkRead)
	r.Patch("/notifications/read-all", h.MarkAllRead)

	// 1. List
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/notifications", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /notifications status = %d, want 200", rec.Code)
	}

	// 2. UnreadCount
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/notifications/unread-count", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /unread-count status = %d, want 200", rec.Code)
	}
	var body struct {
		Data map[string]int64 `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Data["unreadCount"] != 3 {
		t.Fatalf("unreadCount = %d, want 3", body.Data["unreadCount"])
	}

	// 3. MarkRead (found vs not found / not owned)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPatch, "/notifications/"+nid.String()+"/read", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH /{id}/read status = %d, want 200", rec.Code)
	}

	q.markRows = 0
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPatch, "/notifications/"+nid.String()+"/read", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("PATCH /{id}/read when not owned status = %d, want 404", rec.Code)
	}

	// 4. MarkAllRead
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPatch, "/notifications/read-all", nil))
	if rec.Code != http.StatusOK || q.markAllUser != uid {
		t.Fatalf("PATCH /read-all failed: status=%d user=%s", rec.Code, q.markAllUser)
	}
}

