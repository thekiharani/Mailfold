package config

import (
	"strings"
	"testing"
)

func TestSecureDefaults(t *testing.T) {
	t.Setenv("GOOGLE_CREDENTIALS_FILE", t.TempDir()+"/no-google.json")
	t.Setenv("ZOHO_CLIENT_ID", "test")
	t.Setenv("ZOHO_CLIENT_SECRET", "test")
	t.Setenv("ZOHO_REDIRECT_URI", "http://localhost:8080/auth/zoho/callback")
	t.Setenv("LISTEN_ADDR", "")
	t.Setenv("DATABASE_URL", "postgres://localhost/mail_test")
	t.Setenv("API_KEY", strings.Repeat("a", 32))
	t.Setenv("ENABLE_API_KEY", "")
	t.Setenv("AI_API_KEY", "")
	t.Setenv("ALLOWED_EMAILS", "user@example.com")
	t.Setenv("TOKEN_ENCRYPTION_KEY", "")
	if _, err := Load(); err == nil {
		t.Fatal("accepted missing encryption key")
	}
	t.Setenv("TOKEN_ENCRYPTION_KEY", strings.Repeat("b", 32))
	t.Setenv("ALLOWED_EMAILS", "")
	if _, err := Load(); err == nil {
		t.Fatal("accepted empty allowlist")
	}
	t.Setenv("ALLOWED_EMAILS", "user@example.com")
	cfg, err := Load()
	if err != nil || cfg.APIKey != "" || cfg.ListenAddr != "127.0.0.1:8080" {
		t.Fatalf("unexpected defaults: %v", err)
	}
	t.Setenv("ENABLE_API_KEY", "true")
	cfg, err = Load()
	if err != nil || cfg.APIKey == "" {
		t.Fatalf("explicit bearer enablement: %v", err)
	}
}

func TestIsEmailAllowed(t *testing.T) {
	if IsEmailAllowed(nil, "anyone@example.com") {
		t.Error("empty allowlist should deny access")
	}
	allowed := []string{"alice@gmail.com", "@noria.co.ke"}
	cases := []struct {
		email string
		want  bool
	}{
		{"alice@gmail.com", true},
		{"ALICE@GMAIL.COM", true},
		{"joseph@noria.co.ke", true},
		{"team@NORIA.CO.KE", true},
		{"eve@gmail.com", false},
		{"eve@notnoria.co.ke", false},
	}
	for _, c := range cases {
		if got := IsEmailAllowed(allowed, c.email); got != c.want {
			t.Errorf("IsEmailAllowed(%q) = %v, want %v", c.email, got, c.want)
		}
	}
}
