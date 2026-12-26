package server

import (
	"encoding/json/v2"
	"html"
	"net/http"
	"regexp"
	"strings"

	"github.com/thekiharani/Mailfold/internal/aisvc"
	"github.com/thekiharani/Mailfold/internal/gsvc"
)

var (
	styleScriptRe = regexp.MustCompile(`(?is)<(style|script)[^>]*>.*?</(style|script)>`)
	brBlockRe     = regexp.MustCompile(`(?i)<\s*(br|/p|/div|/tr|/li|h[1-6]|/h[1-6])\b[^>]*>`)
	htmlTagRe     = regexp.MustCompile(`<[^>]+>`)
	multiSpaceRe  = regexp.MustCompile(`[ \t]{2,}`)
	multiNLRe     = regexp.MustCompile(`\n{3,}`)
)

func htmlToPlainServer(s string) string {
	s = styleScriptRe.ReplaceAllString(s, "")
	s = brBlockRe.ReplaceAllString(s, "\n")
	s = htmlTagRe.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = multiSpaceRe.ReplaceAllString(s, " ")
	s = multiNLRe.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

func threadToAIInputs(detail *gsvc.ThreadDetail) []aisvc.ThreadMessageInput {
	out := make([]aisvc.ThreadMessageInput, 0, len(detail.Messages))
	for _, m := range detail.Messages {
		body := strings.TrimSpace(m.Text)
		if body == "" && m.HTML != "" {
			body = htmlToPlainServer(m.HTML)
		}
		if body == "" {
			body = m.Snippet
		}
		out = append(out, aisvc.ThreadMessageInput{
			From: m.From,
			To:   m.To,
			Date: m.Date,
			Body: body,
		})
	}
	return out
}

type cachedThreadAI struct {
	MsgCount     int      `json:"msg_count,omitempty"`
	Summary      string   `json:"summary,omitempty"`
	KeyPoints    []string `json:"key_points,omitempty"`
	ActionItems  []string `json:"action_items,omitempty"`
	RepliesCount int      `json:"replies_count,omitempty"`
	Replies      []string `json:"replies,omitempty"`
	Model        string   `json:"model,omitempty"`
}

func (s *Server) loadCachedAI(r *http.Request, email, threadID string) cachedThreadAI {
	var c cachedThreadAI
	raw, err := s.store.GetThreadAIInsights(r.Context(), email, threadID)
	if err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &c)
	}
	return c
}

func (s *Server) saveCachedAI(r *http.Request, email, threadID string, c cachedThreadAI) {
	if raw, err := json.Marshal(c); err == nil {
		_ = s.store.SaveThreadAIInsights(r.Context(), email, threadID, string(raw))
	}
}

// Consent is specific to the provider, destination and model shown in settings.
func (s *Server) aiConsentID() string {
	if s.ai == nil {
		return ""
	}
	return s.ai.ProviderName() + " " + s.ai.ModelName() + " " + s.ai.Endpoint()
}

func (s *Server) authorizedAI(w http.ResponseWriter, r *http.Request) (string, bool) {
	email, ok := s.authorizedEmail(w, r)
	if !ok {
		return "", false
	}
	if s.ai == nil {
		writeError(w, http.StatusServiceUnavailable, "AI is not configured")
		return "", false
	}
	meta, err := s.store.GetAccountMetadata(r.Context(), email)
	if err != nil {
		upstreamError(w, "store", err)
		return "", false
	}
	if meta["ai_consent"] != s.aiConsentID() {
		writeError(w, http.StatusForbidden, "Enable AI for this account in settings first")
		return "", false
	}
	return email, true
}

func (s *Server) handleAISummarize(w http.ResponseWriter, r *http.Request) {
	email, ok := s.authorizedAI(w, r)
	if !ok {
		return
	}
	var req struct {
		ThreadID string `json:"thread_id"`
		Force    bool   `json:"force"`
	}
	if !decodeJSON(w, r, &req) || strings.TrimSpace(req.ThreadID) == "" {
		if req.ThreadID == "" {
			writeError(w, http.StatusBadRequest, "thread_id is required")
		}
		return
	}
	if s.syncer == nil {
		writeError(w, http.StatusServiceUnavailable, "thread sync unavailable")
		return
	}
	detail, err := s.syncer.GetThread(r.Context(), email, req.ThreadID)
	if err != nil {
		handleSyncerError(w, email, "thread", err)
		return
	}
	msgCount := len(detail.Messages)
	cached := s.loadCachedAI(r, email, req.ThreadID)
	if !req.Force && cached.Summary != "" && cached.MsgCount == msgCount {
		kp := cached.KeyPoints
		if kp == nil {
			kp = []string{}
		}
		ai := cached.ActionItems
		if ai == nil {
			ai = []string{}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"summary":      cached.Summary,
			"key_points":   kp,
			"action_items": ai,
			"cached":       true,
			"model":        cached.Model,
		})
		return
	}

	res, err := s.ai.SummarizeThread(r.Context(), detail.Subject, threadToAIInputs(detail))
	if err != nil {
		upstreamError(w, "ai", err)
		return
	}
	cached.MsgCount = msgCount
	cached.Summary = res.Summary
	cached.KeyPoints = res.KeyPoints
	cached.ActionItems = res.ActionItems
	cached.Model = s.ai.ModelName()
	s.saveCachedAI(r, email, req.ThreadID, cached)

	writeJSON(w, http.StatusOK, map[string]any{
		"summary":      res.Summary,
		"key_points":   res.KeyPoints,
		"action_items": res.ActionItems,
		"cached":       false,
		"model":        s.ai.ModelName(),
	})
}

