package syncer

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"html"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/thekiharani/Mailfold/internal/gsvc"
	"github.com/thekiharani/Mailfold/internal/store"
)

// ListThreads returns grouped Gmail conversations for a folder (from Postgres)
// or search query (hydrated from Postgres with batch fetch only for misses).
func (s *Syncer) ListThreads(ctx context.Context, email, labelID, pageToken, query string, limit int, unreadOnly bool) (*gsvc.ThreadPage, error) {
	if limit <= 0 {
		limit = 30
	}

	acct := s.accountInfo(ctx, email)

	// Search queries and tail/live hops fetch IDs from upstream, then group with cached siblings.
	if query != "" {
		if s.isZoho(acct) {
			page, err := s.searchThreadsZoho(ctx, acct, query, limit)
			if err != nil || !unreadOnly {
				return page, err
			}
			filtered := make([]gsvc.ThreadSummary, 0, len(page.Threads))
			for _, t := range page.Threads {
				if t.HasUnread {
					filtered = append(filtered, t)
				}
			}
			page.Threads = filtered
			page.ResultSizeEstimate = int64(len(filtered))
			return page, nil
		}
		if unreadOnly && !strings.Contains(strings.ToLower(query), "is:unread") {
			query = "is:unread " + query
		}
		return s.liveThreadPage(ctx, email, labelID, pageToken, query, limit, 0, unreadOnly)
	}
	if s.isZoho(acct) {
		st, err := s.store.GetSyncState(ctx, email)
		if err != nil {
			return nil, err
		}
		if st.HistoryID == 0 {
			if err := s.bootstrapZoho(ctx, acct); err != nil {
				return nil, err
			}
		}
	}
	if rawOffset, ok := strings.CutPrefix(pageToken, "zoho:"); ok && s.isZoho(acct) {
		offset, err := strconv.Atoi(rawOffset)
		if err != nil || offset < 1 {
			offset = 1
		}
		return s.liveZohoThreadPage(ctx, acct, labelID, offset, limit, unreadOnly)
	}
	if tok, ok := strings.CutPrefix(pageToken, "live:"); ok {
		return s.liveThreadPage(ctx, email, labelID, tok, "", limit, 0, unreadOnly)
	}
	if raw, ok := strings.CutPrefix(pageToken, "tailc:"); ok {
		if beforeSec, tok, ok := strings.Cut(raw, ":"); ok && beforeSec != "" && tok != "" {
			return s.liveThreadPage(ctx, email, labelID, tok, "before:"+beforeSec, limit, 0, unreadOnly)
		}
		return &gsvc.ThreadPage{Threads: []gsvc.ThreadSummary{}}, nil
	}
	if rawBefore, ok := strings.CutPrefix(pageToken, "tail:"); ok {
		beforeMs, err := strconv.ParseInt(rawBefore, 10, 64)
		if err == nil && beforeMs > 0 {
			beforeSec := beforeMs/1000 + 1
			return s.liveThreadPage(ctx, email, labelID, "", fmt.Sprintf("before:%d", beforeSec), limit, beforeMs, unreadOnly)
		}
	}

	st, err := s.store.GetSyncState(ctx, email)
	if err != nil {
		return nil, err
	}
	if st.HistoryID == 0 {
		page, err := s.liveThreadPage(ctx, email, labelID, "", "", limit, 0, unreadOnly)
		if err != nil {
			return nil, err
		}
		s.TriggerSync(email)
		return page, nil
	}

	threadIDs, nextCursor, err := s.store.QueryThreadIDs(ctx, email, labelID, pageToken, limit, unreadOnly)
	if err != nil {
		return nil, err
	}
	if !st.InitialComplete && len(threadIDs) == 0 && pageToken == "" {
		page, err := s.liveThreadPage(ctx, email, labelID, "", "", limit, 0, unreadOnly)
		if err != nil {
			return nil, err
		}
		s.TriggerSync(email)
		return page, nil
	}
	if len(threadIDs) == 0 && pageToken == "" {
		if s.isZoho(acct) {
			if err := s.hydrateZohoFolder(ctx, acct, labelID, limit); err == nil {
				threadIDs, nextCursor, _ = s.store.QueryThreadIDs(ctx, email, labelID, pageToken, limit, unreadOnly)
			}
		} else if unreadOnly {
			if _, unread, ok := s.labelCounts(ctx, email, labelID); !ok || unread > 0 {
				return s.liveThreadPage(ctx, email, labelID, "", "", limit, 0, true)
			}
		} else {
			cached, err := s.store.CountCachedMessages(ctx, email, labelID)
			if err == nil && cached == 0 {
				if labelTotal, ok := s.labelTotal(ctx, email, labelID); !ok || labelTotal > 0 {
					return s.liveThreadPage(ctx, email, labelID, "", "", limit, 0, false)
				}
			}
		}
	}

	byThread, err := s.store.GetThreadHeaders(ctx, email, threadIDs)
	if err != nil {
		return nil, err
	}

	includeSpamTrash := labelID == "TRASH" || labelID == "SPAM"
	summaries := make([]gsvc.ThreadSummary, 0, len(threadIDs))
	oldestMs := int64(0)
	for _, tid := range threadIDs {
		msgs := byThread[tid]
		if len(msgs) == 0 {
			continue
		}
		ts := buildThreadSummary(tid, msgs, includeSpamTrash)
		if oldestMs == 0 || (ts.InternalDate > 0 && ts.InternalDate < oldestMs) {
			oldestMs = ts.InternalDate
		}
		summaries = append(summaries, ts)
	}

	var est int64
	if labelID == "" {
		est = s.allMailEstimate(ctx, email, acct, unreadOnly)
	} else if total, unread, ok := s.labelCounts(ctx, email, labelID); ok {
		if unreadOnly {
			est = unread
		} else {
			est = total
		}
	} else if cached, err := s.store.CountCachedMessages(ctx, email, labelID); err == nil {
		est = cached
	}

	next := nextCursor
	if next == "" && s.isZoho(acct) && labelID != "" && labelID != "STARRED" && len(summaries) > 0 {
		if fmap, err := s.store.GetFolderMap(ctx, acct.Email); err == nil && fmap[labelID] != "" {
			if cached, err := s.store.CountCachedMessages(ctx, email, labelID); err == nil && cached >= int64(limit) {
				next = fmt.Sprintf("zoho:%d", cached+1)
			}
		}
	} else if next == "" && !s.isZoho(acct) && len(summaries) > 0 && oldestMs > 0 {
		if labelID != "" {
			if total, unread, ok := s.labelCounts(ctx, email, labelID); ok {
				if unreadOnly {
					if unread > 0 {
						next = fmt.Sprintf("tail:%d", oldestMs)
					}
				} else if cached, err := s.store.CountCachedMessages(ctx, email, labelID); err == nil && total > cached {
					next = fmt.Sprintf("tail:%d", oldestMs)
				}
			}
		} else {
			next = fmt.Sprintf("tail:%d", oldestMs)
		}
	}

	return &gsvc.ThreadPage{
		NextPageToken:      next,
		ResultSizeEstimate: est,
		Threads:            summaries,
	}, nil
}

