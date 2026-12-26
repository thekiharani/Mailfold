package server

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/thekiharani/Mailfold/internal/gsvc"
	"github.com/thekiharani/Mailfold/internal/store"
	"github.com/thekiharani/Mailfold/internal/syncer"
)

const allAccountsKey = "__all__"

func (s *Server) principalAccounts(ctx context.Context, p principal) ([]store.AccountInfo, error) {
	all, err := s.store.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]store.AccountInfo, 0, len(all))
	for _, a := range all {
		if p.allows(a.Email) {
			out = append(out, a)
		}
	}
	return out, nil
}

const (
	maxJSONBody             = 20 << 20 // 20 MiB (fits ~10 MiB raw attachments base64-encoded)
	maxTotalAttachmentBytes = 10 << 20 // 10 MiB raw
)

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	if err := json.UnmarshalRead(r.Body, v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}

type accountDTO struct {
	Email    string `json:"email"`
	Provider string `json:"provider"`
}

func (s *Server) handleAccounts(w http.ResponseWriter, r *http.Request) {
	all, err := s.store.ListAccounts(r.Context())
	if err != nil {
		upstreamError(w, "store", err)
		return
	}
	p := principalFrom(r.Context())
	emails := make([]string, 0, len(all))
	items := make([]accountDTO, 0, len(all))
	for _, a := range all {
		if p.allows(a.Email) {
			emails = append(emails, a.Email)
			items = append(items, accountDTO{Email: a.Email, Provider: a.Provider})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"accounts": emails, "items": items})
}

