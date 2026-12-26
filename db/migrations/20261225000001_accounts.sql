-- migrate:up
CREATE TABLE accounts (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    email               TEXT NOT NULL UNIQUE,
    provider            TEXT NOT NULL DEFAULT 'gmail' CHECK (provider IN ('gmail', 'zoho')),
    provider_account_id TEXT NOT NULL DEFAULT '',
    history_id          BIGINT NOT NULL DEFAULT 0,
    synced_at           TIMESTAMPTZ,
    initial_complete    BOOLEAN NOT NULL DEFAULT FALSE,
    folder_map          JSONB NOT NULL DEFAULT '{}'::jsonb,
    metadata            JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_accounts_provider_account_id
    ON accounts (provider_account_id)
    WHERE provider_account_id <> '';

CREATE TABLE account_tokens (
    id               UUID PRIMARY KEY DEFAULT uuidv7(),
    account_id       UUID NOT NULL UNIQUE REFERENCES accounts(id) ON DELETE CASCADE,
    token_ciphertext TEXT NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- migrate:down
DROP TABLE IF EXISTS account_tokens;
DROP TABLE IF EXISTS accounts;
