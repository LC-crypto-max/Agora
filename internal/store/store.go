package store

import (
	"context"
	"errors"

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

	// Categories
	ListCategories(ctx context.Context) ([]model.Category, error)
	GetCategoryBySlug(ctx context.Context, slug string) (*model.Category, error)

	// Posts & Comments
	ListPosts(ctx context.Context, filter model.PostFilter) ([]model.Post, int, error)
	GetPostByID(ctx context.Context, id int64, viewerID int64, incrementViews bool) (*model.Post, error)
	CreatePost(ctx context.Context, post *model.Post) error
	UpdatePost(ctx context.Context, post *model.Post) error
	SetPostPinned(ctx context.Context, postID int64, pinned bool) error
	SetPostLocked(ctx context.Context, postID int64, locked bool) error
	DeletePost(ctx context.Context, postID int64) error
	TogglePostLike(ctx context.Context, postID, userID int64) (liked bool, likeCount int, err error)
	ListPostsByAuthor(ctx context.Context, authorID int64, limit int) ([]model.Post, error)

	ListCommentsByPost(ctx context.Context, postID int64) ([]model.Comment, error)
	GetCommentByID(ctx context.Context, id int64) (*model.Comment, error)
	CreateComment(ctx context.Context, comment *model.Comment) error
	DeleteComment(ctx context.Context, commentID int64) error
	ListCommentsByAuthor(ctx context.Context, authorID int64, limit int) ([]model.Comment, error)

	// Moderation audit log
	CreateModerationLog(ctx context.Context, entry *model.ModerationLog) error
	ListModerationLogs(ctx context.Context, limit int) ([]model.ModerationLog, error)

	// Search & Telemetry
	SearchCandidates(ctx context.Context, rawQuery string, terms []string, categorySlug string, limit int) ([]model.SearchDocument, model.CorpusStats, error)
	Stats(ctx context.Context) (model.ForumStats, error)
}
