package realtime

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const pgChannelName = "agora_events"

// Message represents a single real-time event pushed over SSE.
type Message struct {
	Channel   string            `json:"channel"`
	Event     string            `json:"event"` // e.g., "new_reply", "notification", "reaction", "poll_update"
	Data      map[string]any    `json:"data,omitempty"`
	Meta      map[string]string `json:"meta,omitempty"`
	Timestamp time.Time         `json:"timestamp"`
}

// Broker fans out real-time messages to subscribed SSE clients across channels.
type Broker struct {
	mu     sync.RWMutex
	subs   map[string]map[chan Message]struct{}
	pool   *pgxpool.Pool
	logger *slog.Logger
	closed bool
}

func NewBroker(logger *slog.Logger) *Broker {
	if logger == nil {
		logger = slog.Default()
	}
	return &Broker{
		subs:   make(map[string]map[chan Message]struct{}),
		logger: logger,
	}
}

// AttachPostgres enables optional cross-instance PG NOTIFY publishing via pool.
func (b *Broker) AttachPostgres(pool *pgxpool.Pool) {
	b.mu.Lock()
	b.pool = pool
	b.mu.Unlock()
}

// Subscribe registers a listener on one or more channels and returns an event channel + unsubscribe func.
func (b *Broker) Subscribe(channels ...string) (<-chan Message, func()) {
	ch := make(chan Message, 24)
	b.mu.Lock()
	if !b.closed {
		for _, name := range channels {
			if name == "" {
				continue
			}
			if b.subs[name] == nil {
				b.subs[name] = make(map[chan Message]struct{})
			}
			b.subs[name][ch] = struct{}{}
		}
	}
	b.mu.Unlock()

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			b.mu.Lock()
			for _, name := range channels {
				if m, ok := b.subs[name]; ok {
					delete(m, ch)
					if len(m) == 0 {
						delete(b.subs, name)
					}
				}
			}
			b.mu.Unlock()
			close(ch)
		})
	}
	return ch, unsub
}

// Publish delivers a message to local subscribers immediately (non-blocking drop on slow clients).
func (b *Broker) Publish(msg Message) {
	if msg.Timestamp.IsZero() {
		msg.Timestamp = time.Now()
	}
	b.dispatchLocal(msg)
}

// PublishWithNotify delivers locally and also fires pg_notify when a PostgreSQL pool is attached.
func (b *Broker) PublishWithNotify(ctx context.Context, msg Message) {
	if msg.Timestamp.IsZero() {
		msg.Timestamp = time.Now()
	}
	b.dispatchLocal(msg)

	b.mu.RLock()
	pool := b.pool
	b.mu.RUnlock()
	if pool == nil {
		return
	}
	raw, err := json.Marshal(msg)
	if err != nil || len(raw) > 7500 {
		return
	}
	nCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, _ = pool.Exec(nCtx, `SELECT pg_notify($1, $2)`, pgChannelName, string(raw))
}

func (b *Broker) dispatchLocal(msg Message) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.closed {
		return
	}
	for ch := range b.subs[msg.Channel] {
		select {
		case ch <- msg:
		default:
			// Drop if client buffer is full to never block writers.
		}
	}
}

// SubscriberCount returns active local subscriber count on a channel (useful for tests, live presence & telemetry).
func (b *Broker) SubscriberCount(channel string) int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.subs[channel])
}

// BroadcastPresence notifies all listeners on a post channel of the current live co-reading count.
func (b *Broker) BroadcastPresence(channel string) {
	if channel == "" {
		return
	}
	cnt := b.SubscriberCount(channel)
	b.Publish(Message{
		Channel: channel,
		Event:   "presence",
		Data:    map[string]any{"channel": channel, "readers": cnt},
	})
}

// StartPostgresListener runs a single shared LISTEN connection with exponential backoff reconnect.
func (b *Broker) StartPostgresListener(ctx context.Context, dsn string) {
	if dsn == "" {
		return
	}
	go func() {
		backoff := time.Second
		for {
			if ctx.Err() != nil {
				return
			}
			err := b.listenOnce(ctx, dsn)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				b.logger.Warn("postgres realtime listener disconnected, retrying", "error", err, "backoff", backoff)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			if backoff < 15*time.Second {
				backoff *= 2
			}
		}
	}()
}

func (b *Broker) listenOnce(ctx context.Context, dsn string) error {
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())

	if _, err := conn.Exec(ctx, "LISTEN "+pgChannelName); err != nil {
		return err
	}
	for {
		notif, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		var msg Message
		if err := json.Unmarshal([]byte(notif.Payload), &msg); err != nil {
			continue
		}
		b.dispatchLocal(msg)
	}
}
