// Package config loads and validates runtime configuration from the environment.
package config

import (
	"crypto/hkdf"
	"crypto/sha256"
	"fmt"
	"net/url"
	"os"
	"strings"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

// Scopes requested from Google during the OAuth consent flow.
var Scopes = []string{
	"openid",
	"https://www.googleapis.com/auth/userinfo.email",
	"https://www.googleapis.com/auth/userinfo.profile",
	"https://www.googleapis.com/auth/gmail.modify",
	"https://www.googleapis.com/auth/calendar.events",
	"https://www.googleapis.com/auth/contacts",
}

const minSecretLen = 32

// ZohoConfig holds OAuth and regional settings for Direct Zoho APIs (.com DC by default).
type ZohoConfig struct {
	ClientID      string
	ClientSecret  string
	RedirectURI   string
	AccountsURL   string
	MailURL       string
	CalendarURL   string
	ContactsURL   string
	WebhookSecret string
}

func deriveZohoServiceURL(mailURL, service string) string {
	u, err := url.Parse(mailURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "https://" + service + ".zoho.com"
	}
	if rest, ok := strings.CutPrefix(u.Host, "mail."); ok {
		return u.Scheme + "://" + service + "." + rest
	}
	return "https://" + service + ".zoho.com"
}

// AIConfig holds settings for the optional provider-agnostic AI assistant.
type AIConfig struct {
	Provider string // "openrouter" (extensible to openai, anthropic, gemini)
	APIKey   string
	Model    string
	BaseURL  string
}

// Config is the fully validated application configuration.
type Config struct {
	ListenAddr    string
	DatabaseURL   string
	APIKey        string // optional all-account bearer token
	EncryptionKey []byte // required 32-byte AES key
	OAuth         *oauth2.Config
	Zoho          *ZohoConfig
	AI            *AIConfig
	CallbackPath  string
	FrontendURL   string   // optional: where to send the browser after OAuth
	AllowedEmails []string // required allowlist (exact emails or @domain)
}

// Load reads configuration from environment variables.
//
//	GOOGLE_CREDENTIALS_FILE  path to OAuth client JSON   (default credentials.json)
//	GOOGLE_REDIRECT_URI      overrides redirect_uri in the credentials file
//	ZOHO_CLIENT_ID           Zoho OAuth client ID        (optional, enables Zoho Mail)
//	ZOHO_CLIENT_SECRET       Zoho OAuth client secret    (optional, enables Zoho Mail)
//	ZOHO_REDIRECT_URI        default <origin>/auth/zoho/callback
//	ZOHO_ACCOUNTS_URL        default https://accounts.zoho.com
//	ZOHO_MAIL_URL            default https://mail.zoho.com
//	ZOHO_WEBHOOK_SECRET      secret for POST /webhooks/zoho (optional)
//	DATABASE_URL             postgres connection string    (required)
//	LISTEN_ADDR              listen address              (default 127.0.0.1:8080)
//	ENABLE_API_KEY           true to allow all-account bearer authentication
//	API_KEY                  required only when ENABLE_API_KEY=true
//	FRONTEND_URL             redirect target after OAuth (optional)
//	ALLOWED_EMAILS           comma-separated emails or @domains (required)
//	AI_PROVIDER              default openrouter                 (optional)
//	AI_API_KEY               LLM API key                        (optional, enables AI)
//	AI_MODEL                 default anthropic/claude-haiku-5.5 (optional)
//	AI_BASE_URL              default https://openrouter.ai/api/v1 (optional)
//	TOKEN_ENCRYPTION_KEY     secret string, >=32 chars   (required)
func Load() (*Config, error) {
	var (
		oauthCfg     *oauth2.Config
		redirect     *url.URL
		callbackPath = "/auth/google/callback"
	)

	credsFile := envOr("GOOGLE_CREDENTIALS_FILE", "credentials.json")
	raw, credsErr := os.ReadFile(credsFile)
	if credsErr == nil {
		cfg, err := google.ConfigFromJSON(raw, Scopes...)
		if err != nil {
			return nil, fmt.Errorf("parse credentials file: %w", err)
		}
		if v := os.Getenv("GOOGLE_REDIRECT_URI"); v != "" {
			cfg.RedirectURL = v
		}
		if cfg.RedirectURL == "" {
			return nil, fmt.Errorf("credentials must include a redirect_uri or set GOOGLE_REDIRECT_URI")
		}
		parsed, err := url.Parse(cfg.RedirectURL)
		if err != nil {
			return nil, fmt.Errorf("invalid redirect uri %q: %w", cfg.RedirectURL, err)
		}
		oauthCfg = cfg
		redirect = parsed
		if parsed.Path != "" {
			callbackPath = parsed.Path
		}
	}

	var zohoCfg *ZohoConfig
	zID := strings.TrimSpace(os.Getenv("ZOHO_CLIENT_ID"))
	zSecret := strings.TrimSpace(os.Getenv("ZOHO_CLIENT_SECRET"))
	if zID != "" && zSecret != "" {
		defaultZohoRedirect := "http://localhost:8080/auth/zoho/callback"
		if redirect != nil && redirect.Scheme != "" && redirect.Host != "" {
			defaultZohoRedirect = fmt.Sprintf("%s://%s/auth/zoho/callback", redirect.Scheme, redirect.Host)
		}
		mailURL := strings.TrimRight(envOr("ZOHO_MAIL_URL", "https://mail.zoho.com"), "/")
		zohoCfg = &ZohoConfig{
			ClientID:      zID,
			ClientSecret:  zSecret,
			RedirectURI:   envOr("ZOHO_REDIRECT_URI", defaultZohoRedirect),
			AccountsURL:   strings.TrimRight(envOr("ZOHO_ACCOUNTS_URL", "https://accounts.zoho.com"), "/"),
			MailURL:       mailURL,
			CalendarURL:   strings.TrimRight(envOr("ZOHO_CALENDAR_URL", deriveZohoServiceURL(mailURL, "calendar")), "/"),
			ContactsURL:   strings.TrimRight(envOr("ZOHO_CONTACTS_URL", deriveZohoServiceURL(mailURL, "contacts")), "/"),
			WebhookSecret: strings.TrimSpace(os.Getenv("ZOHO_WEBHOOK_SECRET")),
		}
		if redirect == nil {
			if parsed, err := url.Parse(zohoCfg.RedirectURI); err == nil {
				redirect = parsed
			}
		}
	}

	if oauthCfg == nil && zohoCfg == nil {
		return nil, fmt.Errorf("configure Google (%s) or Zoho (ZOHO_CLIENT_ID + ZOHO_CLIENT_SECRET): %w", credsFile, credsErr)
	}

	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		port := "8080"
		if redirect != nil && redirect.Port() != "" {
			port = redirect.Port()
		}
		addr = "127.0.0.1:" + port
	}

	var apiKey string
	if os.Getenv("ENABLE_API_KEY") == "true" {
		apiKey = strings.TrimSpace(os.Getenv("API_KEY"))
		if len(apiKey) < minSecretLen || apiKey == strings.TrimSpace(os.Getenv("TOKEN_ENCRYPTION_KEY")) {
			return nil, fmt.Errorf("API_KEY must be a separate secret of at least 32 characters")
		}
	}

	var encKey []byte
	if v := strings.TrimSpace(os.Getenv("TOKEN_ENCRYPTION_KEY")); v != "" {
		if len(v) < minSecretLen {
			return nil, fmt.Errorf("TOKEN_ENCRYPTION_KEY must be at least %d characters", minSecretLen)
		}
		// Derive a uniform 32-byte AES-256 key from the secret string.
		var err error
		// Preserve the original derivation label for existing encrypted mailboxes.
		encKey, err = hkdf.Key(sha256.New, []byte(v), nil, "google-apis-go token encryption v1", 32)
		if err != nil {
			return nil, fmt.Errorf("derive encryption key: %w", err)
		}
	} else {
		return nil, fmt.Errorf("TOKEN_ENCRYPTION_KEY is required")
	}

	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if databaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required (e.g. postgres://postgres:postgres@localhost:5432/mail?sslmode=disable)")
	}

	var allowed []string
	if raw := strings.TrimSpace(os.Getenv("ALLOWED_EMAILS")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			v := strings.ToLower(strings.TrimSpace(part))
			if v == "" {
				continue
			}
			_, domain, ok := strings.Cut(v, "@")
			if !ok || domain == "" || strings.ContainsAny(v, " \t\r\n*") || strings.Contains(domain, "@") {
				return nil, fmt.Errorf("ALLOWED_EMAILS must contain email addresses or @domains")
			}
			allowed = append(allowed, v)
		}
	}
	if len(allowed) == 0 {
		return nil, fmt.Errorf("ALLOWED_EMAILS is required")
	}

	var aiCfg *AIConfig
	if key := strings.TrimSpace(os.Getenv("AI_API_KEY")); key != "" {
		aiCfg = &AIConfig{
			Provider: strings.ToLower(envOr("AI_PROVIDER", "openrouter")),
			APIKey:   key,
			Model:    envOr("AI_MODEL", "anthropic/claude-haiku-5.5"),
			BaseURL:  strings.TrimRight(envOr("AI_BASE_URL", "https://openrouter.ai/api/v1"), "/"),
		}
		endpoint, err := url.Parse(aiCfg.BaseURL)
		if err != nil || endpoint.Scheme != "https" || endpoint.Hostname() == "" ||
			endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
			return nil, fmt.Errorf("AI_BASE_URL must be an HTTPS endpoint without credentials, query or fragment")
		}
	}

	return &Config{
		ListenAddr:    addr,
		DatabaseURL:   databaseURL,
		APIKey:        apiKey,
		EncryptionKey: encKey,
		OAuth:         oauthCfg,
		Zoho:          zohoCfg,
		AI:            aiCfg,
		CallbackPath:  callbackPath,
		FrontendURL:   strings.TrimSpace(os.Getenv("FRONTEND_URL")),
		AllowedEmails: allowed,
	}, nil
}

// IsEmailAllowed reports whether email matches allowed (exact match or @domain suffix).
// An empty allowlist denies access.
func IsEmailAllowed(allowed []string, email string) bool {
	e := strings.ToLower(strings.TrimSpace(email))
	if e == "" || strings.HasPrefix(e, "@") {
		return false
	}
	for _, entry := range allowed {
		entry = strings.ToLower(strings.TrimSpace(entry))
		if entry == "" {
			continue
		}
		if strings.HasPrefix(entry, "@") {
			if strings.HasSuffix(e, entry) {
				return true
			}
			continue
		}
		if e == entry {
			return true
		}
	}
	return false
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
