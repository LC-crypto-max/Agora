ALTER TABLE users
    ADD COLUMN IF NOT EXISTS email_verified BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS email_verified_at TIMESTAMPTZ;

CREATE TABLE IF NOT EXISTS blocked_words (
    id BIGSERIAL PRIMARY KEY,
    word VARCHAR(64) NOT NULL UNIQUE,
    category VARCHAR(32) NOT NULL DEFAULT 'custom',
    action VARCHAR(16) NOT NULL DEFAULT 'block' CHECK (action IN ('block', 'mask')),
    created_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_blocked_words_created_at ON blocked_words(created_at DESC);

CREATE TABLE IF NOT EXISTS email_verification_codes (
    id BIGSERIAL PRIMARY KEY,
    email VARCHAR(255) NOT NULL,
    purpose VARCHAR(32) NOT NULL CHECK (purpose IN ('register', 'bind_email', 'reset_password')),
    user_id BIGINT REFERENCES users(id) ON DELETE CASCADE,
    code_hash CHAR(64) NOT NULL,
    attempts INT NOT NULL DEFAULT 0,
    expires_at TIMESTAMPTZ NOT NULL,
    consumed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_email_codes_lookup ON email_verification_codes(LOWER(email), purpose, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_email_codes_expires ON email_verification_codes(expires_at);
