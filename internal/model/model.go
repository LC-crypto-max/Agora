package model

import (
	"html/template"
	"time"
)

const (
	RoleMember = "member"
	RoleAdmin  = "admin"
)

type User struct {
	ID           int64      `json:"id"`
	Username     string     `json:"username"`
	Email        string     `json:"email"`
	DisplayName  string     `json:"display_name"`
	Bio          string     `json:"bio"`
	Role         string     `json:"role"`
	IsBanned     bool       `json:"is_banned"`
	BannedReason string     `json:"banned_reason,omitempty"`
	BannedAt     *time.Time `json:"banned_at,omitempty"`
	PasswordHash string     `json:"-"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	PostCount    int        `json:"post_count,omitempty"`
	CommentCount int        `json:"comment_count,omitempty"`
}

func (u *User) IsAdmin() bool {
	return u != nil && u.Role == RoleAdmin
}

type Session struct {
	TokenHash string
	UserID    int64
	UserAgent string
	IPAddress string
	ExpiresAt time.Time
	CreatedAt time.Time
}

type Category struct {
	ID          int64  `json:"id"`
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description"`
	SortOrder   int    `json:"sort_order"`
	PostCount   int    `json:"post_count"`
}

type LatestReply struct {
	ID                int64     `json:"id"`
	AuthorDisplayName string    `json:"author_display_name"`
	CreatedAt         time.Time `json:"created_at"`
}

type Post struct {
	LatestReply       *LatestReply `json:"latest_reply,omitempty"`
	ID                int64        `json:"id"`
	CategoryID        int64        `json:"category_id"`
	CategorySlug      string       `json:"category_slug"`
	CategoryName      string       `json:"category_name"`
	AuthorID          int64        `json:"author_id"`
	AuthorUsername    string       `json:"author_username"`
	AuthorDisplayName string       `json:"author_display_name"`
	AuthorRole        string       `json:"author_role"`
	Title             string       `json:"title"`
	Body              string       `json:"body"`
	Tags              []string     `json:"tags"`
	ViewCount         int          `json:"view_count"`
	LikeCount         int          `json:"like_count"`
	CommentCount      int          `json:"comment_count"`
	IsPinned          bool         `json:"is_pinned"`
	IsLocked          bool         `json:"is_locked"`
	LikedByViewer     bool         `json:"liked_by_viewer"`
	CreatedAt         time.Time    `json:"created_at"`
	UpdatedAt         time.Time    `json:"updated_at"`
	LastActivityAt    time.Time    `json:"last_activity_at"`
}

type Comment struct {
	ID                int64     `json:"id"`
	PostID            int64     `json:"post_id"`
	PostTitle         string    `json:"post_title,omitempty"`
	AuthorID          int64     `json:"author_id"`
	AuthorUsername    string    `json:"author_username"`
	AuthorDisplayName string    `json:"author_display_name"`
	AuthorRole        string    `json:"author_role"`
	Body              string    `json:"body"`
	CreatedAt         time.Time `json:"created_at"`
}

type PostFilter struct {
	Unanswered   bool
	CategorySlug string
	Tag          string
	Sort         string // active, latest, hot
	Limit        int
	Offset       int
	ViewerID     int64
}

type SearchDocument struct {
	Post         Post
	CommentsText string
}

type CorpusStats struct {
	TotalDocs     int
	AvgTitleLen   float64
	AvgBodyLen    float64
	AvgCommentLen float64
	PgTrgmEnabled bool
}

type ScoreBreakdown struct {
	Algorithm       string   `json:"algorithm"`
	BM25Score       float64  `json:"bm25_score"`
	TitleScore      float64  `json:"title_score"`
	TagsScore       float64  `json:"tags_score"`
	BodyScore       float64  `json:"body_score"`
	CommentScore    float64  `json:"comment_score"`
	PhraseBoost     float64  `json:"phrase_boost"`
	EngagementBoost float64  `json:"engagement_boost"`
	FreshnessBoost  float64  `json:"freshness_boost"`
	FinalScore      float64  `json:"final_score"`
	MatchedTerms    []string `json:"matched_terms"`
}

type SearchResult struct {
	Post      Post           `json:"post"`
	Snippet   template.HTML  `json:"-"`
	PlainText string         `json:"snippet"`
	Breakdown ScoreBreakdown `json:"breakdown"`
}

type ForumStats struct {
	UserCount     int  `json:"user_count"`
	PostCount     int  `json:"post_count"`
	CommentCount  int  `json:"comment_count"`
	CategoryCount int  `json:"category_count"`
	PgTrgmEnabled bool `json:"pg_trgm_enabled"`
}

type ModerationLog struct {
	ID            int64     `json:"id"`
	ActorID       int64     `json:"actor_id"`
	ActorUsername string    `json:"actor_username"`
	Action        string    `json:"action"`
	TargetType    string    `json:"target_type"`
	TargetID      int64     `json:"target_id"`
	Detail        string    `json:"detail"`
	CreatedAt     time.Time `json:"created_at"`
}
