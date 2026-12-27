package notification

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"flowsync/internal/database/db"
)

// UserIDExtractor retrieves the authenticated user's ID from the request.
type UserIDExtractor func(r *http.Request) (uuid.UUID, bool)

// NotificationDTO is the API representation of a user notification.
type NotificationDTO struct {
	ID        uuid.UUID       `json:"id"`
	EventID   string          `json:"eventId"`
	Title     string          `json:"title"`
	Message   string          `json:"message"`
	Type      string          `json:"type"`
	Metadata  json.RawMessage `json:"metadata"`
	IsRead    bool            `json:"isRead"`
	ReadAt    *time.Time      `json:"readAt,omitempty"`
	CreatedAt time.Time       `json:"createdAt"`
}

// Handler exposes HTTP endpoints for user notifications.
type Handler struct {
	queries db.Querier
	userID  UserIDExtractor
}

// NewHandler creates a notification HTTP Handler.
func NewHandler(queries db.Querier, userID UserIDExtractor) *Handler {
	return &Handler{queries: queries, userID: userID}
}

// List handles GET /api/v1/notifications.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.userID(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, false, "authentication required", nil)
		return
	}
	limit, offset := parsePagination(r)

	rows, err := h.queries.ListUserNotifications(r.Context(), db.ListUserNotificationsParams{
		UserID: uid,
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, false, "failed to list notifications", nil)
		return
	}

	out := make([]NotificationDTO, 0, len(rows))
	for _, n := range rows {
		var readAt *time.Time
		if n.ReadAt.Valid {
			t := n.ReadAt.Time
			readAt = &t
		}
		out = append(out, NotificationDTO{
			ID:        n.ID,
			EventID:   n.EventID,
			Title:     n.Title,
			Message:   n.Message,
			Type:      n.Type,
			Metadata:  n.Metadata,
			IsRead:    n.IsRead,
			ReadAt:    readAt,
			CreatedAt: n.CreatedAt,
		})
	}
	writeJSON(w, http.StatusOK, true, "notifications retrieved", out)
}

// UnreadCount handles GET /api/v1/notifications/unread-count.
func (h *Handler) UnreadCount(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.userID(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, false, "authentication required", nil)
		return
	}

	count, err := h.queries.CountUnreadNotifications(r.Context(), uid)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, false, "failed to count unread notifications", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "unread count retrieved", map[string]int64{
		"unreadCount": count,
	})
}

// MarkRead handles PATCH /api/v1/notifications/{id}/read.
func (h *Handler) MarkRead(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.userID(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, false, "authentication required", nil)
		return
	}
	nid, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid notification id", nil)
		return
	}

	affected, err := h.queries.MarkNotificationRead(r.Context(), db.MarkNotificationReadParams{
		ID:     nid,
		UserID: uid,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, false, "failed to mark notification read", nil)
		return
	}
	if affected == 0 {
		writeJSON(w, http.StatusNotFound, false, "notification not found", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "notification marked as read", nil)
}

// MarkAllRead handles PATCH /api/v1/notifications/read-all.
func (h *Handler) MarkAllRead(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.userID(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, false, "authentication required", nil)
		return
	}

	if err := h.queries.MarkAllNotificationsRead(r.Context(), uid); err != nil {
		writeJSON(w, http.StatusInternalServerError, false, "failed to mark all notifications read", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "all notifications marked as read", nil)
}

func parsePagination(r *http.Request) (limit, offset int32) {
	limit = 20
	offset = 0
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v <= 100 {
		limit = int32(v)
	}
	if v, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && v >= 0 {
		offset = int32(v)
	}
	return limit, offset
}

func writeJSON(w http.ResponseWriter, status int, success bool, message string, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"success": success,
		"message": message,
		"data":    data,
	})
}

