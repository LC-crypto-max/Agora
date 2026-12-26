package model

import (
	"html/template"
	"time"
)

const (
	RoleMember = "member"
	RoleAdmin  = "admin"

	PostTypeDiscussion = "discussion"
	PostTypeArticle    = "article"
	PostTypeQuestion   = "question"
	PostTypeDebate     = "debate"

	StanceNeutral = "neutral"
	StancePro     = "pro"
	StanceCon     = "con"
)

type ReactionDef struct {
	Key   string
	Icon  string
	Label string
}

var SupportedReactions = []ReactionDef{
	{Key: "thumbs_up", Icon: "👍", Label: "赞同"},
	{Key: "fire", Icon: "🔥", Label: "很燃"},
	{Key: "bulb", Icon: "💡", Label: "启发"},
	{Key: "tada", Icon: "🎉", Label: "祝贺"},
	{Key: "eyes", Icon: "👀", Label: "围观"},
}

func IsValidReaction(key string) bool {
	for _, r := range SupportedReactions {
		if r.Key == key {
			return true
		}
	}
	return false
}

func ReactionMeta(key string) (icon, label string) {
	for _, r := range SupportedReactions {
		if r.Key == key {
			return r.Icon, r.Label
		}
	}
	return "👍", "赞同"
}

type ReactionSummary struct {
	Emoji           string `json:"emoji"`
	Icon            string `json:"icon"`
	Label           string `json:"label"`
	Count           int    `json:"count"`
	ReactedByViewer bool   `json:"reacted_by_viewer"`
}

type User struct {
	ID               int64      `json:"id"`
	Username         string     `json:"username"`
	Email            string     `json:"email"`
	EmailVerified    bool       `json:"email_verified"`
	EmailVerifiedAt  *time.Time `json:"email_verified_at,omitempty"`
	DisplayName      string     `json:"display_name"`
	Bio              string     `json:"bio"`
	Role             string     `json:"role"`
	IsBanned         bool       `json:"is_banned"`
	BannedReason     string     `json:"banned_reason,omitempty"`
	BannedAt         *time.Time `json:"banned_at,omitempty"`
	PasswordHash     string     `json:"-"`
	XP               int        `json:"xp"`
	CheckInStreak    int        `json:"checkin_streak"`
	LastCheckInDate  *time.Time `json:"last_checkin_date,omitempty"`
	TrustLevel       int        `json:"trust_level"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	PostCount        int        `json:"post_count,omitempty"`
	CommentCount     int        `json:"comment_count,omitempty"`
	FollowerCount    int        `json:"follower_count,omitempty"`
	FollowingCount   int        `json:"following_count,omitempty"`
	FollowedByViewer bool       `json:"followed_by_viewer,omitempty"`
}

func (u *User) IsAdmin() bool {
	return u != nil && u.Role == RoleAdmin
}

// IsDemoAccount reports whether u is one of the built-in seeded demo accounts (@agora.local).
func (u *User) IsDemoAccount() bool {
	if u == nil {
		return false
	}
	e := u.Email
	const suffix = "@agora.local"
	if len(e) < len(suffix) {
		return false
	}
	tail := e[len(e)-len(suffix):]
	// Case-insensitive suffix check without extra imports.
	for i := 0; i < len(suffix); i++ {
		c := tail[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != suffix[i] {
			return false
		}
	}
	return true
}

type BlockedWord struct {
	ID        int64     `json:"id"`
	Word      string    `json:"word"`
	Category  string    `json:"category"`
	Action    string    `json:"action"` // block or mask
	CreatedBy *int64    `json:"created_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type EmailVerificationCode struct {
	ID         int64
	Email      string
	Purpose    string
	UserID     *int64
	CodeHash   string
	Attempts   int
	ExpiresAt  time.Time
	ConsumedAt *time.Time
	CreatedAt  time.Time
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
	LatestReply        *LatestReply      `json:"latest_reply,omitempty"`
	ID                 int64             `json:"id"`
	CategoryID         int64             `json:"category_id"`
	CategorySlug       string            `json:"category_slug"`
	CategoryName       string            `json:"category_name"`
	AuthorID           int64             `json:"author_id"`
	AuthorUsername     string            `json:"author_username"`
	AuthorDisplayName  string            `json:"author_display_name"`
	AuthorRole         string            `json:"author_role"`
	AuthorXP           int               `json:"author_xp"`
	AuthorTrustLevel   int               `json:"author_trust_level"`
	PostType           string            `json:"post_type"`
	CoverURL           string            `json:"cover_url,omitempty"`
	SeriesName         string            `json:"series_name,omitempty"`
	ProLabel           string            `json:"pro_label,omitempty"`
	ConLabel           string            `json:"con_label,omitempty"`
	BountyXP           int               `json:"bounty_xp,omitempty"`
	BountyAwarded      bool              `json:"bounty_awarded,omitempty"`
	Title              string            `json:"title"`
	Body               string            `json:"body"`
	Tags               []string          `json:"tags"`
	ViewCount          int               `json:"view_count"`
	LikeCount          int               `json:"like_count"`
	CommentCount       int               `json:"comment_count"`
	BookmarkCount      int               `json:"bookmark_count"`
	ReactionCount      int               `json:"reaction_count"`
	HotScore           float64           `json:"hot_score"`
	IsPinned           bool              `json:"is_pinned"`
	IsLocked           bool              `json:"is_locked"`
	IsFeatured         bool              `json:"is_featured"`
	AcceptedCommentID  *int64            `json:"accepted_comment_id,omitempty"`
	LikedByViewer      bool              `json:"liked_by_viewer"`
	BookmarkedByViewer bool              `json:"bookmarked_by_viewer"`
	Reactions          []ReactionSummary `json:"reactions,omitempty"`
	CreatedAt          time.Time         `json:"created_at"`
	UpdatedAt          time.Time         `json:"updated_at"`
	LastActivityAt     time.Time         `json:"last_activity_at"`
}

