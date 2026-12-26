package server

import (
	"context"
	"crypto/subtle"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/thekiharani/Mailfold/internal/config"
)

type principalKey struct{}

// principal is the authenticated caller of /api/*.
type principal struct {
	all    bool     // API-key holder: may access every connected account
	emails []string // session holder: only the accounts this browser signed in to
}

func (p principal) allows(email string) bool {
	return p.all || slices.Contains(p.emails, email)
}

func principalFrom(ctx context.Context) principal {
	p, _ := ctx.Value(principalKey{}).(principal)
	return p
}

// authenticate accepts either "Authorization: Bearer <API_KEY>" (scripts)
// or an active session cookie (the browser UI).
func (s *Server) authenticate(next http.Handler) http.Handler {
	want := []byte(s.apiKey)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); len(want) > 0 && ok &&
			subtle.ConstantTimeCompare([]byte(got), want) == 1 {
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{all: true})))
			return
		}
		if sess, ok := s.sessions.fromRequest(r); ok && len(sess.Emails) > 0 {
			for _, email := range sess.Emails {
				if !config.IsEmailAllowed(s.allowedEmails, email) {
					writeError(w, http.StatusForbidden, "account not allowed")
					return
				}
			}
			// Cookie auth is ambient, so require same-origin for anything that changes state (CSRF).
			if !safeMethod(r.Method) && !s.sameOrigin(r) {
				writeError(w, http.StatusForbidden, "cross-origin request rejected")
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{emails: sess.Emails})))
			return
		}
		w.Header().Set("WWW-Authenticate", `Bearer realm="api"`)
		writeError(w, http.StatusUnauthorized, "authentication required")
	})
}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

// sameOrigin checks Sec-Fetch-Site and Origin against the request host and configured frontend.
func (s *Server) sameOrigin(r *http.Request) bool {
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return r.Header.Get("Sec-Fetch-Site") == "same-origin"
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	scheme := "http"
	if isSecure(r) {
		scheme = "https"
	}
	if u.Host == r.Host && u.Scheme == scheme {
		return true
	}
	if s.front != "" {
		if f, err := url.Parse(s.front); err == nil && f.Host == u.Host && f.Scheme == u.Scheme {
			return true
		}
	}
	return false
}
