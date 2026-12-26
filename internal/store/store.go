package store

import (
	"context"
	"errors"
	"time"

	"github.com/LC-crypto-max/agora/internal/model"
)

var (
	ErrNotFound  = errors.New("record not found")
	ErrConflict  = errors.New("record already exists")
	ErrForbidden = errors.New("forbidden")
)

// Store defines the persistence contract for Agora.
// Contributors can implement alternate backends (e.g., cached, sharded, or in-memory)
// without changing HTTP handlers or the search ranker.
type Store interface {
	Ping(ctx context.Context) error
	Migrate(ctx context.Context) error
	Seed(ctx context.Context) error
	Close()

	// Users & Auth
	CreateUser(ctx context.Context, user *model.User) error
	GetUserByID(ctx context.Context, id int64) (*model.User, error)
	GetUserByUsername(ctx context.Context, username string) (*model.User, error)
	GetUserByLogin(ctx context.Context, login string) (*model.User, error)
	UpdateUserProfile(ctx context.Context, userID int64, displayName, bio string) error
	// UpdateUserPassword must revoke all existing sessions atomically.
	UpdateUserPassword(ctx context.Context, userID int64, passwordHash string) error
	UpdateUserRole(ctx context.Context, userID int64, role string) error
	// SetUserBanned updates ban state and revokes all active sessions when banning.
	SetUserBanned(ctx context.Context, userID int64, banned bool, reason string) error
	ListUsers(ctx context.Context, limit int) ([]model.User, error)

	// Sessions
	CreateSession(ctx context.Context, session *model.Session) error
	GetUserBySessionHash(ctx context.Context, tokenHash string) (*model.User, error)
	DeleteSession(ctx context.Context, tokenHash string) error
	DeleteUserSessions(ctx context.Context, userID int64) error
	PurgeExpiredSessions(ctx context.Context) (int64, error)

	// External OAuth Identities (GitHub, QQ, WeChat)
	GetUserByIdentity(ctx context.Context, provider, providerUserID string) (*model.User, error)
	ListUserIdentities(ctx context.Context, userID int64) ([]model.UserIdentity, error)
	UpsertUserIdentity(ctx context.Context, id *model.UserIdentity) error
	DeleteUserIdentity(ctx context.Context, userID int64, provider string) error

	// Categories
	ListCategories(ctx context.Context) ([]model.Category, error)
	GetCategoryBySlug(ctx context.Context, slug string) (*model.Category, error)

	// Posts & Blogs
	ListPosts(ctx context.Context, filter model.PostFilter) ([]model.Post, int, error)
	GetPostByID(ctx context.Context, id int64, viewerID int64, incrementViews bool) (*model.Post, error)
	CreatePost(ctx context.Context, post *model.Post) error
	UpdatePost(ctx context.Context, post *model.Post) error
	SetPostPinned(ctx context.Context, postID int64, pinned bool) error
	SetPostLocked(ctx context.Context, postID int64, locked bool) error
	SetPostFeatured(ctx context.Context, postID int64, featured bool) error
	SetAcceptedComment(ctx context.Context, postID int64, commentID *int64) error
	DeletePost(ctx context.Context, postID int64) error
	TogglePostLike(ctx context.Context, postID, userID int64) (liked bool, likeCount int, err error)
	ListPostsByAuthor(ctx context.Context, authorID int64, limit int) ([]model.Post, error)
	ListSeriesPosts(ctx context.Context, seriesName string) ([]model.Post, error)
	CreatePostRevision(ctx context.Context, rev *model.PostRevision) error
	ListPostRevisions(ctx context.Context, postID int64, limit int) ([]model.PostRevision, error)
	RefreshPostHotScore(ctx context.Context, postID int64) error

	// Comments (including Tieba floor-in-floor sub-replies)
	ListCommentsByPost(ctx context.Context, postID int64) ([]model.Comment, error)
	ListCommentsFiltered(ctx context.Context, filter model.CommentFilter) ([]model.Comment, error)
	GetCommentByID(ctx context.Context, id int64) (*model.Comment, error)
	CreateComment(ctx context.Context, comment *model.Comment) error
	DeleteComment(ctx context.Context, commentID int64) error
	ToggleCommentLike(ctx context.Context, commentID, userID int64) (liked bool, likeCount int, authorID int64, err error)
	ListCommentsByAuthor(ctx context.Context, authorID int64, limit int) ([]model.Comment, error)

	// Reactions, Bookmarks, Follows & Personalization
	ToggleReaction(ctx context.Context, targetType string, targetID, userID int64, emoji string) (reacted bool, summaries []model.ReactionSummary, err error)
	GetReactionsMap(ctx context.Context, targetType string, targetIDs []int64, viewerID int64) (map[int64][]model.ReactionSummary, error)
	ToggleBookmark(ctx context.Context, postID, userID int64) (bookmarked bool, bookmarkCount int, err error)
	ToggleFollow(ctx context.Context, followerID, followeeID int64) (following bool, followerCount int, err error)
	GetFollowStats(ctx context.Context, userID, viewerID int64) (followers, following int, followedByViewer bool, err error)
	ListFollowedAuthorIDs(ctx context.Context, userID int64) ([]int64, error)
	ListPreferredTags(ctx context.Context, userID int64) (map[string]float64, error)

	// Tieba Check-In, XP Levels & Leaderboard
	DailyCheckIn(ctx context.Context, userID int64) (model.CheckInResult, error)
	AddUserXP(ctx context.Context, userID int64, delta int) (int, error)
	ListTopUsersByXP(ctx context.Context, limit int) ([]model.User, error)

	// Notifications
	CreateNotification(ctx context.Context, n *model.Notification) error
	ListNotifications(ctx context.Context, userID int64, limit int) ([]model.Notification, error)
	CountUnreadNotifications(ctx context.Context, userID int64) (int, error)
	MarkNotificationRead(ctx context.Context, userID, notificationID int64) error
	MarkAllNotificationsRead(ctx context.Context, userID int64) error

	// Polls
	CreatePoll(ctx context.Context, postID int64, question string, options []string) (*model.Poll, error)
	GetPollByPost(ctx context.Context, postID, viewerID int64) (*model.Poll, error)
	VotePoll(ctx context.Context, pollID, optionID, userID int64) (*model.Poll, error)

	// Reports & Moderation audit log
	CreateReport(ctx context.Context, rep *model.Report) error
	ListOpenReports(ctx context.Context, limit int) ([]model.Report, error)
	ResolveReport(ctx context.Context, reportID, resolverID int64, status string) error
	CreateModerationLog(ctx context.Context, entry *model.ModerationLog) error
	ListModerationLogs(ctx context.Context, limit int) ([]model.ModerationLog, error)

	// Content filter blocked words, email verification & demo session cleanup
	ListBlockedWords(ctx context.Context) ([]model.BlockedWord, error)
	AddBlockedWord(ctx context.Context, bw *model.BlockedWord) error
	DeleteBlockedWord(ctx context.Context, id int64) error
	CreateEmailVerificationCode(ctx context.Context, rec *model.EmailVerificationCode) error
	LatestEmailVerificationCodeTime(ctx context.Context, email, purpose string) (time.Time, error)
	VerifyAndConsumeEmailCode(ctx context.Context, email, purpose, codeHash string, maxAttempts int) error
	UpdateUserEmailVerified(ctx context.Context, userID int64, email string) error
	PurgeExpiredEmailCodes(ctx context.Context) (int64, error)
	RevokeDemoSessions(ctx context.Context) (int64, error)

	// Signature Agora Differentiators: Backlinks, Knowledge Graph, Marginalia & XP Bounties
	SyncPostLinks(ctx context.Context, sourcePostID int64, targetIDs []int64, titleQueries []string) error
	ListPostBacklinks(ctx context.Context, targetPostID int64) ([]model.PostBacklink, error)
	GetKnowledgeGraph(ctx context.Context, limit int) (model.KnowledgeGraph, error)
	ListParagraphAnnotations(ctx context.Context, postID int64) ([]model.ParagraphAnnotation, error)
	CreateParagraphAnnotation(ctx context.Context, ann *model.ParagraphAnnotation) error
	DeleteParagraphAnnotation(ctx context.Context, annID, actorID int64, isAdmin bool) error
	StakePostBounty(ctx context.Context, userID, postID int64, bountyXP int) error
	AwardPostBounty(ctx context.Context, postID, solverID int64) (int, error)

	// Spatial Gameplay: Live Lounge, Danmaku, Predictions, Time Capsules, Badges & Tag Cloud
	ListHotTags(ctx context.Context, limit int) ([]model.TagStat, error)
	GetUserAchievementStats(ctx context.Context, userID int64) (model.UserAchievementsStats, error)
	ListLoungeMessages(ctx context.Context, limit int) ([]model.LoungeMessage, error)
	CreateLoungeMessage(ctx context.Context, msg *model.LoungeMessage) error
	ListPredictions(ctx context.Context, viewerID int64, limit int) ([]model.Prediction, error)
	CreatePrediction(ctx context.Context, pred *model.Prediction) error
	PlacePredictionBet(ctx context.Context, predictionID, userID int64, side string, amountXP int) (*model.Prediction, error)
	ResolvePrediction(ctx context.Context, predictionID int64, winnerSide string) (int, error)
	ListTimeCapsules(ctx context.Context, viewerID int64, limit int) ([]model.TimeCapsule, error)
	CreateTimeCapsule(ctx context.Context, cap *model.TimeCapsule) error
	ToggleCapsuleWitness(ctx context.Context, capsuleID, userID int64) (bool, int, error)

	// Search & Telemetry
	SearchCandidates(ctx context.Context, rawQuery string, terms []string, categorySlug string, limit int) ([]model.SearchDocument, model.CorpusStats, error)
	Stats(ctx context.Context) (model.ForumStats, error)
}