type Comment struct {
	ID                 int64             `json:"id"`
	PostID             int64             `json:"post_id"`
	PostTitle          string            `json:"post_title,omitempty"`
	AuthorID           int64             `json:"author_id"`
	AuthorUsername     string            `json:"author_username"`
	AuthorDisplayName  string            `json:"author_display_name"`
	AuthorRole         string            `json:"author_role"`
	AuthorXP           int               `json:"author_xp"`
	AuthorTrustLevel   int               `json:"author_trust_level"`
	FloorNo            int               `json:"floor_no"`
	RootCommentID      *int64            `json:"root_comment_id,omitempty"`
	ReplyToUserID      *int64            `json:"reply_to_user_id,omitempty"`
	ReplyToUsername    string            `json:"reply_to_username,omitempty"`
	ReplyToDisplayName string            `json:"reply_to_display_name,omitempty"`
	IsOP               bool              `json:"is_op"`
	Stance             string            `json:"stance,omitempty"`
	LikeCount          int               `json:"like_count"`
	LikedByViewer      bool              `json:"liked_by_viewer"`
	SubReplyCount      int               `json:"sub_reply_count"`
	IsDeleted          bool              `json:"is_deleted"`
	IsAccepted         bool              `json:"is_accepted"`
	Body               string            `json:"body"`
	RenderedHTML       template.HTML     `json:"-"`
	Reactions          []ReactionSummary `json:"reactions,omitempty"`
	SubReplies         []Comment         `json:"sub_replies,omitempty"`
	CreatedAt          time.Time         `json:"created_at"`
}

type PostFilter struct {
	Unanswered     bool
	Featured       bool
	FollowingOnly  bool
	BookmarkedOnly bool
	CategorySlug   string
	PostType       string
	SeriesName     string
	Tag            string
	Sort           string // active, latest, hot, recommend
	Limit          int
	Offset         int
	ViewerID       int64
}

