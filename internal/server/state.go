package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"sync"
	"time"
)

const stateTTL = 10 * time.Minute

type stateEntry struct {
	provider string
	browser  string
	verifier string
	expires  time.Time
}

// stateStore holds in-flight OAuth state -> PKCE verifier pairs with a TTL.
// In a multi-replica deployment, replace with a shared store (e.g. Redis).
type stateStore struct {
	mu  sync.Mutex
	m   map[string]stateEntry
	now func() time.Time
}

func newStateStore() *stateStore {
	return &stateStore{m: make(map[string]stateEntry), now: time.Now}
}

// A separate cookie per attempt lets multiple login tabs finish independently.
func (s *stateStore) Put(w http.ResponseWriter, r *http.Request, provider, verifier string) (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	state := hex.EncodeToString(b[:16])
	browser := hex.EncodeToString(b[16:])

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for k, v := range s.m { // opportunistic expiry sweep bounds memory
		if now.After(v.expires) {
			delete(s.m, k)
		}
	}
	s.m[state] = stateEntry{provider: provider, browser: browser, verifier: verifier, expires: now.Add(stateTTL)}
	http.SetCookie(w, &http.Cookie{
		Name: "mail_oauth_" + state, Value: browser, Path: "/", MaxAge: int(stateTTL.Seconds()),
		HttpOnly: true, Secure: isSecure(r), SameSite: http.SameSiteLaxMode,
	})
	return state, nil
}

// Take consumes a state only for the provider and browser that started the flow.
func (s *stateStore) Take(w http.ResponseWriter, r *http.Request, provider, state string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.m[state]
	if !ok || e.provider != provider {
		return "", false
	}
	if !s.now().Before(e.expires) {
		delete(s.m, state)
		return "", false
	}
	cookie, err := r.Cookie("mail_oauth_" + state)
	if err != nil || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(e.browser)) != 1 {
		return "", false
	}
	delete(s.m, state)
	http.SetCookie(w, &http.Cookie{
		Name: cookie.Name, Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: isSecure(r), SameSite: http.SameSiteLaxMode,
	})
	return e.verifier, true
}
