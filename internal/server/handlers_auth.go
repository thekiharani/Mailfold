package server

import (
	"context"
	"crypto/subtle"
	"encoding/json/v2"
	"log/slog"
	"net/http"
	"time"

	"golang.org/x/oauth2"
	oauth2api "google.golang.org/api/oauth2/v2"
	"google.golang.org/api/option"

	"github.com/thekiharani/Mailfold/internal/config"
	"github.com/thekiharani/Mailfold/internal/gsvc"
	"github.com/thekiharani/Mailfold/internal/store"
)

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.store.Ping(ctx); err != nil {
		slog.Error("readiness check failed", "err", err)
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (s *Server) handleProviders(w http.ResponseWriter, _ *http.Request) {
	providers := map[string]any{
		"google": s.oauth != nil,
		"zoho":   s.zoho != nil,
		"ai":     s.ai != nil,
	}
	if s.ai != nil {
		providers["ai_provider"] = s.ai.ProviderName()
		providers["ai_model"] = s.ai.ModelName()
		providers["ai_endpoint"] = s.ai.Endpoint()
		providers["ai_consent"] = s.aiConsentID()
	}
	writeJSON(w, http.StatusOK, providers)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if s.oauth == nil {
		writeError(w, http.StatusServiceUnavailable, "Google OAuth is not configured")
		return
	}
	verifier := oauth2.GenerateVerifier()
	state, err := s.states.Put(w, r, "google", verifier)
	if err != nil {
		slog.Error("failed to generate oauth state", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	authURL := s.oauth.AuthCodeURL(
		state,
		oauth2.AccessTypeOffline,
		oauth2.ApprovalForce,
		oauth2.SetAuthURLParam("include_granted_scopes", "true"),
		oauth2.S256ChallengeOption(verifier),
	)
	http.Redirect(w, r, authURL, http.StatusFound)
}

func (s *Server) handleCallback(w http.ResponseWriter, r *http.Request) {
	if s.oauth == nil {
		writeError(w, http.StatusServiceUnavailable, "Google OAuth is not configured")
		return
	}
	q := r.URL.Query()
	state, code := q.Get("state"), q.Get("code")
	if state == "" || code == "" {
		writeError(w, http.StatusBadRequest, "missing state or code")
		return
	}
	verifier, ok := s.states.Take(w, r, "google", state)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid or expired OAuth state")
		return
	}

	tok, err := s.oauth.Exchange(r.Context(), code, oauth2.VerifierOption(verifier))
	if err != nil {
		slog.Error("token exchange failed", "err", err)
		writeError(w, http.StatusBadGateway, "token exchange failed")
		return
	}

	svc, err := oauth2api.NewService(r.Context(), option.WithTokenSource(oauth2.StaticTokenSource(tok)))
	if err != nil {
		slog.Error("oauth2 service init failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	info, err := svc.Userinfo.Get().Context(r.Context()).Do()
	if err != nil {
		slog.Error("userinfo lookup failed", "err", err)
		writeError(w, http.StatusBadGateway, "userinfo lookup failed")
		return
	}

	if info.VerifiedEmail == nil || !*info.VerifiedEmail || !config.IsEmailAllowed(s.allowedEmails, info.Email) {
		slog.Warn("rejected disallowed google account", "email", info.Email)
		writeError(w, http.StatusForbidden, "account not allowed on this server")
		return
	}

	if err := s.store.Connect(r.Context(), store.AccountInfo{Email: info.Email, Provider: "gmail", AccountKey: info.Id}, tok); err != nil {
		upstreamError(w, "store", err)
		return
	}
	s.tokens.Invalidate(info.Email)
	if s.syncer != nil {
		s.syncer.TriggerSync(info.Email)
	}

	if err := s.sessions.add(w, r, info.Email); err != nil {
		slog.Error("failed to create session", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	dest := s.front
	if dest == "" {
		dest = "/"
	}
	http.Redirect(w, r, dest, http.StatusFound)
}

func (s *Server) handleZohoLogin(w http.ResponseWriter, r *http.Request) {
	if s.zoho == nil {
		writeError(w, http.StatusServiceUnavailable, "Zoho Mail is not configured (set ZOHO_CLIENT_ID and ZOHO_CLIENT_SECRET)")
		return
	}
	state, err := s.states.Put(w, r, "zoho", "")
	if err != nil {
		slog.Error("failed to generate zoho oauth state", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	http.Redirect(w, r, s.zoho.AuthCodeURL(state), http.StatusFound)
}

func (s *Server) handleZohoCallback(w http.ResponseWriter, r *http.Request) {
	if s.zoho == nil {
		writeError(w, http.StatusServiceUnavailable, "Zoho Mail is not configured")
		return
	}
	q := r.URL.Query()
	state, code := q.Get("state"), q.Get("code")
	if state == "" || code == "" {
		writeError(w, http.StatusBadRequest, "missing state or code")
		return
	}
	if _, ok := s.states.Take(w, r, "zoho", state); !ok {
		writeError(w, http.StatusBadRequest, "invalid or expired OAuth state")
		return
	}

	tok, err := s.zoho.ExchangeCode(r.Context(), code)
	if err != nil {
		slog.Error("zoho token exchange failed", "err", err)
		writeError(w, http.StatusBadGateway, "Zoho token exchange failed")
		return
	}

	accounts, err := s.zoho.ListAccountsWithToken(r.Context(), tok.AccessToken)
	if err != nil || len(accounts) == 0 {
		slog.Error("zoho account discovery failed", "err", err, "count", len(accounts))
		writeError(w, http.StatusBadGateway, "no Zoho Mail accounts found for this login")
		return
	}

	for _, acc := range accounts {
		if !config.IsEmailAllowed(s.allowedEmails, acc.EmailAddress) {
			writeError(w, http.StatusForbidden, "account not allowed on this server")
			return
		}
	}
	var linked []string
	for _, acc := range accounts {
		info := store.AccountInfo{Email: acc.EmailAddress, Provider: "zoho", AccountKey: acc.AccountKey}
		if err := s.store.Connect(r.Context(), info, tok); err != nil {
			upstreamError(w, "store", err)
			return
		}
		s.zoho.Invalidate(acc.EmailAddress)
		linked = append(linked, acc.EmailAddress)
		if s.syncer != nil {
			s.syncer.TriggerSync(acc.EmailAddress)
		}
	}
	if err := s.sessions.add(w, r, linked...); err != nil {
		writeError(w, http.StatusInternalServerError, "could not create session")
		return
	}

	dest := s.front
	if dest == "" {
		dest = "/"
	}
	http.Redirect(w, r, dest, http.StatusFound)
}

func (s *Server) handleZohoWebhook(w http.ResponseWriter, r *http.Request) {
	if s.zohoWebhookSecret == "" {
		writeError(w, http.StatusServiceUnavailable, "webhook secret not configured")
		return
	}
	got := r.Header.Get("X-Webhook-Secret")
	if subtle.ConstantTimeCompare([]byte(got), []byte(s.zohoWebhookSecret)) != 1 {
		writeError(w, http.StatusUnauthorized, "invalid webhook secret")
		return
	}

	var payload struct {
		AccountID    string `json:"accountId"`
		AccountIDAlt string `json:"account_id"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	_ = json.UnmarshalRead(r.Body, &payload)
	key := payload.AccountID
	if key == "" {
		key = payload.AccountIDAlt
	}
	if key != "" && s.syncer != nil {
		if err := s.syncer.HandleZohoWebhook(r.Context(), key); err != nil {
			slog.Warn("zoho webhook account lookup failed", "account_id", key, "err", err)
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleDisconnectAccount(w http.ResponseWriter, r *http.Request) {
	email, ok := s.authorizedEmail(w, r)
	if !ok {
		return
	}
	info, err := s.store.GetAccount(r.Context(), email)
	if err != nil {
		slog.Warn("disconnect account lookup failed", "email", email, "err", err)
	}
	if tok, err := s.store.Get(r.Context(), email); err == nil && tok != nil {
		revokeCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		if info.Provider == "zoho" && s.zoho != nil {
			if err := s.zoho.RevokeToken(revokeCtx, tok); err != nil {
				slog.Warn("zoho token revoke failed", "email", email, "err", err)
			}
		} else {
			if err := gsvc.RevokeToken(revokeCtx, tok); err != nil {
				slog.Warn("google token revoke failed", "email", email, "err", err)
			}
		}
		cancel()
	}

	if err := s.store.DeleteAccount(r.Context(), email); err != nil {
		upstreamError(w, "store", err)
		return
	}
	if s.tokens != nil {
		s.tokens.Invalidate(email)
	}
	if s.zoho != nil {
		s.zoho.Invalidate(email)
	}
	if err := s.sessions.disconnect(w, r, email); err != nil {
		s.sessions.clear(w, r)
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "disconnected"})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if !s.sameOrigin(r) {
		writeError(w, http.StatusForbidden, "cross-origin request rejected")
		return
	}
	s.sessions.clear(w, r)
	w.WriteHeader(http.StatusNoContent)
}
