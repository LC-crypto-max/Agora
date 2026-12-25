-- 004_signature_features.sql
-- Adds Agora signature differentiators:
-- 1. Structured Pro/Con Debates (post_type = 'debate', pro_label, con_label, comment stance)
-- 2. Bidirectional WikiLinks & Knowledge Graph (post_links)
-- 3. Paragraph-level Marginalia Annotations (paragraph_annotations)
-- 4. XP Bounty Staking for Q&A (bounty_xp, bounty_awarded)

ALTER TABLE posts DROP CONSTRAINT IF EXISTS chk_posts_post_type;
ALTER TABLE posts
    ADD CONSTRAINT chk_posts_post_type
    CHECK (post_type IN ('discussion', 'article', 'question', 'debate'));

ALTER TABLE posts
    ADD COLUMN IF NOT EXISTS pro_label VARCHAR(48) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS con_label VARCHAR(48) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS bounty_xp INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS bounty_awarded BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE comments
    ADD COLUMN IF NOT EXISTS stance VARCHAR(16) NOT NULL DEFAULT 'neutral';

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'chk_comments_stance'
    ) THEN
        ALTER TABLE comments
            ADD CONSTRAINT chk_comments_stance
            CHECK (stance IN ('neutral', 'pro', 'con'));
    END IF;
END $$;

CREATE TABLE IF NOT EXISTS post_links (
    source_post_id BIGINT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    target_post_id BIGINT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    context VARCHAR(200) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (source_post_id, target_post_id),
    CHECK (source_post_id <> target_post_id)
);

CREATE TABLE IF NOT EXISTS paragraph_annotations (
    id BIGSERIAL PRIMARY KEY,
    post_id BIGINT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    paragraph_key VARCHAR(32) NOT NULL,
    quote_text VARCHAR(240) NOT NULL DEFAULT '',
    author_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    body TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_post_links_target ON post_links(target_post_id);
CREATE INDEX IF NOT EXISTS idx_para_ann_post ON paragraph_annotations(post_id, paragraph_key, created_at ASC);
CREATE INDEX IF NOT EXISTS idx_comments_post_stance ON comments(post_id, stance, floor_no ASC);
CREATE INDEX IF NOT EXISTS idx_posts_bounty ON posts(bounty_xp DESC, created_at DESC) WHERE bounty_xp > 0 AND NOT bounty_awarded;
