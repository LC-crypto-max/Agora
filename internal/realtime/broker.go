package realtime

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"sort"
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

// OnlineUser is a lightweight public summary of an authenticated human currently online.
type OnlineUser struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
}

type presenceEntry struct {
	user         OnlineUser
	conns        int
	offlineTimer *time.Timer
}

// Broker fans out real-time messages to subscribed SSE clients across channels
// and tracks deduplicated real logged-in online users (excluding guests and demo/bot accounts)
// with a configurable disconnect grace period so normal page navigations never cause count flicker.
type Broker struct {
	mu          sync.RWMutex
	subs        map[string]map[chan Message]struct{}
	onlineUsers map[int64]*presenceEntry
	gracePeriod time.Duration
	pool        *pgxpool.Pool
	logger      *slog.Logger
	instanceID  string
	closed      bool
}

const defaultDisconnectGrace = 8 * time.Second

func NewBroker(logger *slog.Logger) *Broker {
	if logger == nil {
		logger = slog.Default()
	}
	var idBuf [8]byte
	_, _ = rand.Read(idBuf[:])
	return &Broker{
		subs:        make(map[string]map[chan Message]struct{}),
		onlineUsers: make(map[int64]*presenceEntry),
		gracePeriod: defaultDisconnectGrace,
		logger:      logger,
		instanceID:  hex.EncodeToString(idBuf[:]),
	}
}

// SetDisconnectGracePeriod configures how long a user remains counted as online after their
// last SSE stream closes (to absorb page-to-page navigation reconnects without count jitter).
func (b *Broker) SetDisconnectGracePeriod(d time.Duration) {
	b.mu.Lock()
	b.gracePeriod = d
	b.mu.Unlock()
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
	return b.SubscribeWithProfile(OnlineUser{ID: userID}, countOnline, channels...)
}

// SubscribeWithProfile registers an SSE listener with user display metadata for transparent online presence.
func (b *Broker) SubscribeWithProfile(user OnlineUser, countOnline bool, channels ...string) (<-chan Message, func()) {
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
		if countOnline && user.ID > 0 {
			entry, exists := b.onlineUsers[user.ID]
			if !exists {
				b.onlineUsers[user.ID] = &presenceEntry{user: user, conns: 1}
				presenceChanged = true
			} else {
				if entry.offlineTimer != nil {
					entry.offlineTimer.Stop()
					entry.offlineTimer = nil
				}
				if user.Username != "" {
					entry.user.Username = user.Username
				}
				if user.DisplayName != "" {
					entry.user.DisplayName = user.DisplayName
				}
				entry.conns++
			}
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
			if countOnline && user.ID > 0 {
				if entry, ok := b.onlineUsers[user.ID]; ok {
					if entry.conns > 0 {
						entry.conns--
					}
					if entry.conns == 0 {
						if b.gracePeriod <= 0 {
							if entry.offlineTimer != nil {
								entry.offlineTimer.Stop()
								entry.offlineTimer = nil
							}
							delete(b.onlineUsers, user.ID)
							droppedUser = true
						} else {
							b.armOfflineTimerLocked(user.ID, entry, b.gracePeriod)
						}
					}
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

// TouchUser marks a real authenticated user as actively browsing (e.g. during SSR page load)
// with a short grace window so the initial rendered count matches the SSE connection 50ms later.
func (b *Broker) TouchUser(user OnlineUser) {
	if user.ID <= 0 {
		return
	}
	presenceChanged := false
	b.mu.Lock()
	if !b.closed && b.gracePeriod > 0 {
		entry, exists := b.onlineUsers[user.ID]
		if !exists {
			entry = &presenceEntry{user: user, conns: 0}
			b.onlineUsers[user.ID] = entry
			b.armOfflineTimerLocked(user.ID, entry, b.gracePeriod)
			presenceChanged = true
		} else {
			if user.Username != "" {
				entry.user.Username = user.Username
			}
			if user.DisplayName != "" {
				entry.user.DisplayName = user.DisplayName
			}
			if entry.conns == 0 {
				b.armOfflineTimerLocked(user.ID, entry, b.gracePeriod)
			}
		}
	}
	b.mu.Unlock()
	if presenceChanged {
		b.BroadcastLoungePresence()
	}
}

// MarkUserOffline immediately removes a user from online presence (e.g. on explicit logout or ban),
// bypassing the disconnect grace period.
func (b *Broker) MarkUserOffline(userID int64) {
	if userID <= 0 {
		return
	}
	removed := false
	b.mu.Lock()
	if entry, ok := b.onlineUsers[userID]; ok {
		if entry.offlineTimer != nil {
			entry.offlineTimer.Stop()
			entry.offlineTimer = nil
		}
		delete(b.onlineUsers, userID)
		removed = true
	}
	b.mu.Unlock()
	if removed {
		b.BroadcastLoungePresence()
	}
}

func (b *Broker) armOfflineTimerLocked(userID int64, entry *presenceEntry, delay time.Duration) {
	if entry.offlineTimer != nil {
		entry.offlineTimer.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		dropped := false
		b.mu.Lock()
		if cur, ok := b.onlineUsers[userID]; ok && cur == entry && cur.conns == 0 && cur.offlineTimer == timer {
			cur.offlineTimer = nil
			delete(b.onlineUsers, userID)
			dropped = true
		}
		b.mu.Unlock()
		if dropped {
			b.BroadcastLoungePresence()
		}
	})
	entry.offlineTimer = timer
}

// OnlineUserCount returns the exact count of distinct real logged-in users currently online.
func (b *Broker) OnlineUserCount() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.onlineUsers)
}

// OnlineUsers returns a deterministic snapshot of real logged-in users currently online.
func (b *Broker) OnlineUsers() []OnlineUser {
	b.mu.RLock()
	out := make([]OnlineUser, 0, len(b.onlineUsers))
	for _, entry := range b.onlineUsers {
		out = append(out, entry.user)
	}
	b.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].DisplayName != out[j].DisplayName {
			return out[i].DisplayName < out[j].DisplayName
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// BroadcastLoungePresence pushes the current real online human count & user list to all lounge listeners.
func (b *Broker) BroadcastLoungePresence() {
	users := b.OnlineUsers()
	b.Publish(Message{
		Channel: "lounge",
		Event:   "lounge_presence",
		Data: map[string]any{
			"online":       len(users),
			"online_users": users,
		},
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
