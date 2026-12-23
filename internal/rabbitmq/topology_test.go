package rabbitmq

import (
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

func TestGetRetryCount(t *testing.T) {
	if got := GetRetryCount(nil); got != 0 {
		t.Fatalf("nil headers = %d, want 0", got)
	}
	if got := GetRetryCount(amqp.Table{HeaderRetryCount: int32(3)}); got != 3 {
		t.Fatalf("int32 header = %d, want 3", got)
	}
	if got := GetRetryCount(amqp.Table{HeaderRetryCount: int64(2)}); got != 2 {
		t.Fatalf("int64 header = %d, want 2", got)
	}
	if got := GetRetryCount(amqp.Table{HeaderRetryCount: "4"}); got != 4 {
		t.Fatalf("string header = %d, want 4", got)
	}
}

func TestNextRetryTier(t *testing.T) {
	wantDelays := []time.Duration{
		1 * time.Second,
		2 * time.Second,
		4 * time.Second,
		8 * time.Second,
		16 * time.Second,
	}

	for attempt := 1; attempt <= 5; attempt++ {
		tier, ok := NextRetryTier(attempt, 5)
		if !ok {
			t.Fatalf("attempt %d unexpectedly exhausted", attempt)
		}
		if tier.Delay != wantDelays[attempt-1] {
			t.Fatalf("attempt %d delay = %v, want %v", attempt, tier.Delay, wantDelays[attempt-1])
		}
	}

	if _, ok := NextRetryTier(6, 5); ok {
		t.Fatal("attempt 6 should exceed maxRetries=5 and route to DLQ")
	}
	if _, ok := NextRetryTier(0, 5); ok {
		t.Fatal("attempt 0 should be invalid")
	}
}
