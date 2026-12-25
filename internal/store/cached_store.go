package store

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/LC-crypto-max/agora/internal/cache"
	"github.com/LC-crypto-max/agora/internal/model"
)

const (
	keyCategories   = "agora:c:categories"
	keyStats        = "agora:c:stats"
	keyTopUsersPref = "agora:c:top_users:"
	keyHotTagsPref  = "agora:c:hot_tags:"
	keyGraphPref    = "agora:c:graph:"
	keyPostPref     = "agora:c:post:"
	keyCommentsPref = "agora:c:comments:"
	keyListEpoch    = "agora:e:posts"
	keyListPref     = "agora:c:list:"
	keyViewsPending = "agora:v:pending"
)

type viewBatchFlusher interface {
	BatchAddPostViews(ctx context.Context, deltas map[int64]int64) error
}

// CacheStatsProvider is implemented by CachedStore for lightweight /healthz telemetry.
type CacheStatsProvider interface {
	CacheStats() cache.StatsSnapshot
}

type cachedListPayload struct {
	Posts []model.Post `json:"posts"`
	Total int          `json:"total"`
}

// CachedStore wraps any Store with a fail-open Redis read-through cache,
// singleflight stampede protection, and write-behind view count buffering.
type CachedStore struct {
	Store
	cache   cache.Backend
	logger  *slog.Logger
	sf      singleflight.Group
	flusher viewBatchFlusher

	hits         atomic.Int64
	misses       atomic.Int64
	fallbacks    atomic.Int64
	viewsFlushed atomic.Int64
}

func NewCachedStore(base Store, backend cache.Backend, logger *slog.Logger) *CachedStore {
	if logger == nil {
		logger = slog.Default()
	}
	cs := &CachedStore{
		Store:  base,
		cache:  backend,
		logger: logger,
	}
	if f, ok := base.(viewBatchFlusher); ok {
		cs.flusher = f
	}
	return cs
}

func (c *CachedStore) CacheStats() cache.StatsSnapshot {
	hits := c.hits.Load()
	misses := c.misses.Load()
	var rate float64
	if total := hits + misses; total > 0 {
		rate = float64(hits) / float64(total)
	}
	return cache.StatsSnapshot{
		Enabled:      true,
		Backend:      c.cache.Name(),
		Hits:         hits,
		Misses:       misses,
		Fallbacks:    c.fallbacks.Load(),
		HitRate:      rate,
		ViewsFlushed: c.viewsFlushed.Load(),
	}
}

// StartViewFlusher periodically flushes buffered view counts to PostgreSQL and
// performs one final flush when ctx is cancelled during graceful shutdown.
func (c *CachedStore) StartViewFlusher(ctx context.Context, interval time.Duration) {
	if c.flusher == nil {
		return
	}
	if interval <= 0 {
		interval = 10 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = c.FlushViews(flushCtx)
			cancel()
			return
		case <-ticker.C:
			flushCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			_ = c.FlushViews(flushCtx)
			cancel()
		}
	}
}

// FlushViews atomically drains buffered view increments from Redis and writes them to Postgres.
func (c *CachedStore) FlushViews(ctx context.Context) error {
	if c.flusher == nil {
		return nil
	}
	raw, err := c.cache.HGetAllAndDelete(ctx, keyViewsPending)
	if err != nil {
		c.fallbacks.Add(1)
		return err
	}
	if len(raw) == 0 {
		return nil
	}
	deltas := make(map[int64]int64, len(raw))
	var total int64
	for k, v := range raw {
		id, err := strconv.ParseInt(k, 10, 64)
		if err == nil && id > 0 && v > 0 {
			deltas[id] = v
			total += v
		}
	}
	if len(deltas) == 0 {
		return nil
	}
	if err := c.flusher.BatchAddPostViews(ctx, deltas); err != nil {
		// Re-queue failed increments so counts are not silently lost.
		for id, inc := range deltas {
			_, _ = c.cache.HIncrBy(ctx, keyViewsPending, strconv.FormatInt(id, 10), inc)
		}
		c.logger.Warn("flush buffered post views failed", "error", err)
		return err
	}
	c.viewsFlushed.Add(total)
	return nil
}

