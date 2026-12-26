package server

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/thekiharani/Mailfold/internal/gsvc"
	"github.com/thekiharani/Mailfold/internal/zohosvc"
)

const zohoReauthMessage = "Zoho account needs re-authorization for Calendar & Contacts — reconnect it via Add Zoho account"

func writeWorkspaceError(w http.ResponseWriter, api string, err error) {
	if zohosvc.IsScopeError(err) {
		writeError(w, http.StatusForbidden, zohoReauthMessage)
		return
	}
	upstreamError(w, api, err)
}

func (s *Server) workspaceEmailsForRequest(r *http.Request) ([]string, bool) {
	p := principalFrom(r.Context())
	requested := strings.TrimSpace(r.URL.Query().Get("email"))
	if requested != "" && requested != allAccountsKey {
		if !p.allows(requested) {
			return nil, false
		}
		return []string{requested}, true
	}
	accs, err := s.principalAccounts(r.Context(), p)
	if err != nil {
		return nil, false
	}
	out := make([]string, 0, len(accs))
	for _, a := range accs {
		out = append(out, a.Email)
	}
	return out, true
}

func (s *Server) handleCreateCalendarEvent(w http.ResponseWriter, r *http.Request) {
	email, ok := s.authorizedEmail(w, r)
	if !ok {
		return
	}
	if s.syncer == nil {
		writeError(w, http.StatusServiceUnavailable, "calendar sync unavailable")
		return
	}
	var in gsvc.CreateEventInput
	if !decodeJSON(w, r, &in) {
		return
	}
	ev, err := s.syncer.CreateCalendarEvent(r.Context(), email, in)
	if err != nil {
		writeWorkspaceError(w, "calendar", err)
		return
	}
	writeJSON(w, http.StatusCreated, ev)
}

func (s *Server) handleDeleteCalendarEvent(w http.ResponseWriter, r *http.Request) {
	email, ok := s.authorizedEmail(w, r)
	if !ok {
		return
	}
	if s.syncer == nil {
		writeError(w, http.StatusServiceUnavailable, "calendar sync unavailable")
		return
	}
	if err := s.syncer.DeleteCalendarEvent(r.Context(), email, r.PathValue("id")); err != nil {
		writeWorkspaceError(w, "calendar", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleSyncCalendar(w http.ResponseWriter, r *http.Request) {
	if s.syncer == nil {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	emails, ok := s.workspaceEmailsForRequest(r)
	if !ok {
		writeError(w, http.StatusForbidden, "not signed in to requested account")
		return
	}
	errs := make([]error, len(emails))
	var wg sync.WaitGroup
	for i, e := range emails {
		wg.Go(func() { errs[i] = s.syncer.SyncCalendar(r.Context(), e) })
	}
	wg.Wait()

	var firstErr error
	failures := 0
	for _, err := range errs {
		if err != nil {
			failures++
			if firstErr == nil || zohosvc.IsScopeError(err) {
				firstErr = err
			}
		}
	}
	if len(emails) > 0 && (len(emails) == 1 && failures == 1 || failures == len(emails)) {
		writeWorkspaceError(w, "calendar", firstErr)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleCreateContact(w http.ResponseWriter, r *http.Request) {
	email, ok := s.authorizedEmail(w, r)
	if !ok {
		return
	}
	if s.syncer == nil {
		writeError(w, http.StatusServiceUnavailable, "contacts sync unavailable")
		return
	}
	var in gsvc.CreateContactInput
	if !decodeJSON(w, r, &in) {
		return
	}
	c, err := s.syncer.CreateContact(r.Context(), email, in)
	if err != nil {
		writeWorkspaceError(w, "contacts", err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) handleDeleteContact(w http.ResponseWriter, r *http.Request) {
	email, ok := s.authorizedEmail(w, r)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "id query parameter is required")
		return
	}
	if s.syncer == nil {
		writeError(w, http.StatusServiceUnavailable, "contacts sync unavailable")
		return
	}
	if err := s.syncer.DeleteContact(r.Context(), email, id); err != nil {
		writeWorkspaceError(w, "contacts", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleSyncContacts(w http.ResponseWriter, r *http.Request) {
	if s.syncer == nil {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	emails, ok := s.workspaceEmailsForRequest(r)
	if !ok {
		writeError(w, http.StatusForbidden, "not signed in to requested account")
		return
	}
	errs := make([]error, len(emails))
	var wg sync.WaitGroup
	for i, e := range emails {
		wg.Go(func() { errs[i] = s.syncer.SyncContacts(r.Context(), e) })
	}
	wg.Wait()

	var firstErr error
	failures := 0
	for _, err := range errs {
		if err != nil {
			failures++
			if firstErr == nil || zohosvc.IsScopeError(err) {
				firstErr = err
			}
		}
	}
	if len(emails) > 0 && (len(emails) == 1 && failures == 1 || failures == len(emails)) {
		writeWorkspaceError(w, "contacts", firstErr)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func parseTimeRange(r *http.Request) (from, to time.Time) {
	now := time.Now().UTC()
	from = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	to = from.AddDate(0, 0, 60)
	if raw := strings.TrimSpace(r.URL.Query().Get("from")); raw != "" {
		if t, err := time.Parse(time.RFC3339, raw); err == nil {
			from = t.UTC()
		}
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("to")); raw != "" {
		if t, err := time.Parse(time.RFC3339, raw); err == nil {
			to = t.UTC()
		}
	}
	return from, to
}
