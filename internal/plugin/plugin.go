package plugin

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/LC-crypto-max/agora/internal/cache"
)

type Event struct {
	Type      string            `json:"type"`
	Actor     string            `json:"actor"`
	Summary   string            `json:"summary"`
	Meta      map[string]string `json:"meta,omitempty"`
	Timestamp time.Time         `json:"timestamp"`
}

type Info struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	HasHTTP     bool   `json:"has_http_middleware"`
}

// Plugin is the playground extension interface for Agora.
// Contributors can implement event listeners and/or HTTP middleware without modifying core handlers.
type Plugin interface {
	Name() string
	Description() string
	HasMiddleware() bool
	OnEvent(ctx context.Context, evt Event)
	Middleware(next http.Handler) http.Handler
}

type Registry struct {
	mu      sync.RWMutex
	plugins []Plugin
}

func NewRegistry(initial ...Plugin) *Registry {
	r := &Registry{}
	for _, p := range initial {
		r.Register(p)
	}
	return r
}

func (r *Registry) Register(p Plugin) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.plugins = append(r.plugins, p)
}

func (r *Registry) List() []Info {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Info, 0, len(r.plugins))
	for _, p := range r.plugins {
		out = append(out, Info{
			Name:        p.Name(),
			Description: p.Description(),
			HasHTTP:     p.HasMiddleware(),
		})
	}
	return out
}

func (r *Registry) Emit(ctx context.Context, evt Event) {
	if evt.Timestamp.IsZero() {
		evt.Timestamp = time.Now()
	}
	r.mu.RLock()
	plugins := make([]Plugin, len(r.plugins))
	copy(plugins, r.plugins)
	r.mu.RUnlock()

	for _, p := range plugins {
		p.OnEvent(ctx, evt)
	}
}

func (r *Registry) Wrap(handler http.Handler) http.Handler {
	r.mu.RLock()
	defer r.mu.RUnlock()
	wrapped := handler
	for i := len(r.plugins) - 1; i >= 0; i-- {
		if mw := r.plugins[i].Middleware(wrapped); mw != nil {
			wrapped = mw
		}
	}
	return wrapped
}

// ActivityAuditPlugin keeps a bounded in-memory ring buffer of recent forum events for /playground.
type ActivityAuditPlugin struct {
	mu       sync.RWMutex
	capacity int
	events   []Event
}

func NewActivityAuditPlugin(capacity int) *ActivityAuditPlugin {
	if capacity <= 0 {
		capacity = 50
	}
	return &ActivityAuditPlugin{
		capacity: capacity,
		events:   make([]Event, 0, capacity),
	}
}

func (p *ActivityAuditPlugin) Name() string        { return "activity-audit" }
func (p *ActivityAuditPlugin) HasMiddleware() bool { return false }
func (p *ActivityAuditPlugin) Description() string {
	return "监听注册、登录、发帖、评论、点赞与搜索事件，并在 /playground 展示最近的社区活动"
}

func (p *ActivityAuditPlugin) OnEvent(_ context.Context, evt Event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.events) >= p.capacity {
		copy(p.events, p.events[1:])
		p.events[len(p.events)-1] = evt
		return
	}
	p.events = append(p.events, evt)
}

func (p *ActivityAuditPlugin) Middleware(next http.Handler) http.Handler {
	return next
}

func (p *ActivityAuditPlugin) RecentEvents(limit int) []Event {
	p.mu.RLock()
	defer p.mu.RUnlock()
	n := len(p.events)
	if limit <= 0 || limit > n {
		limit = n
	}
	out := make([]Event, 0, limit)
	for i := n - 1; i >= n-limit; i-- {
		out = append(out, p.events[i])
	}
	return out
}

// RateLimiterPlugin applies a lightweight sliding-window rate limit on write endpoints.
// When an optional Redis backend is attached, limits are enforced atomically in Redis with
// automatic fail-open fallback to local memory.
type RateLimiterPlugin struct {
	mu        sync.Mutex
	maxReq    int
	window    time.Duration
	buckets   map[string][]time.Time
	nextSweep time.Time
	backend   cache.Backend
}

func NewRateLimiterPlugin(maxReq int, window time.Duration) *RateLimiterPlugin {
	return NewRedisRateLimiterPlugin(maxReq, window, nil)
}

func NewRedisRateLimiterPlugin(maxReq int, window time.Duration, backend cache.Backend) *RateLimiterPlugin {
	if maxReq <= 0 {
		maxReq = 40
	}
	if window <= 0 {
		window = time.Minute
	}
	return &RateLimiterPlugin{
		maxReq:  maxReq,
		window:  window,
		buckets: make(map[string][]time.Time),
		backend: backend,
	}
}

func (p *RateLimiterPlugin) Name() string        { return "write-rate-limiter" }
func (p *RateLimiterPlugin) HasMiddleware() bool { return true }
func (p *RateLimiterPlugin) Description() string {
	if p.backend != nil {
		return "基于 Redis 原子计数的分布式防刷限流中间件（断连自动降级本地滑动窗口），保护登录、发帖与搜索接口"
	}
	return "基于滑动时间窗口的写接口防刷中间件，保护登录、注册、发帖与回帖接口"
}

func (p *RateLimiterPlugin) OnEvent(_ context.Context, _ Event) {}

func (p *RateLimiterPlugin) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		isSearch := r.URL.Path == "/search" || r.URL.Path == "/api/v1/search"
		if r.Method != http.MethodPost && !isSearch {
			next.ServeHTTP(w, r)
			return
		}
		key := clientIP(r)
		limit := p.maxReq
		if isSearch {
			key = "search:" + key
		} else if r.URL.Path == "/login" || r.URL.Path == "/register" || r.URL.Path == "/forgot-password" || r.URL.Path == "/api/v1/auth/email-code" {
			key = "auth:" + key
			limit = min(10, limit)
		} else if r.URL.Path == "/api/v1/lounge" {
			key = "lounge:" + key
			limit = min(15, limit)
		}

		if p.backend != nil {
			allowed, retryAfter, err := p.backend.RateLimitAllow(r.Context(), "agora:rl:"+key, limit, p.window)
			if err == nil {
				if !allowed {
					w.Header().Set("Retry-After", strconv.Itoa(max(1, retryAfter)))
					http.Error(w, "请求过于频繁，请稍后再试（已触发 write-rate-limiter 插件保护）", http.StatusTooManyRequests)
					return
				}
				next.ServeHTTP(w, r)
				return
			}
		}
		now := time.Now()
		cutoff := now.Add(-p.window)

		p.mu.Lock()
		if !now.Before(p.nextSweep) {
			for k, v := range p.buckets {
				if len(v) == 0 || !v[len(v)-1].After(cutoff) {
					delete(p.buckets, k)
				}
			}
			p.nextSweep = now.Add(p.window)
		}
		times := p.buckets[key]
		kept := times[:0]
		for _, ts := range times {
			if ts.After(cutoff) {
				kept = append(kept, ts)
			}
		}
		if len(kept) >= limit {
			p.buckets[key] = kept
			p.mu.Unlock()
			retryAfter := 1
			if len(kept) > 0 {
				if sec := int(kept[0].Add(p.window).Sub(now)/time.Second) + 1; sec > 1 {
					retryAfter = sec
				}
			}
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			http.Error(w, "请求过于频繁，请稍后再试（已触发 write-rate-limiter 插件保护）", http.StatusTooManyRequests)
			return
		}
		p.buckets[key] = append(kept, now)
		p.mu.Unlock()

		next.ServeHTTP(w, r)
	})
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
