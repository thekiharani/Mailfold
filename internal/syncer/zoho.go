package syncer

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"html"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/thekiharani/Mailfold/internal/gsvc"
	"github.com/thekiharani/Mailfold/internal/store"
)

func (s *Syncer) accountInfo(ctx context.Context, email string) store.AccountInfo {
	info, err := s.store.GetAccount(ctx, email)
	if err != nil {
		return store.AccountInfo{Email: email, Provider: "gmail"}
	}
	return info
}

func (s *Syncer) isZoho(acct store.AccountInfo) bool {
	return acct.Provider == "zoho" && s.zoho != nil
}

func (s *Syncer) resolveZohoFolderID(ctx context.Context, email string, labels []string) string {
	fmap, err := s.store.GetFolderMap(ctx, email)
	if err != nil {
		return ""
	}
	for _, l := range labels {
		if fid := fmap[l]; fid != "" {
			return fid
		}
	}
	return fmap["INBOX"]
}

// HandleZohoWebhook triggers a background sync for the Zoho Mail account matching accountKey.
func (s *Syncer) HandleZohoWebhook(ctx context.Context, accountKey string) error {
	if accountKey == "" {
		return fmt.Errorf("missing account_key")
	}
	acct, err := s.store.FindAccountByKey(ctx, accountKey)
	if err != nil {
		return err
	}
	s.TriggerSync(acct.Email)
	return nil
}

func (s *Syncer) bootstrapZoho(ctx context.Context, acct store.AccountInfo) error {
	labels, folderMap, err := s.zoho.ListFolders(ctx, acct.Email, acct.AccountKey)
	if err != nil {
		return fmt.Errorf("zoho list folders: %w", err)
	}
	if err := s.store.ReplaceLabels(ctx, acct.Email, toStoreLabels(labels)); err != nil {
		return err
	}
	if err := s.store.ReplaceFolderMap(ctx, acct.Email, folderMap); err != nil {
		return err
	}
	s.hub.Publish(Event{Type: "labels_changed", Account: acct.Email, Syncing: true})

	// Fast path: sync Inbox page 1 immediately.
	if fid := folderMap["INBOX"]; fid != "" {
		msgs, err := s.zoho.ListFolderMessages(ctx, acct.Email, acct.AccountKey, fid, "INBOX", 1, 50)
		if err != nil {
			return fmt.Errorf("zoho bootstrap inbox: %w", err)
		}
		if err := s.store.UpsertMessages(ctx, acct.Email, toStoreMessages(msgs)); err != nil {
			return err
		}
		s.hub.Publish(Event{Type: "messages_changed", Account: acct.Email, Syncing: true})
	}

	targets := []struct {
		canonical string
		limit     int
	}{
		{"INBOX", 100},
		{"SENT", 100},
		{"DRAFT", 50},
		{"SPAM", 50},
		{"TRASH", 50},
	}
	for _, t := range targets {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		fid := folderMap[t.canonical]
		if fid == "" {
			continue
		}
		msgs, err := s.zoho.ListFolderMessages(ctx, acct.Email, acct.AccountKey, fid, t.canonical, 1, t.limit)
		if err != nil {
			slog.Warn("zoho folder backfill failed", "email", acct.Email, "folder", t.canonical, "err", err)
			continue
		}
		if err := s.store.UpsertMessages(ctx, acct.Email, toStoreMessages(msgs)); err != nil {
			slog.Warn("zoho upsert failed", "email", acct.Email, "folder", t.canonical, "err", err)
		}
	}

	s.prewarmZohoBodies(ctx, acct)
	if err := s.store.SaveSyncState(ctx, store.SyncState{
		Email:           acct.Email,
		HistoryID:       1, // non-zero sentinel indicating bootstrapped Zoho Mail account
		SyncedAt:        time.Now().Unix(),
		InitialComplete: true,
	}); err != nil {
		return err
	}
	s.hub.Publish(Event{Type: "messages_changed", Account: acct.Email})
	s.hub.Publish(Event{Type: "sync_complete", Account: acct.Email})
	return nil
}

