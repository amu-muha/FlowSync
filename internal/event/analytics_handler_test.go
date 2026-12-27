package event

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"flowsync/internal/database/db"
)

type fakeAnalyticsQuerier struct {
	db.Querier
}

func (q *fakeAnalyticsQuerier) GetOrderAnalytics(_ context.Context) (db.GetOrderAnalyticsRow, error) {
	return db.GetOrderAnalyticsRow{TotalOrders: 10, ConfirmedOrders: 8, TotalRevenueCents: 50000}, nil
}

func (q *fakeAnalyticsQuerier) GetEventStatistics(_ context.Context) (db.GetEventStatisticsRow, error) {
	return db.GetEventStatisticsRow{Total: 20, Processed: 18, Failed: 2}, nil
}

func (q *fakeAnalyticsQuerier) CountUnpublishedOutboxEvents(_ context.Context) (int64, error) {
	return 1, nil
}

func (q *fakeAnalyticsQuerier) GetWorkerStatistics(_ context.Context) (db.GetWorkerStatisticsRow, error) {
	return db.GetWorkerStatisticsRow{TotalWorkers: 2, OnlineWorkers: 2, TotalProcessed: 18, TotalFailed: 2}, nil
}

func (q *fakeAnalyticsQuerier) GetFailureAnalytics(_ context.Context) (db.GetFailureAnalyticsRow, error) {
	return db.GetFailureAnalyticsRow{FailedOrders: 1, FailedEvents: 2, DeadLetterCount: 1, UnreplayedDlqCount: 1}, nil
}

func TestAnalyticsHandlers(t *testing.T) {
	h := NewAnalyticsHandler(&fakeAnalyticsQuerier{})

	endpoints := []struct {
		name    string
		handler http.HandlerFunc
		key     string
		wantVal float64
	}{
		{"orders", h.Orders, "total_orders", 10},
		{"events", h.Events, "unpublishedOutbox", 1},
		{"workers", h.Workers, "online_workers", 2},
		{"failures", h.Failures, "dead_letter_count", 1},
	}

	for _, ep := range endpoints {
		t.Run(ep.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			ep.handler(rec, httptest.NewRequest(http.MethodGet, "/analytics/"+ep.name, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			var body struct {
				Data map[string]float64 `json:"data"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if body.Data[ep.key] != ep.wantVal {
				t.Fatalf("%s = %v, want %v", ep.key, body.Data[ep.key], ep.wantVal)
			}
		})
	}
}

