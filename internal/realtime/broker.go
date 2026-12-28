package realtime

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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
	Event     string            `json:"event"` // e.g., "new_reply", "notification", "reaction", "poll_update", "lounge_presence"
	Data      map[string]any    `json:"data,omitempty"`
	Meta      map[string]string `json:"meta,omitempty"`
	Timestamp time.Time         `json:"timestamp"`
	OriginID  string            `json:"origin_id,omitempty"`
}

// Broker fans out real-time messages to subscribed SSE clients across channels
// and tracks deduplicated real logged-in online users (excluding guests and demo/bot accounts).
type Broker struct {
	mu          sync.RWMutex
	subs        map[string]map[chan Message]struct{}
	onlineUsers map[int64]int // userID -> active SSE connection count
	pool        *pgxpool.Pool
	logger      *slog.Logger
	instanceID  string
	closed      bool
}

func NewBroker(logger *slog.Logger) *Broker {
	if logger == nil {
		logger = slog.Default()
	}
	var idBuf [8]byte
	_, _ = rand.Read(idBuf[:])
	return &Broker{
		subs:        make(map[string]map[chan Message]struct{}),
		onlineUsers: make(map[int64]int),
		logger:      logger,
		instanceID:  hex.EncodeToString(idBuf[:]),
	}
}

// AttachPostgres enables optional cross-instance PG NOTIFY publishing via pool.
func (b *Broker) AttachPostgres(pool *pgxpool.Pool) {
	b.mu.Lock()
	b.pool = pool
	b.mu.Unlock()
}

// Subscribe registers a listener without changing authenticated online user count.
func (b *Broker) Subscribe(channels ...string) (<-chan Message, func()) {
	return b.SubscribeWithUser(0, false, channels...)
}

// SubscribeWithUser registers an SSE listener and, when userID > 0 and countOnline is true,
// tracks that real human user in the deduplicated online presence set.
func (b *Broker) SubscribeWithUser(userID int64, countOnline bool, channels ...string) (<-chan Message, func()) {
	ch := make(chan Message, 24)
	presenceChanged := false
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
		if countOnline && userID > 0 {
			if b.onlineUsers[userID] == 0 {
				presenceChanged = true
			}
			b.onlineUsers[userID]++
		}
	}
	b.mu.Unlock()

	if presenceChanged {
		b.BroadcastLoungePresence()
	}

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			droppedUser := false
			b.mu.Lock()
			for _, name := range channels {
				if m, ok := b.subs[name]; ok {
					delete(m, ch)
					if len(m) == 0 {
						delete(b.subs, name)
					}
				}
			}
			if countOnline && userID > 0 {
				if n := b.onlineUsers[userID]; n <= 1 {
					delete(b.onlineUsers, userID)
					if n == 1 {
						droppedUser = true
					}
				} else {
					b.onlineUsers[userID] = n - 1
				}
			}
			b.mu.Unlock()
			close(ch)
			if droppedUser {
				b.BroadcastLoungePresence()
			}
		})
	}
	return ch, unsub
}

// OnlineUserCount returns the exact count of distinct real logged-in users currently connected.
func (b *Broker) OnlineUserCount() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.onlineUsers)
}

// BroadcastLoungePresence pushes the current real online human count to all lounge listeners.
func (b *Broker) BroadcastLoungePresence() {
	b.Publish(Message{
		Channel: "lounge",
		Event:   "lounge_presence",
		Data:    map[string]any{"online": b.OnlineUserCount()},
	})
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
	msg.OriginID = b.instanceID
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
		b.handlePgNotification(notif.Payload)
	}
}

func (b *Broker) handlePgNotification(payload string) {
	var msg Message
	if err := json.Unmarshal([]byte(payload), &msg); err != nil {
		return
	}
	// Skip self-originated echoes because PublishWithNotify already delivered locally.
	if msg.OriginID != "" && msg.OriginID == b.instanceID {
		return
	}
	msg.OriginID = ""
	b.dispatchLocal(msg)
}