func (c *CachedStore) readThrough(ctx context.Context, key string, ttl time.Duration, dest any, loader func(context.Context) (any, error)) error {
	if raw, ok, err := c.cache.Get(ctx, key); err == nil && ok {
		if uErr := json.Unmarshal(raw, dest); uErr == nil {
			c.hits.Add(1)
			return nil
		}
	} else if err != nil {
		c.fallbacks.Add(1)
	}

	c.misses.Add(1)
	val, err, _ := c.sf.Do(key, func() (any, error) {
		v, lErr := loader(ctx)
		if lErr != nil {
			return nil, lErr
		}
		if encoded, mErr := json.Marshal(v); mErr == nil {
			_ = c.cache.Set(ctx, key, encoded, ttl)
		}
		return v, nil
	})
	if err != nil {
		return err
	}
	// Re-encode/decode only if direct type assignment does not apply, or assign cleanly via JSON roundtrip.
	encoded, err := json.Marshal(val)
	if err != nil {
		return err
	}
	return json.Unmarshal(encoded, dest)
}

func (c *CachedStore) postsEpoch(ctx context.Context) string {
	raw, ok, err := c.cache.Get(ctx, keyListEpoch)
	if err != nil {
		c.fallbacks.Add(1)
		return "0"
	}
	if !ok || len(raw) == 0 {
		return "0"
	}
	return string(raw)
}

func (c *CachedStore) bumpPostsEpoch(ctx context.Context) {
	if _, err := c.cache.Incr(ctx, keyListEpoch); err != nil {
		c.fallbacks.Add(1)
	}
}

func (c *CachedStore) invalidatePost(ctx context.Context, postID int64) {
	keys := []string{
		keyStats,
		keyCategories,
		keyHotTagsPref + "18",
		keyHotTagsPref + "20",
		keyHotTagsPref + "24",
		keyGraphPref + "80",
		keyGraphPref + "120",
		keyGraphPref + "200",
	}
	if postID > 0 {
		keys = append(keys,
			keyPostPref+strconv.FormatInt(postID, 10),
			keyCommentsPref+strconv.FormatInt(postID, 10),
		)
	}
	_ = c.cache.Del(ctx, keys...)
	c.bumpPostsEpoch(ctx)
}

func (c *CachedStore) invalidateUsers(ctx context.Context) {
	_ = c.cache.Del(ctx,
		keyStats,
		keyTopUsersPref+"5",
		keyTopUsersPref+"6",
		keyTopUsersPref+"10",
		keyTopUsersPref+"20",
	)
}

// ---------- Cached High-QPS Reads ----------

func (c *CachedStore) ListCategories(ctx context.Context) ([]model.Category, error) {
	var out []model.Category
	err := c.readThrough(ctx, keyCategories, 2*time.Minute, &out, func(ctx context.Context) (any, error) {
		return c.Store.ListCategories(ctx)
	})
	return out, err
}

func (c *CachedStore) Stats(ctx context.Context) (model.ForumStats, error) {
	var out model.ForumStats
	err := c.readThrough(ctx, keyStats, 45*time.Second, &out, func(ctx context.Context) (any, error) {
		return c.Store.Stats(ctx)
	})
	return out, err
}

func (c *CachedStore) ListTopUsersByXP(ctx context.Context, limit int) ([]model.User, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	var out []model.User
	key := keyTopUsersPref + strconv.Itoa(limit)
	err := c.readThrough(ctx, key, 60*time.Second, &out, func(ctx context.Context) (any, error) {
		return c.Store.ListTopUsersByXP(ctx, limit)
	})
	return out, err
}

func (c *CachedStore) ListHotTags(ctx context.Context, limit int) ([]model.TagStat, error) {
	if limit <= 0 || limit > 40 {
		limit = 18
	}
	var out []model.TagStat
	key := keyHotTagsPref + strconv.Itoa(limit)
	err := c.readThrough(ctx, key, 90*time.Second, &out, func(ctx context.Context) (any, error) {
		return c.Store.ListHotTags(ctx, limit)
	})
	return out, err
}

func (c *CachedStore) GetKnowledgeGraph(ctx context.Context, limit int) (model.KnowledgeGraph, error) {
	if limit <= 0 || limit > 200 {
		limit = 80
	}
	var out model.KnowledgeGraph
	key := keyGraphPref + strconv.Itoa(limit)
	err := c.readThrough(ctx, key, 60*time.Second, &out, func(ctx context.Context) (any, error) {
		return c.Store.GetKnowledgeGraph(ctx, limit)
	})
	return out, err
}