type CommentFilter struct {
	PostID   int64
	ViewerID int64
	OnlyOP   bool
	Stance   string // "", "pro", "con", "neutral"
	Sort     string // asc, desc, hot
}

type PostBacklink struct {
	SourcePostID      int64     `json:"source_post_id"`
	SourceTitle       string    `json:"source_title"`
	SourcePostType    string    `json:"source_post_type"`
	CategoryName      string    `json:"category_name"`
	AuthorDisplayName string    `json:"author_display_name"`
	Context           string    `json:"context,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
}

type ParagraphAnnotation struct {
	ID                int64     `json:"id"`
	PostID            int64     `json:"post_id"`
	ParagraphKey      string    `json:"paragraph_key"`
	QuoteText         string    `json:"quote_text,omitempty"`
	AuthorID          int64     `json:"author_id"`
	AuthorUsername    string    `json:"author_username"`
	AuthorDisplayName string    `json:"author_display_name"`
	AuthorXP          int       `json:"author_xp"`
	Body              string    `json:"body"`
	CreatedAt         time.Time `json:"created_at"`
}

type GraphNode struct {
	ID           string `json:"id"` // "post:12" or "tag:go"
	PostID       int64  `json:"post_id,omitempty"`
	Label        string `json:"label"`
	Kind         string `json:"kind"` // discussion, article, question, debate, tag
	CategorySlug string `json:"category_slug,omitempty"`
	CategoryName string `json:"category_name,omitempty"`
	Weight       int    `json:"weight"`
	URL          string `json:"url"`
}

type GraphEdge struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Kind   string `json:"kind"` // wikilink, tag, series
}

type KnowledgeGraph struct {
	Nodes []GraphNode `json:"nodes"`
	Edges []GraphEdge `json:"edges"`
}

type Badge struct {
	Code        string `json:"code"`
	Icon        string `json:"icon"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Tier        string `json:"tier"` // emerald, sky, violet, gold
}

type TagStat struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
	Size  int    `json:"size"` // 1..4 visual bubble scale
}

type LoungeMessage struct {
	ID                int64     `json:"id"`
	AuthorID          int64     `json:"author_id"`
	AuthorUsername    string    `json:"author_username"`
	AuthorDisplayName string    `json:"author_display_name"`
	AuthorXP          int       `json:"author_xp"`
	Body              string    `json:"body"`
	IsDanmaku         bool      `json:"is_danmaku"`
	ColorTone         string    `json:"color_tone"`
	CreatedAt         time.Time `json:"created_at"`
}

