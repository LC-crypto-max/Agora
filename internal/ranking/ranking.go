package ranking

import (
	"math"
	"sort"
	"strings"
	"time"

	"github.com/LC-crypto-max/agora/internal/model"
)

const (
	// Gravity controls how quickly older threads decay on the Hot/Recommend feeds.
	DefaultGravity = 1.45
)

// HotGravityScore computes a Hacker News / Reddit inspired time-decayed engagement score.
// Higher engagement boosts score while age in hours smoothly decays stale posts.
func HotGravityScore(likes, comments, reactions, views int, isFeatured bool, postType string, createdAt, now time.Time) float64 {
	if likes < 0 {
		likes = 0
	}
	if comments < 0 {
		comments = 0
	}
	if reactions < 0 {
		reactions = 0
	}
	if views < 0 {
		views = 0
	}
	engagement := 1.0 +
		float64(likes)*3.0 +
		float64(comments)*2.2 +
		float64(reactions)*1.5 +
		math.Min(math.Log1p(float64(views)), 6.0)

	if isFeatured {
		engagement += 8.0
	}
	if postType == "article" {
		engagement += 3.0
	}

	ageHours := now.Sub(createdAt).Hours()
	if ageHours < 0 {
		ageHours = 0
	}
	return engagement / math.Pow(ageHours+2.0, DefaultGravity)
}

// WilsonLowerBound returns the lower bound of the 95% Wilson score confidence interval.
// Useful for ranking high-signal comments without letting 1-vote items beat 50-vote items.
func WilsonLowerBound(ups, downs int) float64 {
	if ups <= 0 {
		return 0
	}
	if downs < 0 {
		downs = 0
	}
	n := float64(ups + downs)
	if n == 0 {
		return 0
	}
	const z = 1.96
	const z2 = z * z
	p := float64(ups) / n
	num := p + z2/(2*n) - z*math.Sqrt((p*(1-p)+z2/(4*n))/n)
	den := 1 + z2/n
	if num < 0 {
		return 0
	}
	return num / den
}

// RecommendProfile captures lightweight personalization signals for a viewer.
type RecommendProfile struct {
	ViewerID        int64
	FollowedAuthors map[int64]bool
	PreferredTags   map[string]float64
	ActiveCategory  string
}

// RecommendScore computes a hybrid recommendation score blending gravity hotness,
// featured quality, freshness momentum, and optional viewer social/tag affinity.
func RecommendScore(p model.Post, prof RecommendProfile, now time.Time) float64 {
	base := HotGravityScore(p.LikeCount, p.CommentCount, p.ReactionCount, p.ViewCount, p.IsFeatured, p.PostType, p.CreatedAt, now)

	// Freshness momentum: give lively recently active threads a gentle lift.
	lastActive := p.LastActivityAt
	if lastActive.IsZero() {
		lastActive = p.CreatedAt
	}
	sinceActivity := now.Sub(lastActive).Hours()
	if sinceActivity >= 0 && sinceActivity < 24 {
		base *= 1.0 + 0.18*(1.0-sinceActivity/24.0)
	}

	// Social affinity: boost posts from followed authors.
	if prof.FollowedAuthors[p.AuthorID] {
		base *= 1.55
	}

	// Interest affinity: boost posts matching viewer's preferred tags (capped at +45%).
	if len(prof.PreferredTags) > 0 && len(p.Tags) > 0 {
		var tagBoost float64
		for _, t := range p.Tags {
			if w, ok := prof.PreferredTags[strings.ToLower(t)]; ok && w > 0 {
				tagBoost += math.Min(w, 0.2)
			}
		}
		if tagBoost > 0.45 {
			tagBoost = 0.45
		}
		base *= 1.0 + tagBoost
	}

	// Solved question quality signal.
	if p.AcceptedCommentID != nil && *p.AcceptedCommentID > 0 {
		base *= 1.12
	}

	return base
}

// SortRecommended sorts posts in-place keeping pinned posts first, followed by RecommendScore descending.
func SortRecommended(posts []model.Post, prof RecommendProfile, now time.Time) {
	scores := make(map[int64]float64, len(posts))
	for _, p := range posts {
		scores[p.ID] = RecommendScore(p, prof, now)
	}
	sort.SliceStable(posts, func(i, j int) bool {
		if posts[i].IsPinned != posts[j].IsPinned {
			return posts[i].IsPinned
		}
		si, sj := scores[posts[i].ID], scores[posts[j].ID]
		if si != sj {
			return si > sj
		}
		return posts[i].CreatedAt.After(posts[j].CreatedAt)
	})
}
