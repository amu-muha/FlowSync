package worker

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"flowsync/internal/database/db"
)

// WorkerDTO is the API representation of a registered background worker.
type WorkerDTO struct {
	ID              uuid.UUID       `json:"id"`
	WorkerID        string          `json:"workerId"`
	WorkerType      string          `json:"workerType"`
	Status          string          `json:"status"`
	EffectiveStatus string          `json:"effectiveStatus"`
	ProcessedCount  int64           `json:"processedCount"`
	FailedCount     int64           `json:"failedCount"`
	LastHeartbeatAt time.Time       `json:"lastHeartbeatAt"`
	StartedAt       time.Time       `json:"startedAt"`
	Metadata        json.RawMessage `json:"metadata"`
}

// Handler exposes ADMIN endpoints for monitoring background workers.
type Handler struct {
	queries       db.Querier
	staleDuration time.Duration
}

// NewHandler creates a worker monitoring HTTP Handler.
func NewHandler(queries db.Querier, heartbeatInterval time.Duration) *Handler {
	stale := 30 * time.Second
	if heartbeatInterval > 0 {
		stale = 3 * heartbeatInterval
	}
	return &Handler{queries: queries, staleDuration: stale}
}

// List handles GET /api/v1/workers.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	rows, err := h.queries.ListWorkers(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, false, "failed to list workers", nil)
		return
	}
	out := make([]WorkerDTO, 0, len(rows))
	now := time.Now().UTC()
	for _, row := range rows {
		out = append(out, mapWorkerDTO(row, now, h.staleDuration))
	}
	writeJSON(w, http.StatusOK, true, "workers retrieved", out)
}

// Get handles GET /api/v1/workers/{id}.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid worker id", nil)
		return
	}
	row, err := h.queries.GetWorkerByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSON(w, http.StatusNotFound, false, "worker not found", nil)
			return
		}
		writeJSON(w, http.StatusInternalServerError, false, "failed to get worker", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "worker retrieved", mapWorkerDTO(row, time.Now().UTC(), h.staleDuration))
}

// Health handles GET /api/v1/workers/health.
func (h *Handler) Health(w http.ResponseWriter, r *http.Request) {
	rows, err := h.queries.ListWorkers(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, false, "failed to check worker health", nil)
		return
	}

	now := time.Now().UTC()
	online, stale := 0, 0
	workers := make([]WorkerDTO, 0, len(rows))
	for _, row := range rows {
		dto := mapWorkerDTO(row, now, h.staleDuration)
		if dto.EffectiveStatus == "ONLINE" {
			online++
		} else {
			stale++
		}
		workers = append(workers, dto)
	}

	writeJSON(w, http.StatusOK, true, "worker health retrieved", map[string]any{
		"onlineCount": online,
		"staleCount":  stale,
		"workers":     workers,
	})
}

// Statistics handles GET /api/v1/workers/statistics.
func (h *Handler) Statistics(w http.ResponseWriter, r *http.Request) {
	stats, err := h.queries.GetWorkerStatistics(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, false, "failed to get worker statistics", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "worker statistics retrieved", stats)
}

func mapWorkerDTO(row db.WorkerJob, now time.Time, staleAfter time.Duration) WorkerDTO {
	effective := row.Status
	if row.Status == "ONLINE" && now.Sub(row.LastHeartbeatAt) > staleAfter {
		effective = "OFFLINE"
	}
	return WorkerDTO{
		ID:              row.ID,
		WorkerID:        row.WorkerID,
		WorkerType:      row.WorkerType,
		Status:          row.Status,
		EffectiveStatus: effective,
		ProcessedCount:  row.ProcessedCount,
		FailedCount:     row.FailedCount,
		LastHeartbeatAt: row.LastHeartbeatAt,
		StartedAt:       row.StartedAt,
		Metadata:        row.Metadata,
	}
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

