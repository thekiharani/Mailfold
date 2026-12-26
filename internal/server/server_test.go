package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestStateStore(t *testing.T) {
	s := newStateStore()
	now := time.Now()
	s.now = func() time.Time { return now }

	login := httptest.NewRequest(http.MethodGet, "https://example.com/auth/google/login", nil)
	start := httptest.NewRecorder()
	st, err := s.Put(start, login, "google", "verifier")
	if err != nil {
		t.Fatal(err)
	}
	cookie := start.Result().Cookies()[0]
	if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.MaxAge != int(stateTTL.Seconds()) {
		t.Fatalf("unexpected login cookie: %v", cookie)
	}
	callback := httptest.NewRequest(http.MethodGet, "https://example.com/auth/google/callback", nil)
	finish := httptest.NewRecorder()
	if _, ok := s.Take(finish, callback, "google", st); ok {
		t.Fatal("accepted callback without browser cookie")
	}
	other := httptest.NewRecorder()
	st2, err := s.Put(other, login, "google", "v2")
	if err != nil {
		t.Fatal(err)
	}
	wrong := *cookie
	wrong.Value = other.Result().Cookies()[0].Value
	foreign := callback.Clone(callback.Context())
	foreign.AddCookie(&wrong)
	if _, ok := s.Take(finish, foreign, "google", st); ok {
		t.Fatal("accepted a different browser")
	}
	callback.AddCookie(cookie)
	callback.AddCookie(other.Result().Cookies()[0])
	if _, ok := s.Take(finish, callback, "zoho", st); ok {
		t.Fatal("accepted a Google login for Zoho")
	}
	if v, ok := s.Take(finish, callback, "google", st); !ok || v != "verifier" {
		t.Fatalf("Take = %q, %v", v, ok)
	}
	if cleared := finish.Result().Cookies()[0]; cleared.Name != cookie.Name || cleared.MaxAge >= 0 {
		t.Fatal("login cookie was not cleared")
	}
	if _, ok := s.Take(finish, callback, "google", st); ok {
		t.Fatal("state must be single-use")
	}

	now = now.Add(stateTTL)
	if _, ok := s.Take(finish, callback, "google", st2); ok {
		t.Fatal("expired state accepted")
	}
}

func TestQueryInt64(t *testing.T) {
	cases := []struct {
		url  string
		want int64
	}{
		{"/?limit=5", 5}, {"/", 20}, {"/?limit=abc", 20}, {"/?limit=0", 20}, {"/?limit=9999", 100},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodGet, c.url, nil)
		if got := queryInt64(r, "limit", 20, 1, 100); got != c.want {
			t.Errorf("%s: got %d want %d", c.url, got, c.want)
		}
	}
}
