package webhook

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// Handler exposes HTTP endpoints for payment webhooks and webhook event monitoring.
type Handler struct {
	svc *Service
}

// NewHandler creates a webhook HTTP Handler.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// ReceivePayment handles POST /api/v1/webhooks/payment.
func (h *Handler) ReceivePayment(w http.ResponseWriter, r *http.Request) {
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, false, "failed to read request body", nil)
		return
	}

	sig := r.Header.Get("X-Signature")
	if sig == "" {
		sig = r.Header.Get("X-Webhook-Signature")
	}

	res, err := h.svc.ReceivePayment(r.Context(), rawBody, sig)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidSignature):
			writeJSON(w, http.StatusUnauthorized, false, "invalid webhook signature", nil)
		case errors.Is(err, ErrInvalidPayload):
			writeJSON(w, http.StatusBadRequest, false, "invalid webhook payload", nil)
		default:
			writeJSON(w, http.StatusInternalServerError, false, "failed to process webhook", nil)
		}
		return
	}

	writeJSON(w, http.StatusOK, true, "webhook accepted", res)
}

// ListEvents handles GET /api/v1/webhooks/events (ADMIN).
func (h *Handler) ListEvents(w http.ResponseWriter, r *http.Request) {
	limit, offset := parsePagination(r)
	items, err := h.svc.ListEvents(r.Context(), limit, offset)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, false, "failed to list webhook events", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "webhook events retrieved", items)
}

// GetEvent handles GET /api/v1/webhooks/events/{id} (ADMIN).
func (h *Handler) GetEvent(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid webhook event id", nil)
		return
	}

	ev, err := h.svc.GetEvent(r.Context(), id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeJSON(w, http.StatusNotFound, false, "webhook event not found", nil)
			return
		}
		writeJSON(w, http.StatusInternalServerError, false, "failed to get webhook event", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "webhook event retrieved", ev)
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

