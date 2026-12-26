package server

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"golang.org/x/oauth2"

	"github.com/thekiharani/Mailfold/internal/aisvc"
	"github.com/thekiharani/Mailfold/internal/config"
	"github.com/thekiharani/Mailfold/internal/store"
)

type memAccountStore struct {
	accounts map[string]store.AccountInfo
	tokens   map[string]*oauth2.Token
	deleted  []string
	metadata map[string]map[string]any
}

func (m *memAccountStore) Ping(context.Context) error { return nil }
func (m *memAccountStore) Emails(context.Context) ([]string, error) {
	out := make([]string, 0, len(m.tokens))
	for e := range m.tokens {
		out = append(out, e)
	}
	return out, nil
}
func (m *memAccountStore) UpdateToken(_ context.Context, email string, tok *oauth2.Token) error {
	m.tokens[email] = tok
	return nil
}
func (m *memAccountStore) Get(_ context.Context, email string) (*oauth2.Token, error) {
	tok, ok := m.tokens[email]
	if !ok {
		return nil, store.ErrNotFound
	}
	return tok, nil
}
func (m *memAccountStore) Connect(_ context.Context, info store.AccountInfo, tok *oauth2.Token) error {
	m.tokens[info.Email] = tok
	m.accounts[info.Email] = info
	return nil
}
func (m *memAccountStore) GetAccount(_ context.Context, email string) (store.AccountInfo, error) {
	if a, ok := m.accounts[email]; ok {
		return a, nil
	}
	return store.AccountInfo{Email: email, Provider: "gmail"}, nil
}
func (m *memAccountStore) ListAccounts(context.Context) ([]store.AccountInfo, error) {
	out := make([]store.AccountInfo, 0, len(m.accounts))
	for _, a := range m.accounts {
		out = append(out, a)
	}
	return out, nil
}
func (m *memAccountStore) DeleteAccount(_ context.Context, email string) error {
	m.deleted = append(m.deleted, email)
	delete(m.accounts, email)
	delete(m.tokens, email)
	return nil
}
func (m *memAccountStore) GetAccountMetadata(_ context.Context, email string) (map[string]any, error) {
	return m.metadata[email], nil
}
func (m *memAccountStore) MergeAccountMetadata(_ context.Context, email string, patch map[string]any) error {
	if m.metadata == nil {
		m.metadata = make(map[string]map[string]any)
	}
	m.metadata[email] = patch
	return nil
}
func (m *memAccountStore) GetThreadAIInsights(context.Context, string, string) (string, error) {
	return "{}", nil
}
func (m *memAccountStore) SaveThreadAIInsights(context.Context, string, string, string) error {
	return nil
}
func (m *memAccountStore) SuggestContacts(context.Context, []string, string, int) ([]store.ContactSuggestion, error) {
	return []store.ContactSuggestion{}, nil
}

const testKey = "0123456789abcdef0123456789abcdef"