func (s *Syncer) liveZohoThreadPage(ctx context.Context, acct store.AccountInfo, labelID string, offset, limit int, unreadOnly bool) (*gsvc.ThreadPage, error) {
	fmap, err := s.store.GetFolderMap(ctx, acct.Email)
	if err != nil || fmap[labelID] == "" {
		return &gsvc.ThreadPage{Threads: []gsvc.ThreadSummary{}}, nil
	}
	msgs, err := s.zoho.ListFolderMessages(ctx, acct.Email, acct.AccountKey, fmap[labelID], labelID, offset, limit)
	if err != nil {
		return nil, err
	}
	if len(msgs) > 0 {
		_ = s.store.UpsertMessages(ctx, acct.Email, toStoreMessages(msgs))
	}
	seen := make(map[string]struct{}, len(msgs))
	threadIDs := make([]string, 0, len(msgs))
	for _, m := range msgs {
		if _, ok := seen[m.ThreadID]; !ok {
			seen[m.ThreadID] = struct{}{}
			threadIDs = append(threadIDs, m.ThreadID)
		}
	}
	byThread, err := s.store.GetThreadHeaders(ctx, acct.Email, threadIDs)
	if err != nil {
		return nil, err
	}
	includeSpamTrash := labelID == "TRASH" || labelID == "SPAM"
	summaries := make([]gsvc.ThreadSummary, 0, len(threadIDs))
	for _, tid := range threadIDs {
		if rows := byThread[tid]; len(rows) > 0 {
			summary := buildThreadSummary(tid, rows, includeSpamTrash)
			if unreadOnly && !summary.HasUnread {
				continue
			}
			summaries = append(summaries, summary)
		}
	}
	next := ""
	if len(msgs) >= limit {
		next = fmt.Sprintf("zoho:%d", offset+len(msgs))
	}
	return &gsvc.ThreadPage{
		NextPageToken:      next,
		ResultSizeEstimate: int64(offset - 1 + len(msgs)),
		Threads:            summaries,
	}, nil
}

