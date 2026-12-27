package event

import (
	"net/http"

	"flowsync/internal/database/db"
)

// AnalyticsHandler exposes ADMIN/MANAGER analytics endpoints.
type AnalyticsHandler struct {
	queries db.Querier
}

// NewAnalyticsHandler creates an AnalyticsHandler.
func NewAnalyticsHandler(queries db.Querier) *AnalyticsHandler {
	return &AnalyticsHandler{queries: queries}
}

// Orders handles GET /api/v1/analytics/orders (ADMIN, MANAGER).
func (h *AnalyticsHandler) Orders(w http.ResponseWriter, r *http.Request) {
	stats, err := h.queries.GetOrderAnalytics(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, false, "failed to get order analytics", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "order analytics retrieved", stats)
}

// Events handles GET /api/v1/analytics/events (ADMIN).
func (h *AnalyticsHandler) Events(w http.ResponseWriter, r *http.Request) {
	stats, err := h.queries.GetEventStatistics(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, false, "failed to get event analytics", nil)
		return
	}
	unpublished, err := h.queries.CountUnpublishedOutboxEvents(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, false, "failed to get outbox analytics", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "event analytics retrieved", map[string]any{
		"total":            stats.Total,
		"processed":        stats.Processed,
		"failed":           stats.Failed,
		"pending":          stats.Pending,
		"processing":       stats.Processing,
		"unpublishedOutbox": unpublished,
	})
}

// Workers handles GET /api/v1/analytics/workers (ADMIN).
func (h *AnalyticsHandler) Workers(w http.ResponseWriter, r *http.Request) {
	stats, err := h.queries.GetWorkerStatistics(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, false, "failed to get worker analytics", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "worker analytics retrieved", stats)
}

// Failures handles GET /api/v1/analytics/failures (ADMIN).
func (h *AnalyticsHandler) Failures(w http.ResponseWriter, r *http.Request) {
	stats, err := h.queries.GetFailureAnalytics(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, false, "failed to get failure analytics", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "failure analytics retrieved", stats)
}

