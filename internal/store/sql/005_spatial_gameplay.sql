-- 005_spatial_gameplay.sql
-- Adds Agora Spatial & Gamified features:
-- 1. Live Lounge + Danmaku real-time messages (lounge_messages)
-- 2. Community XP Prediction Markets (predictions, prediction_bets)
-- 3. Community Time Capsules (time_capsules)

CREATE TABLE IF NOT EXISTS lounge_messages (
    id BIGSERIAL PRIMARY KEY,
    author_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    body VARCHAR(300) NOT NULL,
    is_danmaku BOOLEAN NOT NULL DEFAULT FALSE,
    color_tone VARCHAR(16) NOT NULL DEFAULT 'blue',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_lounge_created_at ON lounge_messages(created_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS predictions (
    id BIGSERIAL PRIMARY KEY,
    author_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title VARCHAR(180) NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    yes_label VARCHAR(48) NOT NULL DEFAULT '看好 / 会发生',
    no_label VARCHAR(48) NOT NULL DEFAULT '看空 / 不会发生',
    yes_pool INT NOT NULL DEFAULT 0,
    no_pool INT NOT NULL DEFAULT 0,
    status VARCHAR(16) NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved_yes', 'resolved_no')),
    closes_at TIMESTAMPTZ NOT NULL,
    resolved_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS prediction_bets (
    id BIGSERIAL PRIMARY KEY,
    prediction_id BIGINT NOT NULL REFERENCES predictions(id) ON DELETE CASCADE,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    side VARCHAR(8) NOT NULL CHECK (side IN ('yes', 'no')),
    amount_xp INT NOT NULL CHECK (amount_xp > 0),
    payout_xp INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_predictions_status ON predictions(status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_prediction_bets_pred ON prediction_bets(prediction_id, user_id);

CREATE TABLE IF NOT EXISTS time_capsules (
    id BIGSERIAL PRIMARY KEY,
    author_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title VARCHAR(120) NOT NULL,
    body TEXT NOT NULL,
    unlock_at TIMESTAMPTZ NOT NULL,
    witness_count INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS capsule_witnesses (
    capsule_id BIGINT NOT NULL REFERENCES time_capsules(id) ON DELETE CASCADE,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (capsule_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_capsules_unlock ON time_capsules(unlock_at ASC, created_at DESC);