func (s *Syncer) deltaSyncZoho(ctx context.Context, acct store.AccountInfo) error {
	labels, folderMap, err := s.zoho.ListFolders(ctx, acct.Email, acct.AccountKey)
	if err != nil {
		return err
	}
	if err := s.store.ReplaceLabels(ctx, acct.Email, toStoreLabels(labels)); err != nil {
		return err
	}
	if err := s.store.ReplaceFolderMap(ctx, acct.Email, folderMap); err != nil {
		return err
	}

	reconcileFolder := func(canon string, limit int) {
		fid := folderMap[canon]
		if fid == "" {
			return
		}
		msgs, err := s.zoho.ListFolderMessages(ctx, acct.Email, acct.AccountKey, fid, canon, 1, limit)
		if err != nil {
			return
		}
		if len(msgs) > 0 {
			_ = s.store.UpsertMessages(ctx, acct.Email, toStoreMessages(msgs))
		}
		keepIDs := make([]string, 0, len(msgs))
		minMs := int64(0)
		for _, m := range msgs {
			keepIDs = append(keepIDs, m.ID)
			if m.InternalDate > 0 && (minMs == 0 || m.InternalDate < minMs) {
				minMs = m.InternalDate
			}
		}
		if len(msgs) < limit {
			// Folder has fewer messages than limit: reconcile the entire folder.
			minMs = 0
		}
		if minMs > 0 || len(msgs) < limit {
			if err := s.store.ReconcileFolderLabels(ctx, acct.Email, canon, keepIDs, minMs); err != nil {
				slog.Warn("zoho reconcile folder failed", "email", acct.Email, "folder", canon, "err", err)
			}
		}
	}
	reconcileFolder("INBOX", 50)
	reconcileFolder("SENT", 20)

	if err := s.store.SaveSyncState(ctx, store.SyncState{
		Email:           acct.Email,
		HistoryID:       1,
		SyncedAt:        time.Now().Unix(),
		InitialComplete: true,
	}); err != nil {
		return err
	}
	s.hub.Publish(Event{Type: "messages_changed", Account: acct.Email})
	s.hub.Publish(Event{Type: "labels_changed", Account: acct.Email})
	return nil
}

func (s *Syncer) prewarmZohoBodies(ctx context.Context, acct store.AccountInfo) {
	msgs, _, err := s.store.QueryMessages(ctx, acct.Email, "INBOX", "", prewarmCount)
	if err != nil || len(msgs) == 0 {
		return
	}
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for _, m := range msgs {
		if _, ok, err := s.store.GetMessageBody(ctx, acct.Email, m.ID); err == nil && ok {
			continue
		}
		meta := fromStoreMessage(m)
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}
			fid := s.resolveZohoFolderID(ctx, acct.Email, meta.LabelIDs)
			full, err := s.zoho.GetMessage(ctx, acct.Email, acct.AccountKey, fid, meta.ID, &meta)
			if err != nil {
				return
			}
			if raw, err := json.Marshal(full); err == nil {
				row := toStoreMessage(full.Message)
				row.BodyJSON = string(raw)
				_ = s.store.SaveMessageBody(ctx, acct.Email, row)
			}
		})
	}
	wg.Wait()
}

