package store

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LC-crypto-max/agora/internal/model"
)

type memCache struct {
	mu      sync.Mutex
	kv      map[string][]byte
	hashes  map[string]map[string]int64
	failGet bool
}

func newMemCache() *memCache {
	return &memCache{
		kv:     make(map[string][]byte),
		hashes: make(map[string]map[string]int64),
	}
}

func (m *memCache) Name() string               { return "mem-test" }
func (m *memCache) Ping(context.Context) error { return nil }
func (m *memCache) Close() error               { return nil }

func (m *memCache) Get(_ context.Context, key string) ([]byte, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failGet {
		return nil, false, errors.New("redis down")
	}
	v, ok := m.kv[key]
	if !ok {
		return nil, false, nil
	}
	cp := make([]byte, len(v))
	copy(cp, v)
	return cp, true, nil
}

func (m *memCache) Set(_ context.Context, key string, val []byte, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make([]byte, len(val))
	copy(cp, val)
	m.kv[key] = cp
	return nil
}

func (m *memCache) Del(_ context.Context, keys ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, k := range keys {
		delete(m.kv, k)
	}
	return nil
}

func (m *memCache) Incr(_ context.Context, key string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var n int64
	if raw, ok := m.kv[key]; ok {
		n, _ = strconv.ParseInt(string(raw), 10, 64)
	}
	n++
	m.kv[key] = []byte(strconv.FormatInt(n, 10))
	return n, nil
}

func (m *memCache) HIncrBy(_ context.Context, key, field string, delta int64) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hashes[key] == nil {
		m.hashes[key] = make(map[string]int64)
	}
	m.hashes[key][field] += delta
	return m.hashes[key][field], nil
}

func (m *memCache) HGetAllAndDelete(_ context.Context, key string) (map[string]int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.hashes[key]
	delete(m.hashes, key)
	out := make(map[string]int64, len(h))
	for k, v := range h {
		out[k] = v
	}
	return out, nil
}

func (m *memCache) RateLimitAllow(_ context.Context, _ string, _ int, _ time.Duration) (bool, int, error) {
	return true, 0, nil
}

type fakeBaseStore struct {
	Store
	mu             sync.Mutex
	post           model.Post
	postGets       atomic.Int64
	listCalls      atomic.Int64
	flushedBatches int
	flushedViews   map[int64]int64
	delay          time.Duration
}

func (f *fakeBaseStore) GetPostByID(_ context.Context, id int64, _ int64, incrementViews bool) (*model.Post, error) {
	if f.delay > 0 {
		time.Sleep(f.delay)
	}
	f.postGets.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if incrementViews {
		f.post.ViewCount++
	}
	cp := f.post
	cp.ID = id
	return &cp, nil
}

func (f *fakeBaseStore) ListPosts(_ context.Context, _ model.PostFilter) ([]model.Post, int, error) {
	f.listCalls.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	return []model.Post{f.post}, 1, nil
}

func (f *fakeBaseStore) UpdatePost(_ context.Context, post *model.Post) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.post.Title = post.Title
	return nil
}

func (f *fakeBaseStore) BatchAddPostViews(_ context.Context, deltas map[int64]int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.flushedBatches++
	if f.flushedViews == nil {
		f.flushedViews = make(map[int64]int64)
	}
	for id, inc := range deltas {
		f.flushedViews[id] += inc
		if id == f.post.ID {
			f.post.ViewCount += int(inc)
		}
	}
	return nil
}

func TestCachedStoreSingleflightAndViewBuffering(t *testing.T) {
	ctx := context.Background()
	mc := newMemCache()
	base := &fakeBaseStore{
		post:  model.Post{ID: 42, Title: "High Concurrency Go", ViewCount: 10},
		delay: 15 * time.Millisecond,
	}
	cs := NewCachedStore(base, mc, nil)

	const concurrency = 40
	var wg sync.WaitGroup
	wg.Add(concurrency)
	for range concurrency {
		go func() {
			defer wg.Done()
			p, err := cs.GetPostByID(ctx, 42, 0, true)
			if err != nil {
				t.Errorf("GetPostByID error: %v", err)
				return
			}
			if p.Title != "High Concurrency Go" {
				t.Errorf("unexpected title: %s", p.Title)
			}
		}()
	}
	wg.Wait()

	// Singleflight collapses all 40 cold concurrent reads into 1 DB query.
	if got := base.postGets.Load(); got != 1 {
		t.Fatalf("expected 1 DB hit with singleflight, got %d", got)
	}

	// Next read hits Redis directly without touching DB.
	p, err := cs.GetPostByID(ctx, 42, 0, true)
	if err != nil {
		t.Fatalf("cached GetPostByID error: %v", err)
	}
	if got := base.postGets.Load(); got != 1 {
		t.Fatalf("expected still 1 DB hit after warm read, got %d", got)
	}
	if p.ViewCount != 10+concurrency+1 {
		t.Fatalf("expected view count %d, got %d", 10+concurrency+1, p.ViewCount)
	}

	// Flush views batches all 41 increments into 1 SQL batch call.
	if err := cs.FlushViews(ctx); err != nil {
		t.Fatalf("FlushViews error: %v", err)
	}
	if base.flushedBatches != 1 || base.flushedViews[42] != concurrency+1 {
		t.Fatalf("unexpected flush result: batches=%d views=%v", base.flushedBatches, base.flushedViews)
	}
}

func TestCachedStoreInvalidatesOnMutationAndFailsOpen(t *testing.T) {
	ctx := context.Background()
	mc := newMemCache()
	base := &fakeBaseStore{
		post: model.Post{ID: 7, Title: "v1"},
	}
	cs := NewCachedStore(base, mc, nil)

	// Populate list cache.
	posts, _, err := cs.ListPosts(ctx, model.PostFilter{Sort: "hot", Limit: 20})
	if err != nil || len(posts) != 1 || posts[0].Title != "v1" {
		t.Fatalf("unexpected initial list: %+v, %v", posts, err)
	}
	// Second read hits cache.
	_, _, _ = cs.ListPosts(ctx, model.PostFilter{Sort: "hot", Limit: 20})
	if got := base.listCalls.Load(); got != 1 {
		t.Fatalf("expected 1 DB list call before mutation, got %d", got)
	}

	// Mutation bumps epoch & invalidates cache.
	if err := cs.UpdatePost(ctx, &model.Post{ID: 7, Title: "v2"}); err != nil {
		t.Fatalf("UpdatePost failed: %v", err)
	}
	posts, _, err = cs.ListPosts(ctx, model.PostFilter{Sort: "hot", Limit: 20})
	if err != nil || posts[0].Title != "v2" {
		t.Fatalf("expected fresh title v2 after invalidation, got %+v, %v", posts, err)
	}
	if got := base.listCalls.Load(); got != 2 {
		t.Fatalf("expected 2 DB list calls after mutation, got %d", got)
	}

	// Fail-open when Redis errors out.
	mc.failGet = true
	posts, _, err = cs.ListPosts(ctx, model.PostFilter{Sort: "hot", Limit: 20})
	if err != nil || posts[0].Title != "v2" {
		t.Fatalf("expected fail-open fallback to DB, got %+v, %v", posts, err)
	}
	if cs.CacheStats().Fallbacks == 0 {
		t.Fatalf("expected fallback counter > 0")
	}
}
