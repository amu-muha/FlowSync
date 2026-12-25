package websocket

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"flowsync/internal/rabbitmq"
)

type fanoutMessage struct {
	EventID string          `json:"eventId"`
	Event   string          `json:"event"`
	UserID  uuid.UUID       `json:"userId"`
	Data    json.RawMessage `json:"data"`
}

// StartFanoutBridge consumes real-time notification broadcasts from RabbitMQ's
// notifications.fanout exchange and dispatches them to matching user rooms in the Hub.
func StartFanoutBridge(ctx context.Context, mq *rabbitmq.Client, hub *Hub, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.Default()
	}

	ch, err := mq.NewConsumerChannel(50)
	if err != nil {
		return fmt.Errorf("open fanout consumer channel: %w", err)
	}
	defer func() { _ = ch.Close() }()

	// Exclusive auto-delete queue ensures every API instance receives all broadcasts.
	q, err := ch.QueueDeclare("", false, true, true, false, nil)
	if err != nil {
		return fmt.Errorf("declare exclusive fanout queue: %w", err)
	}
	if err := ch.QueueBind(q.Name, "", rabbitmq.ExchangeNotifications, false, nil); err != nil {
		return fmt.Errorf("bind fanout queue: %w", err)
	}

	deliveries, err := ch.Consume(q.Name, "", true, true, false, false, nil)
	if err != nil {
		return fmt.Errorf("consume fanout queue: %w", err)
	}

	logger.Info("websocket fanout bridge started", "queue", q.Name, "exchange", rabbitmq.ExchangeNotifications)

	for {
		select {
		case <-ctx.Done():
			logger.Info("websocket fanout bridge stopping")
			return nil
		case msg, ok := <-deliveries:
			if !ok {
				return fmt.Errorf("fanout delivery channel closed")
			}
			dispatchFanoutPayload(hub, msg.Body, logger)
		}
	}
}

func dispatchFanoutPayload(hub *Hub, raw []byte, logger *slog.Logger) {
	var parsed fanoutMessage
	if err := json.Unmarshal(raw, &parsed); err != nil {
		logger.Warn("invalid fanout ws payload", "error", err)
		return
	}
	if parsed.UserID == uuid.Nil {
		return
	}

	outbound, err := json.Marshal(map[string]any{
		"eventId": parsed.EventID,
		"event":   parsed.Event,
		"data":    parsed.Data,
	})
	if err != nil {
		return
	}
	hub.SendToUser(parsed.UserID, outbound)
}

