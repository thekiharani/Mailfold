package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"golang.org/x/oauth2"
)

func testKey() []byte { return bytes.Repeat([]byte{7}, 32) }

func testDatabaseConfig(dsn string) (*pgx.ConnConfig, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(cfg.Database, "_test") {
		return nil, errors.New("TEST_DATABASE_URL must select a dedicated database ending in _test")
	}
	for _, name := range []string{"DATABASE_URL", "DOCKER_DATABASE_URL"} {
		if appDSN := os.Getenv(name); appDSN != "" {
			app, err := pgx.ParseConfig(appDSN)
			if err != nil {
				return nil, fmt.Errorf("invalid %s: %w", name, err)
			}
			if app.Database == cfg.Database {
				return nil, fmt.Errorf("TEST_DATABASE_URL selects the application database in %s", name)
			}
		}
	}
	return cfg, nil
}

func openTestStoreWithKey(t *testing.T, key []byte) *Tokens {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	cfg, err := testDatabaseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	sealer, err := newSealer(key)
	if err != nil {
		t.Fatal(err)
	}
	admin := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = admin.Close() })
	var database string
	if err := admin.QueryRowContext(ctx, "SELECT current_database()").Scan(&database); err != nil {
		t.Fatal(err)
	}
	if database != cfg.Database {
		t.Fatalf("connected to unexpected database %q", database)
	}

	// Isolate each test, including concurrent runs, from existing tables.
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		t.Fatal(err)
	}
	schema := "mail_test_" + hex.EncodeToString(id[:])
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("drop test schema: %v", err)
		}
	})
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = make(map[string]string)
	}
	cfg.RuntimeParams["search_path"] = schema
	st := &Tokens{db: stdlib.OpenDB(*cfg), sealer: sealer}
	t.Cleanup(func() { _ = st.Close() })
	files, err := filepath.Glob("../../db/migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("locate migrations: %v", err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		up, _, ok := strings.Cut(string(raw), "-- migrate:down")
		if !ok || !strings.HasPrefix(up, "-- migrate:up") {
			t.Fatalf("unexpected migration format: %s", file)
		}
		if _, err := st.db.ExecContext(ctx, up); err != nil {
			t.Fatalf("apply %s: %v", file, err)
		}
	}
	return st
}

func TestRejectApplicationDatabase(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost:5452/mail")
	t.Setenv("DOCKER_DATABASE_URL", "postgres://noria_postgres/mail_test")
	for _, dsn := range []string{"postgres://localhost/mail", "postgres://localhost:5452/mail_test"} {
		if _, err := testDatabaseConfig(dsn); err == nil {
			t.Fatalf("accepted application database %s", dsn)
		}
	}
	if _, err := testDatabaseConfig("postgres://localhost/mail_integration_test"); err != nil {
		t.Fatal(err)
	}
}

func TestSealerRoundTrip(t *testing.T) {
	s, err := newSealer(testKey())
	if err != nil {
		t.Fatal(err)
	}
	enc, err := s.seal([]byte("secret"), "token:alice")
	if err != nil {
		t.Fatal(err)
	}
	if enc == "secret" {
		t.Fatal("value not encrypted")
	}
	got, err := s.open(enc, "token:alice")
	if err != nil || string(got) != "secret" {
		t.Fatalf("open = %q, %v", got, err)
	}
}

func TestSealerRequiresKeyAndIdentity(t *testing.T) {
	if _, err := newSealer(nil); err == nil {
		t.Fatal("accepted missing key")
	}
	s, _ := newSealer(testKey())
	enc, err := s.sealJSON(`{"text":"private"}`, "body:alice")
	if err != nil || strings.Contains(enc, "private") {
		t.Fatalf("encryption failed: %v", err)
	}
	if _, err := s.openJSON(enc, "body:bob"); err == nil {
		t.Fatal("accepted ciphertext from another mailbox")
	}
	if _, err := s.openJSON(`{"text":"plaintext"}`, "body:alice"); err == nil {
		t.Fatal("accepted plaintext")
	}
	if raw, err := s.openJSON(enc, "body:alice"); err != nil || raw != `{"text":"private"}` {
		t.Fatalf("body round trip failed: %v", err)
	}
}

func TestTokensSaveGet(t *testing.T) {
	st := openTestStore(t)
	ctx := t.Context()
	if _, err := st.Get(ctx, "a@b.c"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if err := st.Save(ctx, "a@b.c", &oauth2.Token{AccessToken: "at", RefreshToken: "rt"}); err != nil {
		t.Fatal(err)
	}
	tok, err := st.Get(ctx, "a@b.c")
	if err != nil || tok.AccessToken != "at" || tok.RefreshToken != "rt" {
		t.Fatalf("unexpected token round trip: %v", err)
	}
	if err := st.Ping(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestRefreshCannotReconnectDeletedMailbox(t *testing.T) {
	st := openTestStore(t)
	ctx := t.Context()
	const email = "alice@example.com"
	tok := &oauth2.Token{AccessToken: "test"}
	if err := st.Connect(ctx, AccountInfo{Email: email, Provider: "gmail", AccountKey: "google-id"}, tok); err != nil {
		t.Fatal(err)
	}
	if err := st.Connect(ctx, AccountInfo{Email: email, Provider: "zoho", AccountKey: "zoho-id"}, tok); err == nil {
		t.Fatal("allowed another provider to take over an existing mailbox")
	}
	if err := st.DeleteAccount(ctx, email); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateToken(ctx, email, tok); !errors.Is(err, ErrNotFound) {
		t.Fatalf("refresh after disconnect: %v", err)
	}
	if _, err := st.Get(ctx, email); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted credential still present: %v", err)
	}
}

func TestUpgradeEncryption(t *testing.T) {
	st := openTestStore(t)
	ctx := t.Context()
	const email = "alice@example.com"
	if err := st.Save(ctx, email, &oauth2.Token{AccessToken: "old"}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertMessages(ctx, email, []MailMessage{{ID: "m", ThreadID: "t"}}); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`UPDATE account_tokens SET token_ciphertext = '{"access_token":"legacy"}'`,
		`UPDATE mail_messages SET body = '{"text":"private"}'`,
		`UPDATE mail_threads SET ai_insights = '{"summary":"private"}'`,
	} {
		if _, err := st.db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := st.UpgradeEncryption(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var token, body, insights string
	err := st.db.QueryRowContext(ctx, `SELECT token_ciphertext, body::text, ai_insights::text
        FROM account_tokens CROSS JOIN mail_messages CROSS JOIN mail_threads`).Scan(&token, &body, &insights)
	if err != nil || !strings.HasPrefix(token, encPrefix) || !strings.HasPrefix(body, `"`+encPrefix) ||
		!strings.HasPrefix(insights, `"`+encPrefix) {
		t.Fatalf("legacy rows still readable: %v", err)
	}
	tok, err := st.Get(ctx, email)
	if err != nil || tok.AccessToken != "legacy" {
		t.Fatalf("token upgrade: %v", err)
	}
	messages, err := st.GetThreadMessages(ctx, email, "t")
	if err != nil || len(messages) != 1 || !strings.Contains(messages[0].BodyJSON, "private") {
		t.Fatalf("message upgrade: %v", err)
	}
	summary, err := st.GetThreadAIInsights(ctx, email, "t")
	if err != nil || !strings.Contains(summary, "private") {
		t.Fatalf("insight upgrade: %v", err)
	}
}