func (s *Syncer) liveThreadPage(ctx context.Context, email, labelID, pageToken, query string, limit int, excludeAtOrAfterMs int64, unreadOnly bool) (*gsvc.ThreadPage, error) {
	page, err := s.liveHydratePage(ctx, email, labelID, pageToken, query, limit, excludeAtOrAfterMs, unreadOnly)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]struct{}, len(page.Messages))
	threadIDs := make([]string, 0, len(page.Messages))
	for _, m := range page.Messages {
		if _, ok := seen[m.ThreadID]; !ok {
			seen[m.ThreadID] = struct{}{}
			threadIDs = append(threadIDs, m.ThreadID)
		}
	}
	byThread, err := s.store.GetThreadHeaders(ctx, email, threadIDs)
	if err != nil {
		return nil, err
	}

	includeSpamTrash := labelID == "TRASH" || labelID == "SPAM" || strings.Contains(query, "in:trash") || strings.Contains(query, "in:spam")
	summaries := make([]gsvc.ThreadSummary, 0, len(threadIDs))
	for _, tid := range threadIDs {
		msgs := byThread[tid]
		if len(msgs) == 0 {
			continue
		}
		summaries = append(summaries, buildThreadSummary(tid, msgs, includeSpamTrash))
	}
	return &gsvc.ThreadPage{
		NextPageToken:      page.NextPageToken,
		ResultSizeEstimate: page.ResultSizeEstimate,
		Threads:            summaries,
	}, nil
}

func buildThreadSummary(threadID string, msgs []store.MailMessage, includeSpamTrash bool) gsvc.ThreadSummary {
	relevant := make([]store.MailMessage, 0, len(msgs))
	for _, m := range msgs {
		if !includeSpamTrash && (slices.Contains(m.LabelIDs, "TRASH") || slices.Contains(m.LabelIDs, "SPAM")) {
			continue
		}
		relevant = append(relevant, m)
	}
	if len(relevant) == 0 {
		relevant = msgs
	}

	msgIDs := make([]string, len(relevant))
	var participants []string
	var labels []string
	hasUnread := false
	hasStarred := false
	subject := ""
	baseSubject := ""

	for i, m := range relevant {
		msgIDs[i] = m.ID
		if m.From != "" && !slices.Contains(participants, m.From) {
			participants = append(participants, m.From)
		}
		for _, lid := range m.LabelIDs {
			if !slices.Contains(labels, lid) {
				labels = append(labels, lid)
			}
			if lid == "UNREAD" {
				hasUnread = true
			}
			if lid == "STARRED" {
				hasStarred = true
			}
		}
		s := strings.TrimSpace(m.Subject)
		if s != "" {
			if subject == "" {
				subject = s
			}
			if baseSubject == "" && !strings.HasPrefix(strings.ToLower(s), "re:") {
				baseSubject = s
			}
		}
	}
	if baseSubject != "" {
		subject = baseSubject
	}
	if labels == nil {
		labels = []string{}
	}
	if participants == nil {
		participants = []string{}
	}

	latest := relevant[len(relevant)-1]
	return gsvc.ThreadSummary{
		ID:           threadID,
		LatestMsgID:  latest.ID,
		MessageIDs:   msgIDs,
		MessageCount: len(relevant),
		Participants: participants,
		To:           latest.To,
		Subject:      subject,
		Snippet:      html.UnescapeString(latest.Snippet),
		InternalDate: latest.InternalDate,
		LabelIDs:     labels,
		HasUnread:    hasUnread,
		HasStarred:   hasStarred,
	}
}

// GetThread serves a full conversation thread from Postgres when synced and all bodies
// are cached; otherwise fetches via Gmail Threads.Get in a single HTTP/2 call.
func (s *Syncer) GetThread(ctx context.Context, email, threadID string) (*gsvc.ThreadDetail, error) {
	synced, err := s.store.IsThreadSynced(ctx, email, threadID)
	if err == nil && synced {
		rows, err := s.store.GetThreadMessages(ctx, email, threadID)
		if err == nil && len(rows) > 0 {
			msgs := make([]gsvc.FullMessage, 0, len(rows))
			allHaveBodies := true
			labelSet := make(map[string]struct{})
			var labels []string
			subject := ""
			for _, row := range rows {
				if row.BodyJSON == "" {
					allHaveBodies = false
					break
				}
				var fm gsvc.FullMessage
				if err := json.Unmarshal([]byte(row.BodyJSON), &fm); err != nil {
					allHaveBodies = false
					break
				}
				// Overlay latest label_ids so read/star/archive updates reflect immediately.
				fm.LabelIDs = row.LabelIDs
				fm.Snippet = html.UnescapeString(fm.Snippet)
				if subject == "" && strings.TrimSpace(fm.Subject) != "" {
					subject = fm.Subject
				}
				for _, lid := range fm.LabelIDs {
					if _, seen := labelSet[lid]; !seen {
						labelSet[lid] = struct{}{}
						labels = append(labels, lid)
					}
				}
				msgs = append(msgs, fm)
			}
			if allHaveBodies {
				if labels == nil {
					labels = []string{}
				}
				return &gsvc.ThreadDetail{
					ID:       threadID,
					Subject:  subject,
					LabelIDs: labels,
					Messages: msgs,
				}, nil
			}
		}
	}

	acct := s.accountInfo(ctx, email)
	if s.isZoho(acct) {
		return s.getThreadZoho(ctx, acct, threadID)
	}
	ts, err := s.tokens.Source(ctx, email)
	if err != nil {
		return nil, err
	}
	detail, err := gsvc.GetThread(ctx, ts, threadID)
	if err != nil {
		return nil, err
	}
	s.cacheThreadDetail(ctx, email, detail)
	return detail, nil
}