type Prediction struct {
	ID                int64      `json:"id"`
	AuthorID          int64      `json:"author_id"`
	AuthorUsername    string     `json:"author_username"`
	AuthorDisplayName string     `json:"author_display_name"`
	Title             string     `json:"title"`
	Description       string     `json:"description"`
	YesLabel          string     `json:"yes_label"`
	NoLabel           string     `json:"no_label"`
	YesPool           int        `json:"yes_pool"`
	NoPool            int        `json:"no_pool"`
	TotalPool         int        `json:"total_pool"`
	YesPercent        int        `json:"yes_percent"`
	NoPercent         int        `json:"no_percent"`
	BetCount          int        `json:"bet_count"`
	ViewerYesXP       int        `json:"viewer_yes_xp"`
	ViewerNoXP        int        `json:"viewer_no_xp"`
	Status            string     `json:"status"` // open, resolved_yes, resolved_no
	ClosesAt          time.Time  `json:"closes_at"`
	ResolvedAt        *time.Time `json:"resolved_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
}

type TimeCapsule struct {
	ID                int64     `json:"id"`
	AuthorID          int64     `json:"author_id"`
	AuthorUsername    string    `json:"author_username"`
	AuthorDisplayName string    `json:"author_display_name"`
	AuthorXP          int       `json:"author_xp"`
	Title             string    `json:"title"`
	Body              string    `json:"body"`
	UnlockAt          time.Time `json:"unlock_at"`
	IsUnlocked        bool      `json:"is_unlocked"`
	DaysRemaining     int       `json:"days_remaining"`
	WitnessCount      int       `json:"witness_count"`
	WitnessedByViewer bool      `json:"witnessed_by_viewer"`
	CreatedAt         time.Time `json:"created_at"`
}

type UserAchievementsStats struct {
	PostCount       int
	CommentCount    int
	CheckInStreak   int
	FeaturedCount   int
	WikiLinkCount   int
	DebateCount     int
	AnnotationCount int
	PredictionCount int
}

type UserIdentity struct {
	ID               int64     `json:"id"`
	UserID           int64     `json:"user_id"`
	Provider         string    `json:"provider"` // github, qq, wechat
	ProviderUserID   string    `json:"provider_user_id"`
	ProviderUsername string    `json:"provider_username"`
	ProviderEmail    string    `json:"provider_email,omitempty"`
	AvatarURL        string    `json:"avatar_url,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type Notification struct {
	ID               int64     `json:"id"`
	UserID           int64     `json:"user_id"`
	ActorID          *int64    `json:"actor_id,omitempty"`
	ActorUsername    string    `json:"actor_username,omitempty"`
	ActorDisplayName string    `json:"actor_display_name,omitempty"`
	Kind             string    `json:"kind"`
	PostID           *int64    `json:"post_id,omitempty"`
	PostTitle        string    `json:"post_title,omitempty"`
	CommentID        *int64    `json:"comment_id,omitempty"`
	Message          string    `json:"message"`
	IsRead           bool      `json:"is_read"`
	CreatedAt        time.Time `json:"created_at"`
}

type Poll struct {
	ID             int64        `json:"id"`
	PostID         int64        `json:"post_id"`
	Question       string       `json:"question"`
	ClosesAt       *time.Time   `json:"closes_at,omitempty"`
	TotalVotes     int          `json:"total_votes"`
	ViewerOptionID int64        `json:"viewer_option_id,omitempty"`
	Options        []PollOption `json:"options"`
	CreatedAt      time.Time    `json:"created_at"`
}

type PollOption struct {
	ID        int64  `json:"id"`
	PollID    int64  `json:"poll_id"`
	Label     string `json:"label"`
	VoteCount int    `json:"vote_count"`
	SortOrder int    `json:"sort_order"`
	Percent   int    `json:"percent"`
}

type PostRevision struct {
	ID                int64     `json:"id"`
	PostID            int64     `json:"post_id"`
	EditorID          *int64    `json:"editor_id,omitempty"`
	EditorUsername    string    `json:"editor_username,omitempty"`
	EditorDisplayName string    `json:"editor_display_name,omitempty"`
	Title             string    `json:"title"`
	Body              string    `json:"body"`
	Summary           string    `json:"summary"`
	CreatedAt         time.Time `json:"created_at"`
}

type Report struct {
	ID               int64      `json:"id"`
	ReporterID       int64      `json:"reporter_id"`
	ReporterUsername string     `json:"reporter_username"`
	TargetType       string     `json:"target_type"`
	TargetID         int64      `json:"target_id"`
	Reason           string     `json:"reason"`
	Detail           string     `json:"detail"`
	Status           string     `json:"status"`
	ResolvedBy       *int64     `json:"resolved_by,omitempty"`
	ResolvedAt       *time.Time `json:"resolved_at,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
}

type CheckInResult struct {
	AlreadyCheckedIn bool   `json:"already_checked_in"`
	XPGained         int    `json:"xp_gained"`
	NewXP            int    `json:"new_xp"`
	Streak           int    `json:"streak"`
	Level            int    `json:"level"`
	LevelTitle       string `json:"level_title"`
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
