package server

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"slices"
	"sync"
	"time"
)

const (
	cookieName = "mail_session"
	sessionTTL = 7 * 24 * time.Hour
)

type session struct {
	Emails []string
	Exp    int64
}

// Sessions are local to the single server process. Restarting it revokes all
// sessions. Only a digest of each opaque browser credential is kept in memory.
type sessions struct {
	mu     sync.Mutex
	active map[[sha256.Size]byte]session
	now    func() time.Time
}

func newSessions() *sessions {
	return &sessions{active: make(map[[sha256.Size]byte]session), now: time.Now}
}

func (s *sessions) encode(sess session) (string, error) {
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return "", err
	}
	value := base64.RawURLEncoding.EncodeToString(secret[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().Unix()
	for id, entry := range s.active {
		if entry.Exp <= now {
			delete(s.active, id)
		}
	}
	sess.Emails = slices.Clone(sess.Emails)
	s.active[sha256.Sum256([]byte(value))] = sess
	return value, nil
}

func (s *sessions) decode(value string) (session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := sha256.Sum256([]byte(value))
	entry, ok := s.active[id]
	if !ok || entry.Exp <= s.now().Unix() {
		delete(s.active, id)
		return session{}, false
	}
	entry.Emails = slices.Clone(entry.Emails)
	return entry, true
}

func (s *sessions) fromRequest(r *http.Request) (session, bool) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return session{}, false
	}
	return s.decode(c.Value)
}

func isSecure(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

func (s *sessions) issue(w http.ResponseWriter, r *http.Request, emails []string) error {
	value, err := s.encode(session{Emails: emails, Exp: s.now().Add(sessionTTL).Unix()})
	if err != nil {
		return err
	}
	s.revoke(r)
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: value, Path: "/", MaxAge: int(sessionTTL.Seconds()),
		HttpOnly: true, Secure: isSecure(r), SameSite: http.SameSiteLaxMode,
	})
	return nil
}

func (s *sessions) add(w http.ResponseWriter, r *http.Request, emails ...string) error {
	entry, _ := s.fromRequest(r)
	for _, email := range emails {
		if !slices.Contains(entry.Emails, email) {
			entry.Emails = append(entry.Emails, email)
		}
	}
	return s.issue(w, r, entry.Emails)
}

func (s *sessions) revoke(r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		s.mu.Lock()
		delete(s.active, sha256.Sum256([]byte(c.Value)))
		s.mu.Unlock()
	}
}

// Disconnect invalidates every browser that held the mailbox, including
// sessions that would otherwise regain access when the address reconnects.
func (s *sessions) disconnect(w http.ResponseWriter, r *http.Request, email string) error {
	entry, ok := s.fromRequest(r)
	s.mu.Lock()
	for id, current := range s.active {
		if slices.Contains(current.Emails, email) {
			delete(s.active, id)
		}
	}
	s.mu.Unlock()
	if !ok {
		return nil
	}
	remaining := slices.DeleteFunc(entry.Emails, func(e string) bool { return e == email })
	if len(remaining) == 0 {
		s.clear(w, r)
		return nil
	}
	return s.issue(w, r, remaining)
}

func (s *sessions) clear(w http.ResponseWriter, r *http.Request) {
	s.revoke(r)
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: isSecure(r), SameSite: http.SameSiteLaxMode,
	})
}
