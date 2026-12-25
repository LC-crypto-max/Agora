-- 003_interactive_upgrade.sql
-- Adds Tieba-style floor-in-floor comments, reactions, bookmarks, follows, notifications,
-- polls, blog/article metadata, revisions, reports, check-ins, XP levels, and hot scores.

ALTER TABLE users
    ADD COLUMN IF NOT EXISTS xp INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS checkin_streak INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS last_checkin_date DATE,
    ADD COLUMN IF NOT EXISTS trust_level INT NOT NULL DEFAULT 1;

ALTER TABLE posts
    ADD COLUMN IF NOT EXISTS post_type VARCHAR(16) NOT NULL DEFAULT 'discussion',
    ADD COLUMN IF NOT EXISTS cover_url TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS series_name VARCHAR(80) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS is_featured BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS accepted_comment_id BIGINT,
    ADD COLUMN IF NOT EXISTS hot_score DOUBLE PRECISION NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS bookmark_count INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS reaction_count INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS next_floor_no INT NOT NULL DEFAULT 1;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'chk_posts_post_type'
    ) THEN
        ALTER TABLE posts
            ADD CONSTRAINT chk_posts_post_type
            CHECK (post_type IN ('discussion', 'article', 'question'));
    END IF;
END $$;

ALTER TABLE comments
    ADD COLUMN IF NOT EXISTS floor_no INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS root_comment_id BIGINT REFERENCES comments(id) ON DELETE CASCADE,
    ADD COLUMN IF NOT EXISTS reply_to_user_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS is_op BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS like_count INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS sub_reply_count INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS is_deleted BOOLEAN NOT NULL DEFAULT FALSE;

-- Backfill floor numbers and OP flags for any pre-existing comments.
WITH numbered AS (
    SELECT cm.id,
           cm.post_id,
           (ROW_NUMBER() OVER (PARTITION BY cm.post_id ORDER BY cm.created_at ASC, cm.id ASC) + 1)::INT AS fn,
           (cm.author_id = p.author_id) AS op_flag
    FROM comments cm
    JOIN posts p ON p.id = cm.post_id
    WHERE cm.root_comment_id IS NULL AND cm.floor_no = 0
)
UPDATE comments c
SET floor_no = n.fn,
    is_op = n.op_flag
FROM numbered n
WHERE c.id = n.id;

UPDATE posts p
SET next_floor_no = GREATEST(
    p.next_floor_no,
    COALESCE((SELECT MAX(cm.floor_no) FROM comments cm WHERE cm.post_id = p.id), 1)
);

CREATE TABLE IF NOT EXISTS comment_likes (
    comment_id BIGINT NOT NULL REFERENCES comments(id) ON DELETE CASCADE,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (comment_id, user_id)
);

CREATE TABLE IF NOT EXISTS reactions (
    id BIGSERIAL PRIMARY KEY,
    target_type VARCHAR(16) NOT NULL CHECK (target_type IN ('post', 'comment')),
    target_id BIGINT NOT NULL,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    emoji VARCHAR(16) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (target_type, target_id, user_id, emoji)
);

CREATE TABLE IF NOT EXISTS bookmarks (
    post_id BIGINT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    note VARCHAR(200) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (post_id, user_id)
);

CREATE TABLE IF NOT EXISTS user_follows (
    follower_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    followee_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (follower_id, followee_id),
    CHECK (follower_id <> followee_id)
);

CREATE TABLE IF NOT EXISTS notifications (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    actor_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    kind VARCHAR(32) NOT NULL,
    post_id BIGINT REFERENCES posts(id) ON DELETE CASCADE,
    comment_id BIGINT REFERENCES comments(id) ON DELETE CASCADE,
    message TEXT NOT NULL,
    is_read BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS polls (
    id BIGSERIAL PRIMARY KEY,
    post_id BIGINT NOT NULL UNIQUE REFERENCES posts(id) ON DELETE CASCADE,
    question VARCHAR(200) NOT NULL,
    closes_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS poll_options (
    id BIGSERIAL PRIMARY KEY,
    poll_id BIGINT NOT NULL REFERENCES polls(id) ON DELETE CASCADE,
    label VARCHAR(100) NOT NULL,
    vote_count INT NOT NULL DEFAULT 0,
    sort_order INT NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS poll_votes (
    poll_id BIGINT NOT NULL REFERENCES polls(id) ON DELETE CASCADE,
    option_id BIGINT NOT NULL REFERENCES poll_options(id) ON DELETE CASCADE,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (poll_id, user_id)
);

CREATE TABLE IF NOT EXISTS post_revisions (
    id BIGSERIAL PRIMARY KEY,
    post_id BIGINT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    editor_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    title VARCHAR(160) NOT NULL,
    body TEXT NOT NULL,
    summary VARCHAR(160) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS reports (
    id BIGSERIAL PRIMARY KEY,
    reporter_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    target_type VARCHAR(16) NOT NULL CHECK (target_type IN ('post', 'comment')),
    target_id BIGINT NOT NULL,
    reason VARCHAR(32) NOT NULL,
    detail TEXT NOT NULL DEFAULT '',
    status VARCHAR(16) NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved', 'dismissed')),
    resolved_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    resolved_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS user_checkins (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    checkin_date DATE NOT NULL,
    xp_gained INT NOT NULL,
    streak INT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, checkin_date)
);

CREATE INDEX IF NOT EXISTS idx_posts_featured_hot ON posts(is_pinned DESC, is_featured DESC, hot_score DESC, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_posts_post_type ON posts(post_type, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_posts_series ON posts(series_name, created_at ASC) WHERE series_name <> '';
CREATE INDEX IF NOT EXISTS idx_comments_root_floor ON comments(post_id, root_comment_id, floor_no ASC);
CREATE INDEX IF NOT EXISTS idx_comments_post_op ON comments(post_id, is_op, floor_no ASC);
CREATE INDEX IF NOT EXISTS idx_comments_sub_replies ON comments(root_comment_id, created_at ASC, id ASC) WHERE root_comment_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_reactions_target ON reactions(target_type, target_id);
CREATE INDEX IF NOT EXISTS idx_bookmarks_user ON bookmarks(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_user_follows_followee ON user_follows(followee_id);
CREATE INDEX IF NOT EXISTS idx_notifications_user_unread ON notifications(user_id, is_read, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_post_revisions_post ON post_revisions(post_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_reports_status ON reports(status, created_at DESC);