func (s *Server) handleAIReplies(w http.ResponseWriter, r *http.Request) {
	email, ok := s.authorizedAI(w, r)
	if !ok {
		return
	}
	var req struct {
		ThreadID string `json:"thread_id"`
		Force    bool   `json:"force"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.ThreadID) == "" {
		writeError(w, http.StatusBadRequest, "thread_id is required")
		return
	}
	if s.syncer == nil {
		writeError(w, http.StatusServiceUnavailable, "thread sync unavailable")
		return
	}
	detail, err := s.syncer.GetThread(r.Context(), email, req.ThreadID)
	if err != nil {
		handleSyncerError(w, email, "thread", err)
		return
	}
	msgCount := len(detail.Messages)
	cached := s.loadCachedAI(r, email, req.ThreadID)
	if !req.Force && len(cached.Replies) > 0 && cached.RepliesCount == msgCount {
		writeJSON(w, http.StatusOK, map[string]any{
			"replies": cached.Replies,
			"cached":  true,
			"model":   cached.Model,
		})
		return
	}

	replies, err := s.ai.SuggestReplies(r.Context(), email, detail.Subject, threadToAIInputs(detail))
	if err != nil {
		upstreamError(w, "ai", err)
		return
	}
	cached.RepliesCount = msgCount
	cached.Replies = replies
	cached.Model = s.ai.ModelName()
	s.saveCachedAI(r, email, req.ThreadID, cached)

	writeJSON(w, http.StatusOK, map[string]any{
		"replies": replies,
		"cached":  false,
		"model":   s.ai.ModelName(),
	})
}

func (s *Server) handleAIDraft(w http.ResponseWriter, r *http.Request) {
	email, ok := s.authorizedAI(w, r)
	if !ok {
		return
	}
	var req struct {
		Instruction  string `json:"instruction"`
		Subject      string `json:"subject"`
		CurrentDraft string `json:"current_draft"`
		ThreadID     string `json:"thread_id"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Instruction) == "" {
		writeError(w, http.StatusBadRequest, "instruction is required")
		return
	}
	var threadMsgs []aisvc.ThreadMessageInput
	if req.ThreadID != "" && s.syncer != nil {
		if detail, err := s.syncer.GetThread(r.Context(), email, req.ThreadID); err == nil {
			threadMsgs = threadToAIInputs(detail)
			if req.Subject == "" {
				req.Subject = detail.Subject
			}
		}
	}
	res, err := s.ai.DraftReply(r.Context(), aisvc.DraftInput{
		Instruction:  req.Instruction,
		AccountEmail: email,
		Subject:      req.Subject,
		CurrentDraft: req.CurrentDraft,
		Thread:       threadMsgs,
	})
	if err != nil {
		upstreamError(w, "ai", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"subject": res.Subject,
		"body":    res.Body,
		"model":   s.ai.ModelName(),
	})
}

func (s *Server) handleGetAccountSettings(w http.ResponseWriter, r *http.Request) {
	email, ok := s.authorizedEmail(w, r)
	if !ok {
		return
	}
	meta, err := s.store.GetAccountMetadata(r.Context(), email)
	if err != nil {
		upstreamError(w, "store", err)
		return
	}
	sigText, _ := meta["signature_text"].(string)
	sigEnabled, _ := meta["signature_enabled"].(bool)
	writeJSON(w, http.StatusOK, map[string]any{
		"email":             email,
		"signature_text":    sigText,
		"signature_enabled": sigEnabled,
		"ai_enabled":        s.ai != nil && meta["ai_consent"] == s.aiConsentID(),
	})
}

func (s *Server) handleUpdateAccountSettings(w http.ResponseWriter, r *http.Request) {
	email, ok := s.authorizedEmail(w, r)
	if !ok {
		return
	}
	var req struct {
		SignatureText    string `json:"signature_text"`
		SignatureEnabled bool   `json:"signature_enabled"`
		AIEnabled        *bool  `json:"ai_enabled"`
		AIConsent        string `json:"ai_consent"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.SignatureText) > 8000 {
		writeError(w, http.StatusBadRequest, "signature is too long (max 8000 chars)")
		return
	}
	patch := map[string]any{
		"signature_text":    req.SignatureText,
		"signature_enabled": req.SignatureEnabled,
	}
	if req.AIEnabled != nil {
		if principalFrom(r.Context()).all {
			writeError(w, http.StatusForbidden, "AI preferences require a browser session")
			return
		}
		patch["ai_consent"] = ""
		if *req.AIEnabled {
			if s.ai == nil || req.AIConsent != s.aiConsentID() {
				writeError(w, http.StatusConflict, "Review the current AI provider in account settings")
				return
			}
			patch["ai_consent"] = req.AIConsent
		}
	}
	if err := s.store.MergeAccountMetadata(r.Context(), email, patch); err != nil {
		upstreamError(w, "store", err)
		return
	}
	s.handleGetAccountSettings(w, r)
}

func (s *Server) handleSuggestContacts(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	filterEmail := strings.TrimSpace(r.URL.Query().Get("email"))
	var emails []string
	if filterEmail != "" && filterEmail != "__all__" {
		if !p.allows(filterEmail) {
			writeError(w, http.StatusForbidden, "not signed in to "+filterEmail)
			return
		}
		emails = []string{filterEmail}
	} else {
		all, err := s.store.ListAccounts(r.Context())
		if err != nil {
			upstreamError(w, "store", err)
			return
		}
		for _, a := range all {
			if p.allows(a.Email) {
				emails = append(emails, a.Email)
			}
		}
	}
	limit := int(queryInt64(r, "limit", 8, 1, 25))
	contacts, err := s.store.SuggestContacts(r.Context(), emails, r.URL.Query().Get("q"), limit)
	if err != nil {
		upstreamError(w, "store", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"contacts": contacts})
}