func newTestServer(t *testing.T) *Server {
	t.Helper()
	s, err := New(Options{
		APIKey:        testKey,
		AllowedEmails: []string{"@example.com", "a@b.c"},
		CallbackPath:  "/auth/google/callback",
		UI: fstest.MapFS{
			"index.html":   {Data: []byte("<html>app</html>")},
			"assets/a1.js": {Data: []byte("console.log(1)")},
			"favicon.svg":  {Data: []byte("<svg/>")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func do(h http.Handler, method, path string, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestSessionRoundTripAndTamper(t *testing.T) {
	ss := newSessions()
	now := time.Now()
	ss.now = func() time.Time { return now }

	v, err := ss.encode(session{Emails: []string{"a@b.c"}, Exp: now.Add(time.Hour).Unix()})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := ss.decode(v); !ok || got.Emails[0] != "a@b.c" {
		t.Fatalf("decode = %+v, %v", got, ok)
	}
	if _, ok := ss.decode(v + "x"); ok {
		t.Error("tampered payload accepted")
	}
	other := newSessions()
	if _, ok := other.decode(v); ok {
		t.Error("session from another server accepted")
	}
	ss.now = func() time.Time { return now.Add(2 * time.Hour) }
	if _, ok := ss.decode(v); ok {
		t.Error("expired session accepted")
	}
}

func TestAPIAuth(t *testing.T) {
	s := newTestServer(t)
	h := s.Handler()

	cookie := func(emails ...string) string {
		v, _ := s.sessions.encode(session{Emails: emails, Exp: time.Now().Add(time.Hour).Unix()})
		return cookieName + "=" + v
	}

	cases := []struct {
		name string
		path string
		hdr  map[string]string
		want int
	}{
		{"no credentials", "/api/accounts", nil, http.StatusUnauthorized},
		{"bad bearer", "/api/accounts", map[string]string{"Authorization": "Bearer nope"}, http.StatusUnauthorized},
		{"raw key without scheme", "/api/accounts", map[string]string{"Authorization": testKey}, http.StatusUnauthorized},
		{"forged cookie", "/api/accounts", map[string]string{"Cookie": cookieName + "=abc.def"}, http.StatusUnauthorized},
		{"empty session", "/api/gmail?email=x@y.z", map[string]string{"Cookie": cookie()}, http.StatusUnauthorized},
		{"session for other account", "/api/gmail?email=x@y.z", map[string]string{"Cookie": cookie("a@b.c")}, http.StatusForbidden},
		{"events no auth", "/api/gmail/events?email=a@b.c", nil, http.StatusUnauthorized},
		{"events other account", "/api/gmail/events?email=x@y.z", map[string]string{"Cookie": cookie("a@b.c")}, http.StatusForbidden},
		{"threads no auth", "/api/gmail/threads?email=a@b.c", nil, http.StatusUnauthorized},
		{"threads other account", "/api/gmail/threads?email=x@y.z", map[string]string{"Cookie": cookie("a@b.c")}, http.StatusForbidden},
		{"thread detail no auth", "/api/gmail/threads/t1?email=a@b.c", nil, http.StatusUnauthorized},
		{"thread detail other account", "/api/gmail/threads/t1?email=x@y.z", map[string]string{"Cookie": cookie("a@b.c")}, http.StatusForbidden},
	}
	for _, c := range cases {
		if got := do(h, http.MethodGet, c.path, c.hdr).Code; got != c.want {
			t.Errorf("%s: got %d want %d", c.name, got, c.want)
		}
	}

	// Sync endpoint auth checks (POST).
	if got := do(h, http.MethodPost, "/api/gmail/sync?email=a@b.c", nil).Code; got != http.StatusUnauthorized {
		t.Errorf("sync no auth: got %d want 401", got)
	}
	if got := do(h, http.MethodPost, "/api/gmail/sync?email=x@y.z", map[string]string{"Cookie": cookie("a@b.c"), "Origin": "http://example.com"}).Code; got != http.StatusForbidden {
		t.Errorf("sync other account: got %d want 403", got)
	}

	// CSRF: cookie-authenticated writes from a foreign origin are rejected.
	rec := do(h, http.MethodPost, "/api/gmail/send", map[string]string{
		"Cookie": cookie("a@b.c"), "Origin": "https://evil.example",
	})
	if rec.Code != http.StatusForbidden {
		t.Errorf("cross-origin POST: got %d want 403", rec.Code)
	}
	if rec := do(h, http.MethodPost, "/auth/logout", map[string]string{"Origin": "https://evil.example"}); rec.Code != http.StatusForbidden {
		t.Errorf("cross-origin logout: got %d want 403", rec.Code)
	}
	if rec := do(h, http.MethodPost, "/auth/logout", nil); rec.Code != http.StatusForbidden {
		t.Fatal("accepted logout without origin")
	}
	copied := cookie("a@b.c")
	if rec := do(h, http.MethodPost, "/auth/logout", map[string]string{"Cookie": copied, "Origin": "http://example.com"}); rec.Code != http.StatusNoContent {
		t.Errorf("logout: got %d want 204", rec.Code)
	}
	if rec := do(h, http.MethodGet, "/api/accounts", map[string]string{"Cookie": copied}); rec.Code != http.StatusUnauthorized {
		t.Fatal("copied cookie remained usable after logout")
	}
	s.apiKey = ""
	for _, value := range []string{"Bearer ", "Bearer " + testKey} {
		if rec := do(s.Handler(), http.MethodGet, "/api/accounts", map[string]string{"Authorization": value}); rec.Code != http.StatusUnauthorized {
			t.Fatal("disabled bearer authentication accepted")
		}
	}
}

func TestBrowserAccountIsolation(t *testing.T) {
	s := newTestServer(t)
	s.store = &memAccountStore{accounts: map[string]store.AccountInfo{
		"a@example.com": {Email: "a@example.com", Provider: "gmail"},
		"b@example.com": {Email: "b@example.com", Provider: "zoho"},
	}}
	for _, email := range []string{"a@example.com", "b@example.com"} {
		login := httptest.NewRecorder()
		if err := s.sessions.add(login, httptest.NewRequest(http.MethodGet, "/", nil), email); err != nil {
			t.Fatal(err)
		}
		rec := do(s.Handler(), http.MethodGet, "/api/accounts", map[string]string{
			"Cookie": login.Result().Cookies()[0].String(),
		})
		var result struct {
			Accounts []string     `json:"accounts"`
			Items    []accountDTO `json:"items"`
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &result) != nil ||
			len(result.Accounts) != 1 || result.Accounts[0] != email ||
			len(result.Items) != 1 || result.Items[0].Email != email {
			t.Fatalf("accounts for %s: %d %s", email, rec.Code, rec.Body.String())
		}
	}
}

func TestSPA(t *testing.T) {
	h := newTestServer(t).Handler()

	if rec := do(h, http.MethodGet, "/", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), "app") {
		t.Errorf("/: %d %q", rec.Code, rec.Body.String())
	} else if rec.Header().Get("Cache-Control") != "no-cache" || rec.Header().Get("Content-Security-Policy") == "" {
		t.Errorf("index headers: %v", rec.Header())
	}
	if rec := do(h, http.MethodGet, "/some/client/route", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), "app") {
		t.Errorf("fallback: %d", rec.Code)
	}
	if rec := do(h, http.MethodGet, "/assets/a1.js", nil); rec.Code != 200 || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("asset: %d %v", rec.Code, rec.Header())
	}
	if rec := do(h, http.MethodGet, "/assets/missing.js", nil); rec.Code != http.StatusNotFound {
		t.Errorf("missing asset: got %d want 404 (must not fall back to index.html)", rec.Code)
	}
	if rec := do(h, http.MethodGet, "/healthz", nil); rec.Code != 200 || strings.Contains(rec.Body.String(), "app") {
		t.Errorf("healthz shadowed by SPA: %d", rec.Code)
	}
	if rec := do(h, http.MethodGet, "/api/nope", map[string]string{"Authorization": "Bearer " + testKey}); rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "app") {
		t.Errorf("api 404 shadowed by SPA: %d", rec.Code)
	}
	if rec := do(h, http.MethodPost, "/anything", nil); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST to SPA: got %d", rec.Code)
	}
}

func TestProvidersAndZohoWebhook(t *testing.T) {
	s, err := New(Options{
		APIKey:            testKey,
		ZohoWebhookSecret: "whsec_123",
		CallbackPath:      "/auth/google/callback",
	})
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()

	if rec := do(h, http.MethodGet, "/api/providers", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"zoho":false`) {
		t.Errorf("providers: %d %q", rec.Code, rec.Body.String())
	}
	if rec := do(h, http.MethodGet, "/auth/zoho/login", nil); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("zoho login unconfigured: got %d want 503", rec.Code)
	}
	if rec := do(h, http.MethodPost, "/webhooks/zoho", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("webhook no secret: got %d want 401", rec.Code)
	}
	if rec := do(h, http.MethodPost, "/webhooks/zoho", map[string]string{"X-Webhook-Secret": "whsec_123"}); rec.Code != http.StatusOK {
		t.Errorf("webhook valid secret: got %d want 200", rec.Code)
	}

	unconf := newTestServer(t).Handler()
	if rec := do(unconf, http.MethodPost, "/webhooks/zoho", nil); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("webhook unconfigured: got %d want 503", rec.Code)
	}
}

func TestSecurityHardeningAndDisconnect(t *testing.T) {
	ms := &memAccountStore{
		accounts: map[string]store.AccountInfo{"a@b.c": {Email: "a@b.c", Provider: "gmail"}},
		tokens:   map[string]*oauth2.Token{},
	}
	s, err := New(Options{
		APIKey:        testKey,
		Store:         ms,
		CallbackPath:  "/auth/google/callback",
		AllowedEmails: []string{"a@b.c"},
	})
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	v, _ := s.sessions.encode(session{Emails: []string{"a@b.c"}, Exp: time.Now().Add(time.Hour).Unix()})
	cookieHdr := map[string]string{"Cookie": cookieName + "=" + v, "Origin": "http://example.com"}

	// Sec-Fetch-Site: cross-site must be rejected even with empty Origin.
	if rec := do(h, http.MethodPost, "/api/gmail/sync?email=a@b.c", map[string]string{
		"Cookie": cookieName + "=" + v, "Sec-Fetch-Site": "cross-site",
	}); rec.Code != http.StatusForbidden {
		t.Errorf("cross-site Sec-Fetch-Site: got %d want 403", rec.Code)
	}

	// Rate limiter enforces 429 once burst is exhausted.
	rl := newRateLimiter(60, 2)
	rlH := rl.wrapFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	if got := do(rlH, http.MethodGet, "/", nil).Code; got != http.StatusOK {
		t.Errorf("rl req 1: got %d want 200", got)
	}
	if got := do(rlH, http.MethodGet, "/", nil).Code; got != http.StatusOK {
		t.Errorf("rl req 2: got %d want 200", got)
	}
	if got := do(rlH, http.MethodGet, "/", nil).Code; got != http.StatusTooManyRequests {
		t.Errorf("rl req 3: got %d want 429", got)
	}

	// DELETE /api/accounts disconnects and clears cookie for that account.
	rec := do(h, http.MethodDelete, "/api/accounts?email=a@b.c", cookieHdr)
	if rec.Code != http.StatusOK {
		t.Fatalf("disconnect: got %d %s", rec.Code, rec.Body.String())
	}
	if len(ms.deleted) != 1 || ms.deleted[0] != "a@b.c" {
		t.Errorf("expected a@b.c deleted, got %v", ms.deleted)
	}
	if _, ok := s.sessions.decode(v); ok {
		t.Fatal("disconnected session still valid")
	}
	if !strings.Contains(rec.Header().Get("Set-Cookie"), "Max-Age=0") {
		t.Errorf("expected session cookie cleared, got %q", rec.Header().Get("Set-Cookie"))
	}
}

func TestAIConsent(t *testing.T) {
	s := newTestServer(t)
	s.store = &memAccountStore{}
	service, err := aisvc.New(&config.AIConfig{APIKey: "test", Model: "model-a"})
	if err != nil {
		t.Fatal(err)
	}
	s.ai = service
	const email = "a@example.com"
	cookie, err := s.sessions.encode(session{Emails: []string{email, "b@example.com"}, Exp: time.Now().Add(time.Hour).Unix()})
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	call := func(method, path, body string) int {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: cookieName, Value: cookie})
		r.Header.Set("Origin", "http://example.com")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for _, path := range []string{"summarize", "replies", "draft"} {
		if call("POST", "/api/ai/"+path+"?email="+email, "{}") != http.StatusForbidden {
			t.Fatal("AI request accepted without consent")
		}
	}
	settings := "/api/accounts/settings?email=" + email
	if call("PUT", settings, `{"ai_enabled":true}`) != http.StatusConflict {
		t.Fatal("accepted consent without provider disclosure")
	}
	payload, err := json.Marshal(map[string]any{"ai_enabled": true, "ai_consent": s.aiConsentID()})
	if err != nil {
		t.Fatal(err)
	}
	if call("PUT", settings, string(payload)) != http.StatusOK ||
		call("POST", "/api/ai/draft?email="+email, "{}") != http.StatusBadRequest ||
		call("POST", "/api/ai/draft?email=b@example.com", "{}") != http.StatusForbidden {
		t.Fatal("consent was not scoped to the requesting account")
	}
	s.ai, err = aisvc.New(&config.AIConfig{APIKey: "test", Model: "model-b"})
	if err != nil {
		t.Fatal(err)
	}
	if call("POST", "/api/ai/draft?email="+email, "{}") != http.StatusForbidden {
		t.Fatal("accepted consent for a different model")
	}
}