func (s *Syncer) getThreadZoho(ctx context.Context, acct store.AccountInfo, threadID string) (*gsvc.ThreadDetail, error) {
	rows, err := s.store.GetThreadMessages(ctx, acct.Email, threadID)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		// Fall back to loading as a single message ID.
		fid := s.resolveZohoFolderID(ctx, acct.Email, nil)
		fm, err := s.zoho.GetMessage(ctx, acct.Email, acct.AccountKey, fid, threadID, nil)
		if err != nil {
			return nil, err
		}
		row := toStoreMessage(fm.Message)
		if raw, err := json.Marshal(fm); err == nil {
			row.BodyJSON = string(raw)
		}
		_ = s.store.SaveMessageBody(ctx, acct.Email, row)
		_ = s.store.MarkThreadSynced(ctx, acct.Email, threadID, time.Now().Unix())
		return &gsvc.ThreadDetail{
			ID:       fm.ThreadID,
			Subject:  fm.Subject,
			LabelIDs: fm.LabelIDs,
			Messages: []gsvc.FullMessage{*fm},
		}, nil
	}

	msgs := make([]gsvc.FullMessage, len(rows))
	var fetchIdx []int
	for i, r := range rows {
		if r.BodyJSON != "" {
			var fm gsvc.FullMessage
			if err := json.Unmarshal([]byte(r.BodyJSON), &fm); err == nil {
				fm.LabelIDs = r.LabelIDs
				fm.Snippet = html.UnescapeString(fm.Snippet)
				msgs[i] = fm
				continue
			}
		}
		fetchIdx = append(fetchIdx, i)
	}

	if len(fetchIdx) > 0 {
		sem := make(chan struct{}, 4)
		var wg sync.WaitGroup
		var errMu sync.Mutex
		var firstErr error
		for _, idx := range fetchIdx {
			i := idx
			meta := fromStoreMessage(rows[i])
			sem <- struct{}{}
			wg.Go(func() {
				defer func() { <-sem }()
				fid := s.resolveZohoFolderID(ctx, acct.Email, meta.LabelIDs)
				fm, err := s.zoho.GetMessage(ctx, acct.Email, acct.AccountKey, fid, meta.ID, &meta)
				if err != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					errMu.Unlock()
					return
				}
				msgs[i] = *fm
				if raw, err := json.Marshal(fm); err == nil {
					row := toStoreMessage(fm.Message)
					row.BodyJSON = string(raw)
					_ = s.store.SaveMessageBody(ctx, acct.Email, row)
				}
			})
		}
		wg.Wait()
		if firstErr != nil {
			return nil, firstErr
		}
		_ = s.store.MarkThreadSynced(ctx, acct.Email, threadID, time.Now().Unix())
	}

	labelSet := make(map[string]struct{})
	var labels []string
	subject := ""
	for _, fm := range msgs {
		if subject == "" && strings.TrimSpace(fm.Subject) != "" {
			subject = fm.Subject
		}
		for _, lid := range fm.LabelIDs {
			if _, seen := labelSet[lid]; !seen {
				labelSet[lid] = struct{}{}
				labels = append(labels, lid)
			}
		}
	}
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

func (s *Syncer) hydrateZohoFolder(ctx context.Context, acct store.AccountInfo, labelID string, limit int) error {
	if labelID == "" || labelID == "STARRED" {
		return nil
	}
	fmap, err := s.store.GetFolderMap(ctx, acct.Email)
	if err != nil || fmap[labelID] == "" {
		return nil
	}
	msgs, err := s.zoho.ListFolderMessages(ctx, acct.Email, acct.AccountKey, fmap[labelID], labelID, 1, limit)
	if err != nil {
		return err
	}
	if len(msgs) > 0 {
		return s.store.UpsertMessages(ctx, acct.Email, toStoreMessages(msgs))
	}
	return nil
}

func (s *Syncer) searchThreadsZoho(ctx context.Context, acct store.AccountInfo, query string, limit int) (*gsvc.ThreadPage, error) {
	fmap, _ := s.store.GetFolderMap(ctx, acct.Email)
	rev := make(map[string]string, len(fmap))
	for canon, fid := range fmap {
		rev[fid] = canon
	}
	msgs, err := s.zoho.SearchMessages(ctx, acct.Email, acct.AccountKey, query, 1, limit, rev)
	if err != nil {
		return nil, err
	}
	if len(msgs) > 0 {
		_ = s.store.UpsertMessages(ctx, acct.Email, toStoreMessages(msgs))
	}
	seen := make(map[string]struct{}, len(msgs))
	var threadIDs []string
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
	summaries := make([]gsvc.ThreadSummary, 0, len(threadIDs))
	for _, tid := range threadIDs {
		if rows := byThread[tid]; len(rows) > 0 {
			summaries = append(summaries, buildThreadSummary(tid, rows, false))
		}
	}
	return &gsvc.ThreadPage{
		ResultSizeEstimate: int64(len(summaries)),
		Threads:            summaries,
	}, nil
}

// GetAttachment downloads an attachment from either Gmail or Zoho Mail.
func (s *Syncer) GetAttachment(ctx context.Context, email, msgID, attID string) ([]byte, error) {
	acct := s.accountInfo(ctx, email)
	if s.isZoho(acct) {
		var labels []string
		if byID, err := s.store.GetMessagesByIDs(ctx, email, []string{msgID}); err == nil {
			if row, exists := byID[msgID]; exists {
				labels = row.LabelIDs
			}
		}
		fid := s.resolveZohoFolderID(ctx, acct.Email, labels)
		return s.zoho.GetAttachment(ctx, acct.Email, acct.AccountKey, fid, msgID, attID)
	}
	ts, err := s.tokens.Source(ctx, email)
	if err != nil {
		return nil, err
	}
	return gsvc.GetAttachment(ctx, ts, msgID, attID)
}
