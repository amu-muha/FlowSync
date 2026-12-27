package worker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"flowsync/internal/database/db"
)

type fakeWorkerQuerier struct {
	db.Querier
	workers []db.WorkerJob
}

func (q *fakeWorkerQuerier) ListWorkers(_ context.Context) ([]db.WorkerJob, error) {
	return q.workers, nil
}

func TestWorkerHealthDetectsStaleHeartbeats(t *testing.T) {
	now := time.Now().UTC()
	q := &fakeWorkerQuerier{
		workers: []db.WorkerJob{
			{ID: uuid.New(), WorkerID: "inv-1", WorkerType: "inventory", Status: "ONLINE", LastHeartbeatAt: now.Add(-2 * time.Second), Metadata: []byte(`{}`)},
			{ID: uuid.New(), WorkerID: "email-1", WorkerType: "email", Status: "ONLINE", LastHeartbeatAt: now.Add(-45 * time.Second), Metadata: []byte(`{}`)},
		},
	}

	h := NewHandler(q, 5*time.Second) // stale after 15s
	rec := httptest.NewRecorder()
	h.Health(rec, httptest.NewRequest(http.MethodGet, "/workers/health", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	var resp struct {
		Data struct {
			OnlineCount int `json:"onlineCount"`
			StaleCount  int `json:"staleCount"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.Data.OnlineCount != 1 || resp.Data.StaleCount != 1 {
		t.Fatalf("got online=%d stale=%d, want 1 and 1", resp.Data.OnlineCount, resp.Data.StaleCount)
	}
}

