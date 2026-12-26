package server

import (
	"log/slog"
	"net/http"

	"golang.org/x/oauth2"

	"github.com/thekiharani/Mailfold/internal/gsvc"
)

// tokenSource resolves the caller's token source, writing the error response itself on failure.
func (s *Server) tokenSource(w http.ResponseWriter, r *http.Request) (email string, ts oauth2.TokenSource, ok bool) {
	email = r.URL.Query().Get("email")
	if email == "" {
		writeError(w, http.StatusBadRequest, "email query parameter is required")
		return "", nil, false
	}
	if !principalFrom(r.Context()).allows(email) {
		writeError(w, http.StatusForbidden, "not signed in to "+email)
		return "", nil, false
	}
	ts, err := s.tokens.Source(r.Context(), email)
	if err != nil {
		if gsvc.IsNotFound(err) {
			writeError(w, http.StatusNotFound, "no saved token for "+email+"; visit /auth/google/login first")
			return "", nil, false
		}
		slog.Error("token lookup/refresh failed", "email", email, "err", err)
		writeError(w, http.StatusBadGateway, "token refresh failed; re-authorize at /auth/google/login")
		return "", nil, false
	}
	return email, ts, true
}

func upstreamError(w http.ResponseWriter, api string, err error) {
	slog.Error("upstream api call failed", "api", api, "err", err)
	writeError(w, http.StatusBadGateway, "upstream API error")
}

func (s *Server) handleGmail(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := queryInt64(r, "limit", 20, 1, 500)
	if s.syncer != nil {
		email, ok := s.authorizedEmail(w, r)
		if !ok {
			return
		}
		labelID := ""
		if len(q["label"]) > 0 {
			labelID = q["label"][0]
		}
		page, err := s.syncer.ListMessages(r.Context(), email, labelID, q.Get("page_token"), q.Get("q"), int(limit))
		if err != nil {
			handleSyncerError(w, email, "gmail", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"email":                email,
			"next_page_token":      page.NextPageToken,
			"result_size_estimate": page.ResultSizeEstimate,
			"messages":             page.Messages,
		})
		return
	}

	email, ts, ok := s.tokenSource(w, r)
	if !ok {
		return
	}
	page, err := gsvc.ListMessages(r.Context(), ts, limit, q.Get("page_token"), q.Get("q"), q["label"])
	if err != nil {
		upstreamError(w, "gmail", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"email":                email,
		"next_page_token":      page.NextPageToken,
		"result_size_estimate": page.ResultSizeEstimate,
		"messages":             page.Messages,
	})
}

func (s *Server) authorizedEmail(w http.ResponseWriter, r *http.Request) (string, bool) {
	email := r.URL.Query().Get("email")
	if email == "" {
		writeError(w, http.StatusBadRequest, "email query parameter is required")
		return "", false
	}
	if !principalFrom(r.Context()).allows(email) {
		writeError(w, http.StatusForbidden, "not signed in to "+email)
		return "", false
	}
	return email, true
}

func handleSyncerError(w http.ResponseWriter, email, api string, err error) {
	if gsvc.IsNotFound(err) {
		writeError(w, http.StatusNotFound, "no saved token for "+email+"; visit /auth/google/login first")
		return
	}
	upstreamError(w, api, err)
}

func (s *Server) handleCalendar(w http.ResponseWriter, r *http.Request) {
	if s.syncer != nil {
		emails, ok := s.workspaceEmailsForRequest(r)
		if !ok {
			writeError(w, http.StatusForbidden, "not signed in to requested account")
			return
		}
		from, to := parseTimeRange(r)
		limit := int(queryInt64(r, "limit", 100, 1, 500))
		events, err := s.syncer.ListCalendarEvents(r.Context(), emails, from, to, limit)
		if err != nil {
			upstreamError(w, "calendar", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"email":           r.URL.Query().Get("email"),
			"next_page_token": "",
			"events":          events,
		})
		return
	}
	email, ts, ok := s.tokenSource(w, r)
	if !ok {
		return
	}
	page, err := gsvc.ListUpcomingEvents(r.Context(), ts,
		queryInt64(r, "limit", 20, 1, 250), r.URL.Query().Get("page_token"))
	if err != nil {
		upstreamError(w, "calendar", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"email":           email,
		"next_page_token": page.NextPageToken,
		"events":          page.Events,
	})
}

func (s *Server) handleContacts(w http.ResponseWriter, r *http.Request) {
	if s.syncer != nil {
		emails, ok := s.workspaceEmailsForRequest(r)
		if !ok {
			writeError(w, http.StatusForbidden, "not signed in to requested account")
			return
		}
		limit := int(queryInt64(r, "limit", 200, 1, 1000))
		contacts, err := s.syncer.ListContacts(r.Context(), emails, r.URL.Query().Get("q"), limit)
		if err != nil {
			upstreamError(w, "contacts", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"email":           r.URL.Query().Get("email"),
			"total_items":     len(contacts),
			"next_page_token": "",
			"contacts":        contacts,
		})
		return
	}
	email, ts, ok := s.tokenSource(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	sortOrder := q.Get("sort_order")
	if sortOrder == "" {
		sortOrder = "FIRST_NAME_ASCENDING"
	}
	page, err := gsvc.ListContacts(r.Context(), ts,
		queryInt64(r, "limit", 20, 1, 1000), q.Get("page_token"), sortOrder)
	if err != nil {
		upstreamError(w, "contacts", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"email":           email,
		"total_items":     page.TotalItems,
		"next_page_token": page.NextPageToken,
		"contacts":        page.Contacts,
	})
}
