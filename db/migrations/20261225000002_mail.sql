-- migrate:up
CREATE TABLE mail_labels (
    id                UUID PRIMARY KEY DEFAULT uuidv7(),
    account_id        UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    provider_label_id TEXT NOT NULL,
    name              TEXT NOT NULL,
    label_type        TEXT NOT NULL DEFAULT 'user',
    messages_total    BIGINT NOT NULL DEFAULT 0,
    messages_unread   BIGINT NOT NULL DEFAULT 0,
    threads_unread    BIGINT NOT NULL DEFAULT 0,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (account_id, provider_label_id)
);

CREATE TABLE mail_threads (
    id                 UUID PRIMARY KEY DEFAULT uuidv7(),
    account_id         UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    provider_thread_id TEXT NOT NULL,
    ai_insights        JSONB NOT NULL DEFAULT '{}'::jsonb,
    synced_at          TIMESTAMPTZ,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (account_id, provider_thread_id)
);

CREATE TABLE mail_messages (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    account_id          UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    thread_id           UUID NOT NULL REFERENCES mail_threads(id) ON DELETE CASCADE,
    provider_message_id TEXT NOT NULL,
    provider_thread_id  TEXT NOT NULL,
    from_addr           TEXT NOT NULL DEFAULT '',
    to_addr             TEXT NOT NULL DEFAULT '',
    subject             TEXT NOT NULL DEFAULT '',
    date_header         TEXT NOT NULL DEFAULT '',
    snippet             TEXT NOT NULL DEFAULT '',
    internal_at         TIMESTAMPTZ NOT NULL,
    label_ids           JSONB NOT NULL DEFAULT '[]'::jsonb,
    body                JSONB,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (account_id, provider_message_id)
);

CREATE INDEX idx_mail_messages_account_date
    ON mail_messages (account_id, internal_at DESC, provider_message_id DESC);

CREATE INDEX idx_mail_messages_thread
    ON mail_messages (account_id, provider_thread_id, internal_at ASC, provider_message_id ASC);

CREATE INDEX idx_mail_messages_thread_fk
    ON mail_messages (thread_id, internal_at ASC);

CREATE INDEX idx_mail_messages_labels_gin
    ON mail_messages USING GIN (label_ids);

CREATE TABLE mail_message_labels (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    account_id          UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    message_id          UUID NOT NULL REFERENCES mail_messages(id) ON DELETE CASCADE,
    provider_message_id TEXT NOT NULL,
    provider_label_id   TEXT NOT NULL,
    internal_at         TIMESTAMPTZ NOT NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (account_id, message_id, provider_label_id)
);

CREATE INDEX idx_mail_msg_labels_lookup
    ON mail_message_labels (account_id, provider_label_id, internal_at DESC, provider_message_id DESC);

CREATE INDEX idx_mail_msg_labels_message
    ON mail_message_labels (message_id);

-- migrate:down
DROP TABLE IF EXISTS mail_message_labels;
DROP TABLE IF EXISTS mail_messages;
DROP TABLE IF EXISTS mail_threads;
DROP TABLE IF EXISTS mail_labels;