func (s *Syncer) cacheThreadDetail(ctx context.Context, email string, detail *gsvc.ThreadDetail) {
	rows := make([]store.MailMessage, 0, len(detail.Messages))
	for _, fm := range detail.Messages {
		row := toStoreMessage(fm.Message)
		if raw, err := json.Marshal(fm); err == nil {
			row.BodyJSON = string(raw)
		}
		rows = append(rows, row)
	}
	if err := s.store.UpsertMessages(ctx, email, rows); err != nil {
		slog.Warn("failed to cache thread messages", "email", email, "thread", detail.ID, "err", err)
		return
	}
	if err := s.store.MarkThreadSynced(ctx, email, detail.ID, time.Now().Unix()); err != nil {
		slog.Warn("failed to mark thread synced", "email", email, "thread", detail.ID, "err", err)
	}
}

// ModifyThread writes through to Gmail or Zoho Mail, updates all cached messages in the thread, and broadcasts SSE events.
func (s *Syncer) ModifyThread(ctx context.Context, email, threadID string, add, remove []string) error {
	acct := s.accountInfo(ctx, email)
	if s.isZoho(acct) {
		rows, err := s.store.GetThreadMessages(ctx, email, threadID)
		if err != nil {
			return err
		}
		ids := make([]string, len(rows))
		for i, r := range rows {
			ids[i] = r.ID
		}
		fmap, _ := s.store.GetFolderMap(ctx, email)
		if err := s.zoho.ModifyMessages(ctx, acct.Email, acct.AccountKey, ids, add, remove, fmap); err != nil {
			return err
		}
	} else {
		ts, err := s.tokens.Source(ctx, email)
		if err != nil {
			return err
		}
		if err := gsvc.ModifyThread(ctx, ts, threadID, add, remove); err != nil {
			return err
		}
	}
	if err := s.store.ApplyThreadLabelDelta(ctx, email, threadID, add, remove); err != nil {
		slog.Warn("failed to apply local thread label delta", "email", email, "thread", threadID, "err", err)
	}
	s.hub.Publish(Event{Type: "messages_changed", Account: email})
	s.hub.Publish(Event{Type: "labels_changed", Account: email})
	return nil
}

// TrashThread writes through to Gmail or Zoho Mail, updates all cached messages in the thread, and broadcasts SSE events.
func (s *Syncer) TrashThread(ctx context.Context, email, threadID string, restore bool) error {
	acct := s.accountInfo(ctx, email)
	if s.isZoho(acct) {
		rows, err := s.store.GetThreadMessages(ctx, email, threadID)
		if err != nil {
			return err
		}
		ids := make([]string, len(rows))
		for i, r := range rows {
			ids[i] = r.ID
		}
		fmap, _ := s.store.GetFolderMap(ctx, email)
		add, rem := []string{"TRASH"}, []string{"INBOX"}
		if restore {
			add, rem = []string{"INBOX"}, []string{"TRASH"}
		}
		if err := s.zoho.ModifyMessages(ctx, acct.Email, acct.AccountKey, ids, add, rem, fmap); err != nil {
			return err
		}
	} else {
		ts, err := s.tokens.Source(ctx, email)
		if err != nil {
			return err
		}
		if err := gsvc.TrashThread(ctx, ts, threadID, restore); err != nil {
			return err
		}
	}
	var err error
	if restore {
		err = s.store.ApplyThreadLabelDelta(ctx, email, threadID, []string{"INBOX"}, []string{"TRASH"})
	} else {
		err = s.store.ApplyThreadLabelDelta(ctx, email, threadID, []string{"TRASH"}, []string{"INBOX"})
	}
	if err != nil {
		slog.Warn("failed to apply local thread trash delta", "email", email, "thread", threadID, "err", err)
	}
	s.hub.Publish(Event{Type: "messages_changed", Account: email})
	s.hub.Publish(Event{Type: "labels_changed", Account: email})
	return nil
}
