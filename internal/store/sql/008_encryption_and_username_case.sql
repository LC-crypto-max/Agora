-- 008_encryption_and_username_case.sql
-- 1. Widen text columns that hold AES-256-GCM ciphertext (enc:v1:...) so encrypted values never hit VARCHAR length limits.
-- 2. Add deterministic email_hash blind index on users for O(1) lookup/uniqueness of encrypted emails.
-- 3. Enforce case-insensitive unique username via functional index so original casing (e.g. Melongua) is preserved safely.

ALTER TABLE users
    ALTER COLUMN email TYPE TEXT,
    ADD COLUMN IF NOT EXISTS email_hash CHAR(64);

CREATE UNIQUE INDEX IF NOT EXISTS idx_users_username_lower_uniq ON users (LOWER(username));
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_email_hash_uniq ON users (email_hash) WHERE email_hash IS NOT NULL;

ALTER TABLE posts
    ALTER COLUMN title TYPE TEXT;

ALTER TABLE post_revisions
    ALTER COLUMN title TYPE TEXT;

ALTER TABLE lounge_messages
    ALTER COLUMN body TYPE TEXT;

ALTER TABLE notifications
    ALTER COLUMN message TYPE TEXT;

ALTER TABLE predictions
    ALTER COLUMN title TYPE TEXT;

ALTER TABLE time_capsules
    ALTER COLUMN title TYPE TEXT;

ALTER TABLE paragraph_annotations
    ALTER COLUMN quote_text TYPE TEXT;

ALTER TABLE user_identities
    ALTER COLUMN provider_email TYPE TEXT;
