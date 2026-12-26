package gsvc

import (
	"context"
	"errors"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"github.com/thekiharani/Mailfold/internal/store"
)

const tokenExpirySkew = time.Minute

// TokenStore is the persistence needed to resolve per-user tokens.
type TokenStore interface {
	Get(ctx context.Context, email string) (*oauth2.Token, error)
	UpdateToken(ctx context.Context, email string, tok *oauth2.Token) error
}

// Tokens resolves fresh OAuth tokens for stored users, caching valid tokens in
// memory and serializing refreshes per email.
type Tokens struct {
	cfg   *oauth2.Config
	store TokenStore

	mu    sync.Mutex
	cache map[string]*oauth2.Token
	locks map[string]*sync.Mutex
}

func NewTokens(cfg *oauth2.Config, s TokenStore) *Tokens {
	return &Tokens{
		cfg:   cfg,
		store: s,
		cache: make(map[string]*oauth2.Token),
		locks: make(map[string]*sync.Mutex),
	}
}

func tokenFresh(tok *oauth2.Token) bool {
	if tok == nil || tok.AccessToken == "" {
		return false
	}
	return tok.Expiry.IsZero() || time.Until(tok.Expiry) > tokenExpirySkew
}

func (t *Tokens) emailLock(email string) *sync.Mutex {
	t.mu.Lock()
	defer t.mu.Unlock()
	l, ok := t.locks[email]
	if !ok {
		l = &sync.Mutex{}
		t.locks[email] = l
	}
	return l
}

// Invalidate removes any cached token for email (e.g. after re-authentication).
func (t *Tokens) Invalidate(email string) {
	lock := t.emailLock(email)
	lock.Lock()
	defer lock.Unlock()
	t.mu.Lock()
	delete(t.cache, email)
	t.mu.Unlock()
}

// Source returns a token source with a valid access token for email.
// It returns an error satisfying IsNotFound if the user has never connected.
func (t *Tokens) Source(ctx context.Context, email string) (oauth2.TokenSource, error) {
	t.mu.Lock()
	cached := t.cache[email]
	t.mu.Unlock()
	if tokenFresh(cached) {
		return oauth2.StaticTokenSource(cached), nil
	}

	lock := t.emailLock(email)
	lock.Lock()
	defer lock.Unlock()

	// Re-check after acquiring the per-email lock in case another goroutine just refreshed.
	t.mu.Lock()
	cached = t.cache[email]
	t.mu.Unlock()
	if tokenFresh(cached) {
		return oauth2.StaticTokenSource(cached), nil
	}

	stored, err := t.store.Get(ctx, email)
	if err != nil {
		return nil, err
	}
	fresh := stored
	if !tokenFresh(stored) {
		refreshed, err := t.cfg.TokenSource(ctx, stored).Token()
		if err != nil {
			return nil, err
		}
		fresh = refreshed
		if fresh.AccessToken != stored.AccessToken || fresh.RefreshToken != stored.RefreshToken {
			if fresh.RefreshToken == "" {
				fresh.RefreshToken = stored.RefreshToken
			}
			if err := t.store.UpdateToken(ctx, email, fresh); err != nil {
				return nil, err
			}
		}
	}

	t.mu.Lock()
	t.cache[email] = fresh
	t.mu.Unlock()

	return oauth2.StaticTokenSource(fresh), nil
}

// IsNotFound reports whether err means no token exists for the user.
func IsNotFound(err error) bool { return errors.Is(err, store.ErrNotFound) }