func (s *Server) handleProfile(w http.ResponseWriter, r *http.Request) {
	if s.syncer != nil {
		email, ok := s.authorizedEmail(w, r)
		if !ok {
			return
		}
		p, err := s.syncer.GetProfile(r.Context(), email)
		if err != nil {
			handleSyncerError(w, email, "profile", err)
			return
		}
		writeJSON(w, http.StatusOK, p)
		return
	}
	_, ts, ok := s.tokenSource(w, r)
	if !ok {
		return
	}
	p, err := gsvc.GetProfile(r.Context(), ts)
	if err != nil {
		upstreamError(w, "gmail", err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleLabels(w http.ResponseWriter, r *http.Request) {
	if s.syncer != nil {
		if r.URL.Query().Get("email") == allAccountsKey {
			accs, err := s.principalAccounts(r.Context(), principalFrom(r.Context()))
			if err != nil {
				upstreamError(w, "store", err)
				return
			}
			agg := make(map[string]gsvc.Label)
			for _, a := range accs {
				labels, err := s.syncer.ListLabels(r.Context(), a.Email)
				if err != nil {
					continue
				}
				for _, l := range labels {
					if l.Type != "system" {
						continue
					}
					cur := agg[l.ID]
					cur.ID = l.ID
					cur.Name = l.Name
					cur.Type = "system"
					cur.MessagesTotal += l.MessagesTotal
					cur.MessagesUnread += l.MessagesUnread
					cur.ThreadsUnread += l.ThreadsUnread
					agg[l.ID] = cur
				}
			}
			out := make([]gsvc.Label, 0, len(agg))
			for _, l := range agg {
				out = append(out, l)
			}
			sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
			writeJSON(w, http.StatusOK, map[string]any{"labels": out})
			return
		}
		email, ok := s.authorizedEmail(w, r)
		if !ok {
			return
		}
		labels, err := s.syncer.ListLabels(r.Context(), email)
		if err != nil {
			handleSyncerError(w, email, "gmail", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"labels": labels})
		return
	}
	_, ts, ok := s.tokenSource(w, r)
	if !ok {
		return
	}
	labels, err := gsvc.ListLabels(r.Context(), ts)
	if err != nil {
		upstreamError(w, "gmail", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"labels": labels})
}

func (s *Server) handleGetMessage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.syncer != nil {
		email, ok := s.authorizedEmail(w, r)
		if !ok {
			return
		}
		msg, err := s.syncer.GetMessage(r.Context(), email, id)
		if err != nil {
			handleSyncerError(w, email, "gmail", err)
			return
		}
		writeJSON(w, http.StatusOK, msg)
		return
	}
	_, ts, ok := s.tokenSource(w, r)
	if !ok {
		return
	}
	msg, err := gsvc.GetMessage(r.Context(), ts, id)
	if err != nil {
		upstreamError(w, "gmail", err)
		return
	}
	writeJSON(w, http.StatusOK, msg)
}

type modifyRequest struct {
	IDs    []string `json:"ids"`
	Add    []string `json:"add_label_ids"`
	Remove []string `json:"remove_label_ids"`
}

func (s *Server) handleModify(w http.ResponseWriter, r *http.Request) {
	var req modifyRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.IDs) == 0 || len(req.IDs) > 1000 {
		writeError(w, http.StatusBadRequest, "ids must contain 1-1000 message ids")
		return
	}
	if s.syncer != nil {
		email, ok := s.authorizedEmail(w, r)
		if !ok {
			return
		}
		if err := s.syncer.ModifyMessages(r.Context(), email, req.IDs, req.Add, req.Remove); err != nil {
			handleSyncerError(w, email, "gmail", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	_, ts, ok := s.tokenSource(w, r)
	if !ok {
		return
	}
	if err := gsvc.ModifyMessages(r.Context(), ts, req.IDs, req.Add, req.Remove); err != nil {
		upstreamError(w, "gmail", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleTrash(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	restore := r.URL.Query().Get("restore") == "true"
	if s.syncer != nil {
		email, ok := s.authorizedEmail(w, r)
		if !ok {
			return
		}
		if err := s.syncer.TrashMessage(r.Context(), email, id, restore); err != nil {
			handleSyncerError(w, email, "gmail", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	_, ts, ok := s.tokenSource(w, r)
	if !ok {
		return
	}
	if err := gsvc.TrashMessage(r.Context(), ts, id, restore); err != nil {
		upstreamError(w, "gmail", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleSend(w http.ResponseWriter, r *http.Request) {
	var in gsvc.SendInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.To) == "" {
		writeError(w, http.StatusBadRequest, "to is required")
		return
	}
	var totalAttBytes int
	for _, a := range in.Attachments {
		decodedLen := base64.StdEncoding.DecodedLen(len(strings.TrimSpace(a.Data)))
		totalAttBytes += decodedLen
		if totalAttBytes > maxTotalAttachmentBytes {
			writeError(w, http.StatusBadRequest, "attachments exceed 10 MB limit")
			return
		}
	}
	if s.syncer != nil {
		email, ok := s.authorizedEmail(w, r)
		if !ok {
			return
		}
		in.From = email
		id, threadID, err := s.syncer.Send(r.Context(), email, in)
		if err != nil {
			handleSyncerError(w, email, "gmail", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "sent", "id": id, "thread_id": threadID})
		return
	}
	email, ts, ok := s.tokenSource(w, r)
	if !ok {
		return
	}
	in.From = email
	id, threadID, err := gsvc.Send(r.Context(), ts, in)
	if err != nil {
		upstreamError(w, "gmail", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "sent", "id": id, "thread_id": threadID})
}

func (s *Server) handleListThreads(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	labelID := ""
	if len(q["label"]) > 0 {
		labelID = q["label"][0]
	}
	limit := int(queryInt64(r, "limit", 30, 1, 500))
	unreadOnly := q.Get("unread") == "true"
	if q.Get("email") == allAccountsKey {
		if s.syncer == nil {
			writeError(w, http.StatusServiceUnavailable, "thread sync unavailable")
			return
		}
		accs, err := s.principalAccounts(r.Context(), principalFrom(r.Context()))
		if err != nil {
			upstreamError(w, "store", err)
			return
		}
		rawTok := q.Get("page_token")
		var beforeMs int64
		if raw, ok := strings.CutPrefix(rawTok, "u:"); ok {
			if ms, err := strconv.ParseInt(raw, 10, 64); err == nil && ms > 0 {
				beforeMs = ms
			}
		}
		perTok := ""
		if beforeMs > 0 && q.Get("q") == "" {
			perTok = fmt.Sprintf("%d:!", beforeMs)
		}
		perAcc := make([][]gsvc.ThreadSummary, len(accs))
		var estTotal int64
		anyMore := false
		var mu sync.Mutex
		var wg sync.WaitGroup
		for i, a := range accs {
			wg.Go(func() {
				page, err := s.syncer.ListThreads(r.Context(), a.Email, labelID, perTok, q.Get("q"), limit, unreadOnly)
				if err != nil {
					slog.Warn("unified inbox account fetch failed", "email", a.Email, "err", err)
					return
				}
				items := make([]gsvc.ThreadSummary, len(page.Threads))
				for j, t := range page.Threads {
					t.Account = a.Email
					t.Provider = a.Provider
					items[j] = t
				}
				perAcc[i] = items
				mu.Lock()
				estTotal += page.ResultSizeEstimate
				if page.NextPageToken != "" {
					anyMore = true
				}
				mu.Unlock()
			})
		}
		wg.Wait()
		merged := make([]gsvc.ThreadSummary, 0, limit)
		for _, list := range perAcc {
			merged = append(merged, list...)
		}
		sort.Slice(merged, func(i, j int) bool {
			return merged[i].InternalDate > merged[j].InternalDate
		})
		trimmed := len(merged) > limit
		if trimmed {
			merged = merged[:limit]
		}
		nextTok := ""
		if len(merged) > 0 && q.Get("q") == "" && (trimmed || anyMore) {
			oldest := merged[len(merged)-1].InternalDate
			if oldest > 0 && (beforeMs == 0 || oldest < beforeMs) {
				nextTok = fmt.Sprintf("u:%d", oldest)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"email":                allAccountsKey,
			"next_page_token":      nextTok,
			"result_size_estimate": estTotal,
			"threads":              merged,
		})
		return
	}

	email, ok := s.authorizedEmail(w, r)
	if !ok {
		return
	}
	if s.syncer == nil {
		writeError(w, http.StatusServiceUnavailable, "thread sync unavailable")
		return
	}
	page, err := s.syncer.ListThreads(r.Context(), email, labelID, q.Get("page_token"), q.Get("q"), limit, unreadOnly)
	if err != nil {
		handleSyncerError(w, email, "gmail", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"email":                email,
		"next_page_token":      page.NextPageToken,
		"result_size_estimate": page.ResultSizeEstimate,
		"threads":              page.Threads,
	})
}

func (s *Server) handleGetThread(w http.ResponseWriter, r *http.Request) {
	threadID := r.PathValue("id")
	if s.syncer != nil {
		email, ok := s.authorizedEmail(w, r)
		if !ok {
			return
		}
		detail, err := s.syncer.GetThread(r.Context(), email, threadID)
		if err != nil {
			handleSyncerError(w, email, "gmail", err)
			return
		}
		writeJSON(w, http.StatusOK, detail)
		return
	}
	_, ts, ok := s.tokenSource(w, r)
	if !ok {
		return
	}
	detail, err := gsvc.GetThread(r.Context(), ts, threadID)
	if err != nil {
		upstreamError(w, "gmail", err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

type modifyThreadRequest struct {
	Add    []string `json:"add_label_ids"`
	Remove []string `json:"remove_label_ids"`
}

func (s *Server) handleModifyThread(w http.ResponseWriter, r *http.Request) {
	threadID := r.PathValue("id")
	var req modifyThreadRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if s.syncer != nil {
		email, ok := s.authorizedEmail(w, r)
		if !ok {
			return
		}
		if err := s.syncer.ModifyThread(r.Context(), email, threadID, req.Add, req.Remove); err != nil {
			handleSyncerError(w, email, "gmail", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	_, ts, ok := s.tokenSource(w, r)
	if !ok {
		return
	}
	if err := gsvc.ModifyThread(r.Context(), ts, threadID, req.Add, req.Remove); err != nil {
		upstreamError(w, "gmail", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleTrashThread(w http.ResponseWriter, r *http.Request) {
	threadID := r.PathValue("id")
	restore := r.URL.Query().Get("restore") == "true"
	if s.syncer != nil {
		email, ok := s.authorizedEmail(w, r)
		if !ok {
			return
		}
		if err := s.syncer.TrashThread(r.Context(), email, threadID, restore); err != nil {
			handleSyncerError(w, email, "gmail", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	_, ts, ok := s.tokenSource(w, r)
	if !ok {
		return
	}
	if err := gsvc.TrashThread(r.Context(), ts, threadID, restore); err != nil {
		upstreamError(w, "gmail", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleSync(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("email") == allAccountsKey {
		if s.syncer == nil {
			writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
			return
		}
		accs, err := s.principalAccounts(r.Context(), principalFrom(r.Context()))
		if err != nil {
			upstreamError(w, "store", err)
			return
		}
		var wg sync.WaitGroup
		for _, a := range accs {
			wg.Go(func() {
				_ = s.syncer.SyncAccount(r.Context(), a.Email)
			})
		}
		wg.Wait()
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	email, ok := s.authorizedEmail(w, r)
	if !ok {
		return
	}
	if s.syncer == nil {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	if err := s.syncer.SyncAccount(r.Context(), email); err != nil {
		handleSyncerError(w, email, "sync", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	isAll := r.URL.Query().Get("email") == allAccountsKey
	var email string
	if !isAll {
		var ok bool
		email, ok = s.authorizedEmail(w, r)
		if !ok {
			return
		}
	}
	if s.syncer == nil {
		writeError(w, http.StatusServiceUnavailable, "live sync unavailable")
		return
	}

	var ch <-chan syncer.Event
	if isAll {
		accs, err := s.principalAccounts(r.Context(), principalFrom(r.Context()))
		if err != nil {
			upstreamError(w, "store", err)
			return
		}
		merged := make(chan syncer.Event, 32)
		unsubs := make([]func(), 0, len(accs))
		done := make(chan struct{})
		for _, a := range accs {
			sub, unsub := s.syncer.Subscribe(a.Email)
			unsubs = append(unsubs, unsub)
			go func(in <-chan syncer.Event) {
				for {
					select {
					case <-done:
						return
					case ev, open := <-in:
						if !open {
							return
						}
						select {
						case merged <- ev:
						default:
						}
					}
				}
			}(sub)
		}
		defer func() {
			close(done)
			for _, u := range unsubs {
				u()
			}
		}()
		ch = merged
	} else {
		var unsub func()
		ch, unsub = s.syncer.Subscribe(email)
		defer unsub()
	}

	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "private, no-store")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	if _, err := fmt.Fprint(w, ": connected\n\n"); err != nil {
		return
	}
	if err := rc.Flush(); err != nil {
		slog.Debug("sse initial flush failed", "err", err)
		return
	}

	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()

	valid := func() bool {
		if principalFrom(r.Context()).all {
			return true
		}
		_, ok := s.sessions.fromRequest(r)
		return ok
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-ch:
			if !open || !valid() {
				return
			}
			data, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, data); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		case <-heartbeat.C:
			if !valid() {
				return
			}
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		}
	}
}

func (s *Server) handleAttachment(w http.ResponseWriter, r *http.Request) {
	var (
		data []byte
		err  error
	)
	if s.syncer != nil {
		email, ok := s.authorizedEmail(w, r)
		if !ok {
			return
		}
		data, err = s.syncer.GetAttachment(r.Context(), email, r.PathValue("id"), r.PathValue("att"))
	} else {
		_, ts, ok := s.tokenSource(w, r)
		if !ok {
			return
		}
		data, err = gsvc.GetAttachment(r.Context(), ts, r.PathValue("id"), r.PathValue("att"))
	}
	if err != nil {
		upstreamError(w, "mail", err)
		return
	}
	name := r.URL.Query().Get("filename")
	if name == "" {
		name = "attachment"
	}
	contentType := "application/octet-stream"
	disposition := "attachment"
	if r.URL.Query().Get("inline") == "true" {
		sniffed := strings.SplitN(http.DetectContentType(data), ";", 2)[0]
		switch sniffed {
		case "image/png", "image/jpeg", "image/gif", "image/webp", "application/pdf":
			contentType = sniffed
			disposition = "inline"
		}
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", fmt.Sprint(len(data)))
	_, _ = w.Write(data)
}
