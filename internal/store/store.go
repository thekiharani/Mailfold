// Package store persists mail data in PostgreSQL and encrypts OAuth tokens,
// message bodies and AI insights with AES-256-GCM.
package store

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"golang.org/x/oauth2"
)

// ErrNotFound is returned when no token is stored for an email.
var ErrNotFound = errors.New("token not found")

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Tokens is a PostgreSQL-backed token and mail-cache store.
type Tokens struct {
	db     *sql.DB
	sealer *sealer
}

// Open connects to PostgreSQL, configures the pool, and pings the database.
// Schema migrations are managed externally by dbmate (see db/migrations/).
// The service requires a 32-byte encryption key.
func Open(ctx context.Context, dsn string, encKey []byte) (*Tokens, error) {
	s, err := newSealer(encKey)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(30 * time.Minute)
	db.SetConnMaxIdleTime(5 * time.Minute)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("postgres ping: %w", err)
	}
	return &Tokens{db: db, sealer: s}, nil
}

func (t *Tokens) Close() error { return t.db.Close() }

// Ping verifies database connectivity.
func (t *Tokens) Ping(ctx context.Context) error { return t.db.PingContext(ctx) }

func ensureAccountID(ctx context.Context, q querier, email string) (string, error) {
	var id string
	err := q.QueryRowContext(ctx,
		`INSERT INTO accounts (email)
		 VALUES ($1)
		 ON CONFLICT (email) DO UPDATE SET email = EXCLUDED.email
		 RETURNING id`,
		email,
	).Scan(&id)
	return id, err
}

func lookupAccountID(ctx context.Context, q querier, email string) (string, bool, error) {
	var id string
	err := q.QueryRowContext(ctx,
		`SELECT id FROM accounts WHERE email = $1`, email,
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return id, true, nil
}

func (t *Tokens) encryptToken(email string, tok *oauth2.Token) (string, error) {
	raw, err := json.Marshal(tok)
	if err != nil {
		return "", err
	}
	return t.sealer.seal(raw, "token:"+email)
}

// UpdateToken only updates an existing credential. A refresh racing with
// disconnect must never recreate a deleted account.
func (t *Tokens) UpdateToken(ctx context.Context, email string, tok *oauth2.Token) error {
	val, err := t.encryptToken(email, tok)
	if err != nil {
		return err
	}
	result, err := t.db.ExecContext(ctx, `UPDATE account_tokens SET token_ciphertext = $2, updated_at = NOW()
        WHERE account_id = (SELECT id FROM accounts WHERE email = $1)`, email, val)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Save stores a newly authorized Google token.
func (t *Tokens) Save(ctx context.Context, email string, tok *oauth2.Token) error {
	return t.Connect(ctx, AccountInfo{Email: email, Provider: "gmail"}, tok)
}

// Connect atomically stores provider identity and credentials. A different
// provider sharing an address cannot inherit an existing mailbox cache.
func (t *Tokens) Connect(ctx context.Context, info AccountInfo, tok *oauth2.Token) error {
	val, err := t.encryptToken(info.Email, tok)
	if err != nil {
		return err
	}
	tx, err := t.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var accountID string
	err = tx.QueryRowContext(ctx, `INSERT INTO accounts (email, provider, provider_account_id)
        VALUES ($1,$2,$3)
        ON CONFLICT (email) DO UPDATE SET provider_account_id = EXCLUDED.provider_account_id, updated_at=NOW()
        WHERE accounts.provider = EXCLUDED.provider
          AND (accounts.provider_account_id = '' OR accounts.provider_account_id = EXCLUDED.provider_account_id)
        RETURNING id`, info.Email, info.Provider, info.AccountKey).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("mailbox is linked to another provider identity")
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO account_tokens (account_id, token_ciphertext, updated_at)
		 VALUES ($1, $2, NOW())
		 ON CONFLICT (account_id) DO UPDATE SET
		     token_ciphertext = EXCLUDED.token_ciphertext,
		     updated_at = NOW()`,
		accountID, val,
	); err != nil {
		return err
	}
	return tx.Commit()
}

// Get loads the token for email, or ErrNotFound.
func (t *Tokens) Get(ctx context.Context, email string) (*oauth2.Token, error) {
	var val string
	err := t.db.QueryRowContext(ctx,
		`SELECT t.token_ciphertext
		 FROM account_tokens t
		 JOIN accounts a ON a.id = t.account_id
		 WHERE a.email = $1`,
		email,
	).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	raw, err := t.sealer.open(val, "token:"+email)
	if err != nil {
		return nil, err
	}
	var tok oauth2.Token
	if err := json.Unmarshal(raw, &tok); err != nil {
		return nil, err
	}
	return &tok, nil
}

// Emails lists all connected account addresses.
func (t *Tokens) Emails(ctx context.Context) ([]string, error) {
	rows, err := t.db.QueryContext(ctx,
		`SELECT a.email
		 FROM accounts a
		 JOIN account_tokens t ON t.account_id = a.id
		 ORDER BY a.email`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