func (c *CachedStore) ListPosts(ctx context.Context, filter model.PostFilter) ([]model.Post, int, error) {
	// Only cache public/anonymous feed views (zero cross-user LikedByViewer / BookmarkedByViewer leakage).
	if filter.ViewerID != 0 || filter.FollowingOnly || filter.BookmarkedOnly || filter.Offset > 60 {
		return c.Store.ListPosts(ctx, filter)
	}
	epoch := c.postsEpoch(ctx)
	key := fmt.Sprintf("%s%s:%s:%s:%s:%s:%s:%t:%t:%d:%d",
		keyListPref, epoch, filter.CategorySlug, filter.PostType, filter.SeriesName,
		filter.Tag, filter.Sort, filter.Unanswered, filter.Featured, filter.Limit, filter.Offset)

	var payload cachedListPayload
	err := c.readThrough(ctx, key, 20*time.Second, &payload, func(ctx context.Context) (any, error) {
		posts, total, err := c.Store.ListPosts(ctx, filter)
		if err != nil {
			return nil, err
		}
		return cachedListPayload{Posts: posts, Total: total}, nil
	})
	return payload.Posts, payload.Total, err
}

func (c *CachedStore) GetPostByID(ctx context.Context, id int64, viewerID int64, incrementViews bool) (*model.Post, error) {
	// Buffer view increments in Redis to avoid PostgreSQL hot-row lock contention on viral posts.
	var pendingViews int64
	if incrementViews && c.flusher != nil {
		if v, err := c.cache.HIncrBy(ctx, keyViewsPending, strconv.FormatInt(id, 10), 1); err == nil {
			pendingViews = v
			incrementViews = false
		} else {
			c.fallbacks.Add(1)
		}
	}

	if viewerID != 0 {
		p, err := c.Store.GetPostByID(ctx, id, viewerID, incrementViews)
		if err == nil && p != nil && pendingViews > 0 {
			p.ViewCount += int(pendingViews)
		}
		return p, err
	}

	var post model.Post
	key := keyPostPref + strconv.FormatInt(id, 10)
	err := c.readThrough(ctx, key, 20*time.Second, &post, func(ctx context.Context) (any, error) {
		return c.Store.GetPostByID(ctx, id, 0, incrementViews)
	})
	if err != nil {
		return nil, err
	}
	if pendingViews > 0 {
		post.ViewCount += int(pendingViews)
	}
	return &post, nil
}

func (c *CachedStore) ListCommentsByPost(ctx context.Context, postID int64) ([]model.Comment, error) {
	var out []model.Comment
	key := keyCommentsPref + strconv.FormatInt(postID, 10)
	err := c.readThrough(ctx, key, 15*time.Second, &out, func(ctx context.Context) (any, error) {
		return c.Store.ListCommentsByPost(ctx, postID)
	})
	return out, err
}

// ---------- Write-Through Invalidations ----------

func (c *CachedStore) CreatePost(ctx context.Context, post *model.Post) error {
	if err := c.Store.CreatePost(ctx, post); err != nil {
		return err
	}
	c.invalidatePost(ctx, post.ID)
	return nil
}

func (c *CachedStore) UpdatePost(ctx context.Context, post *model.Post) error {
	if err := c.Store.UpdatePost(ctx, post); err != nil {
		return err
	}
	c.invalidatePost(ctx, post.ID)
	return nil
}

func (c *CachedStore) DeletePost(ctx context.Context, postID int64) error {
	if err := c.Store.DeletePost(ctx, postID); err != nil {
		return err
	}
	c.invalidatePost(ctx, postID)
	return nil
}

func (c *CachedStore) SetPostPinned(ctx context.Context, postID int64, pinned bool) error {
	if err := c.Store.SetPostPinned(ctx, postID, pinned); err != nil {
		return err
	}
	c.invalidatePost(ctx, postID)
	return nil
}

func (c *CachedStore) SetPostLocked(ctx context.Context, postID int64, locked bool) error {
	if err := c.Store.SetPostLocked(ctx, postID, locked); err != nil {
		return err
	}
	c.invalidatePost(ctx, postID)
	return nil
}

func (c *CachedStore) SetPostFeatured(ctx context.Context, postID int64, featured bool) error {
	if err := c.Store.SetPostFeatured(ctx, postID, featured); err != nil {
		return err
	}
	c.invalidatePost(ctx, postID)
	return nil
}

