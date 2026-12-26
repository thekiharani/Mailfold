-- migrate:up
CREATE TABLE calendar_events (
    id                UUID PRIMARY KEY DEFAULT uuidv7(),
    account_id        UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    provider_event_id TEXT NOT NULL,
    calendar_id       TEXT NOT NULL DEFAULT 'primary',
    summary           TEXT NOT NULL DEFAULT '',
    description       TEXT NOT NULL DEFAULT '',
    location          TEXT NOT NULL DEFAULT '',
    start_at          TIMESTAMPTZ NOT NULL,
    end_at            TIMESTAMPTZ NOT NULL,
    all_day           BOOLEAN NOT NULL DEFAULT FALSE,
    status            TEXT NOT NULL DEFAULT 'confirmed',
    html_link         TEXT NOT NULL DEFAULT '',
    hangout_link      TEXT NOT NULL DEFAULT '',
    attendees         JSONB NOT NULL DEFAULT '[]'::jsonb,
    raw_meta          JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (account_id, provider_event_id)
);

CREATE INDEX idx_calendar_events_account_start
    ON calendar_events (account_id, start_at ASC);

CREATE TABLE contacts (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    account_id          UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    provider_contact_id TEXT NOT NULL,
    name                TEXT NOT NULL DEFAULT '',
    email               TEXT NOT NULL DEFAULT '',
    phone               TEXT NOT NULL DEFAULT '',
    organization        TEXT NOT NULL DEFAULT '',
    photo_url           TEXT NOT NULL DEFAULT '',
    details             JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (account_id, provider_contact_id)
);

CREATE INDEX idx_contacts_account_name
    ON contacts (account_id, name ASC);

CREATE INDEX idx_contacts_account_email
    ON contacts (account_id, LOWER(email));

-- migrate:down
DROP TABLE IF EXISTS contacts;
DROP TABLE IF EXISTS calendar_events;
