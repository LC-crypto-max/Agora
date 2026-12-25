package ranking

import (
	"testing"
	"time"

	"github.com/LC-crypto-max/agora/internal/model"
)

func TestHotGravityDecayAndWilson(t *testing.T) {
	now := time.Now()
	fresh := HotGravityScore(10, 5, 3, 100, false, "discussion", now.Add(-2*time.Hour), now)
	stale := HotGravityScore(10, 5, 3, 100, false, "discussion", now.Add(-72*time.Hour), now)
	if fresh <= stale {
		t.Fatalf("fresh post (%.4f) should outrank stale post (%.4f)", fresh, stale)
	}

	featured := HotGravityScore(5, 2, 1, 50, true, "article", now.Add(-4*time.Hour), now)
	normal := HotGravityScore(5, 2, 1, 50, false, "discussion", now.Add(-4*time.Hour), now)
	if featured <= normal {
		t.Fatalf("featured article (%.4f) should outrank normal post (%.4f)", featured, normal)
	}

	wSmall := WilsonLowerBound(1, 0)
	wStrong := WilsonLowerBound(50, 2)
	if wStrong <= wSmall {
		t.Fatalf("50/52 Wilson (%.4f) should beat 1/1 Wilson (%.4f)", wStrong, wSmall)
	}
}

func TestSortRecommendedRespectsPinsAndAffinity(t *testing.T) {
	now := time.Now()
	posts := []model.Post{
		{ID: 1, AuthorID: 2, LikeCount: 5, Tags: []string{"misc"}, CreatedAt: now.Add(-3 * time.Hour), LastActivityAt: now.Add(-3 * time.Hour)},
		{ID: 2, AuthorID: 9, LikeCount: 5, Tags: []string{"go", "pg"}, CreatedAt: now.Add(-3 * time.Hour), LastActivityAt: now.Add(-1 * time.Hour)},
		{ID: 3, AuthorID: 3, IsPinned: true, LikeCount: 0, CreatedAt: now.Add(-48 * time.Hour)},
	}
	SortRecommended(posts, RecommendProfile{
		FollowedAuthors: map[int64]bool{9: true},
		PreferredTags:   map[string]float64{"go": 0.2},
	}, now)
	if posts[0].ID != 3 {
		t.Fatalf("pinned post should stay first, got %d", posts[0].ID)
	}
	if posts[1].ID != 2 {
		t.Fatalf("followed author & matching tag should rank above identical unfollowed post, got %d", posts[1].ID)
	}
}