func (c *CachedStore) SetAcceptedComment(ctx context.Context, postID int64, commentID *int64) error {
	if err := c.Store.SetAcceptedComment(ctx, postID, commentID); err != nil {
		return err
	}
	c.invalidatePost(ctx, postID)
	return nil
}

func (c *CachedStore) TogglePostLike(ctx context.Context, postID, userID int64) (bool, int, error) {
	liked, cnt, err := c.Store.TogglePostLike(ctx, postID, userID)
	if err == nil {
		c.invalidatePost(ctx, postID)
	}
	return liked, cnt, err
}

func (c *CachedStore) ToggleReaction(ctx context.Context, targetType string, targetID, userID int64, emoji string) (bool, []model.ReactionSummary, error) {
	reacted, sums, err := c.Store.ToggleReaction(ctx, targetType, targetID, userID, emoji)
	if err == nil {
		if targetType == "post" {
			c.invalidatePost(ctx, targetID)
		} else {
			c.bumpPostsEpoch(ctx)
		}
	}
	return reacted, sums, err
}

func (c *CachedStore) ToggleBookmark(ctx context.Context, postID, userID int64) (bool, int, error) {
	bm, cnt, err := c.Store.ToggleBookmark(ctx, postID, userID)
	if err == nil {
		c.invalidatePost(ctx, postID)
	}
	return bm, cnt, err
}

func (c *CachedStore) CreateComment(ctx context.Context, comment *model.Comment) error {
	if err := c.Store.CreateComment(ctx, comment); err != nil {
		return err
	}
	c.invalidatePost(ctx, comment.PostID)
	return nil
}

func (c *CachedStore) DeleteComment(ctx context.Context, commentID int64) error {
	var postID int64
	if cm, err := c.Store.GetCommentByID(ctx, commentID); err == nil && cm != nil {
		postID = cm.PostID
	}
	if err := c.Store.DeleteComment(ctx, commentID); err != nil {
		return err
	}
	c.invalidatePost(ctx, postID)
	return nil
}

func (c *CachedStore) ToggleCommentLike(ctx context.Context, commentID, userID int64) (bool, int, int64, error) {
	liked, cnt, authorID, err := c.Store.ToggleCommentLike(ctx, commentID, userID)
	if err == nil {
		if cm, gErr := c.Store.GetCommentByID(ctx, commentID); gErr == nil && cm != nil {
			_ = c.cache.Del(ctx, keyCommentsPref+strconv.FormatInt(cm.PostID, 10))
		}
	}
	return liked, cnt, authorID, err
}

func (c *CachedStore) CreateUser(ctx context.Context, user *model.User) error {
	if err := c.Store.CreateUser(ctx, user); err != nil {
		return err
	}
	c.invalidateUsers(ctx)
	return nil
}

func (c *CachedStore) UpdateUserProfile(ctx context.Context, userID int64, displayName, bio string) error {
	if err := c.Store.UpdateUserProfile(ctx, userID, displayName, bio); err != nil {
		return err
	}
	c.invalidateUsers(ctx)
	c.bumpPostsEpoch(ctx)
	return nil
}

func (c *CachedStore) DailyCheckIn(ctx context.Context, userID int64) (model.CheckInResult, error) {
	res, err := c.Store.DailyCheckIn(ctx, userID)
	if err == nil {
		c.invalidateUsers(ctx)
	}
	return res, err
}

func (c *CachedStore) AddUserXP(ctx context.Context, userID int64, delta int) (int, error) {
	xp, err := c.Store.AddUserXP(ctx, userID, delta)
	if err == nil {
		c.invalidateUsers(ctx)
	}
	return xp, err
}

func (c *CachedStore) AwardPostBounty(ctx context.Context, postID, solverID int64) (int, error) {
	xp, err := c.Store.AwardPostBounty(ctx, postID, solverID)
	if err == nil {
		c.invalidatePost(ctx, postID)
		c.invalidateUsers(ctx)
	}
	return xp, err
}

func (c *CachedStore) ResolvePrediction(ctx context.Context, predictionID int64, winnerSide string) (int, error) {
	n, err := c.Store.ResolvePrediction(ctx, predictionID, winnerSide)
	if err == nil {
		c.invalidateUsers(ctx)
	}
	return n, err
}
