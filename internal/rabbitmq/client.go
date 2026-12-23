package rabbitmq

import (
	"context"
	"fmt"
	"sync"

	amqp "github.com/rabbitmq/amqp091-go"
)

// Client manages an AMQP connection, topology setup, and confirmed publishing.
type Client struct {
	conn     *amqp.Connection
	pubMu    sync.Mutex
	pubCh    *amqp.Channel
	confirms <-chan amqp.Confirmation
}

// Connect dials RabbitMQ, declares the FlowSync topology, and enables publisher confirms.
func Connect(url string) (*Client, error) {
	conn, err := amqp.Dial(url)
	if err != nil {
		return nil, fmt.Errorf("dial rabbitmq: %w", err)
	}

	ch, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("open channel: %w", err)
	}

	if err := DeclareTopology(ch); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return nil, err
	}

	if err := ch.Confirm(false); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return nil, fmt.Errorf("enable publisher confirms: %w", err)
	}
	confirms := ch.NotifyPublish(make(chan amqp.Confirmation, 16))

	return &Client{
		conn:     conn,
		pubCh:    ch,
		confirms: confirms,
	}, nil
}

// Publish sends a persistent JSON message and waits for broker confirmation.
func (c *Client) Publish(ctx context.Context, exchange, routingKey string, body []byte, headers amqp.Table) error {
	c.pubMu.Lock()
	defer c.pubMu.Unlock()

	err := c.pubCh.PublishWithContext(ctx, exchange, routingKey, false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		Headers:      headers,
		Body:         body,
	})
	if err != nil {
		return fmt.Errorf("publish to %s/%s: %w", exchange, routingKey, err)
	}

	select {
	case conf, ok := <-c.confirms:
		if !ok || !conf.Ack {
			return fmt.Errorf("broker nacked publish to %s/%s", exchange, routingKey)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// NewConsumerChannel opens a dedicated AMQP channel configured with manual-ack QoS prefetch.
func (c *Client) NewConsumerChannel(prefetch int) (*amqp.Channel, error) {
	ch, err := c.conn.Channel()
	if err != nil {
		return nil, fmt.Errorf("open consumer channel: %w", err)
	}
	if err := ch.Qos(prefetch, 0, false); err != nil {
		_ = ch.Close()
		return nil, fmt.Errorf("set qos: %w", err)
	}
	return ch, nil
}

// Close closes the publisher channel and underlying AMQP connection.
func (c *Client) Close() error {
	var firstErr error
	if c.pubCh != nil {
		if err := c.pubCh.Close(); err != nil {
			firstErr = err
		}
	}
	if c.conn != nil {
		if err := c.conn.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
