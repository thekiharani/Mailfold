package syncer

import (
	"context"
	"sync"

	"golang.org/x/oauth2"

	"github.com/thekiharani/Mailfold/internal/gsvc"
	"github.com/thekiharani/Mailfold/internal/store"
)

// A large cache can take several background sync intervals to check. Keep the
// original history boundary across pages so subsequent deltas cover the whole scan.
type recoveryProgress struct {
	expiredID uint64
	historyID uint64
	after     string
}

func (s *Syncer) reconcileCachedMessages(ctx context.Context, previous store.SyncState, historyID uint64, fetch func([]string) ([]gsvc.Message, error)) (uint64, error) {
	const pageSize = 150
	email := previous.Email
	s.mu.Lock()
	progress := s.recovery[email]
	s.mu.Unlock()
	if progress.expiredID != previous.HistoryID || progress.after == "" {
		progress = recoveryProgress{expiredID: previous.HistoryID, historyID: historyID}
		if err := s.store.InvalidateThreads(ctx, email); err != nil {
			return 0, err
		}
	}

	for {
		ids, err := s.store.CachedMessageIDs(ctx, email, progress.after, pageSize)
		if err != nil {
			return 0, err
		}
		if len(ids) == 0 {
			return progress.historyID, nil
		}
		messages, err := fetch(ids)
		if err != nil {
			return 0, err
		}
		// BatchGetMessages omits only confirmed 404s. Upserts preserve cached bodies.
		found := make(map[string]bool, len(messages))
		for _, msg := range messages {
			found[msg.ID] = true
		}
		var deleted []string
		for _, id := range ids {
			if !found[id] {
				deleted = append(deleted, id)
			}
		}
		if err := s.store.UpsertMessages(ctx, email, toStoreMessages(messages)); err != nil {
			return 0, err
		}
		if err := s.store.DeleteMessages(ctx, email, deleted); err != nil {
			return 0, err
		}
		progress.after = ids[len(ids)-1]
		s.mu.Lock()
		s.recovery[email] = progress
		s.mu.Unlock()
	}
}

// syncFolder ensures up to maxTotal newest message IDs in labelID are cached locally,
// skipping IDs already present in Postgres.
func (s *Syncer) syncFolder(ctx context.Context, email string, ts oauth2.TokenSource, labelID string, maxTotal int) error {
	pageToken := ""
	fetched := 0
	for fetched < maxTotal {
		batchSize := int64(min(50, maxTotal-fetched))
		ids, next, _, err := gsvc.ListMessageIDs(ctx, ts, batchSize, pageToken, "", []string{labelID})
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			break
		}
		if _, err := s.hydrateIDs(ctx, email, ts, ids); err != nil {
			return err
		}
		fetched += len(ids)
		if next == "" {
			break
		}
		pageToken = next
	}
	return nil
}

// hydrateIDs returns messages in the exact order of ids, loading cached rows from
// Postgres and batch-fetching only missing IDs from Gmail.
func (s *Syncer) hydrateIDs(ctx context.Context, email string, ts oauth2.TokenSource, ids []string) ([]gsvc.Message, error) {
	if len(ids) == 0 {
		return []gsvc.Message{}, nil
	}
	cached, err := s.store.GetMessagesByIDs(ctx, email, ids)
	if err != nil {
		return nil, err
	}

	var missing []string
	for _, id := range ids {
		if _, ok := cached[id]; !ok {
			missing = append(missing, id)
		}
	}

	if len(missing) > 0 {
		fetched, err := gsvc.BatchGetMessages(ctx, ts, missing)
		if err != nil {
			return nil, err
		}
		rows := toStoreMessages(fetched)
		if err := s.store.UpsertMessages(ctx, email, rows); err != nil {
			return nil, err
		}
		for _, r := range rows {
			cached[r.ID] = r
		}
	}

	out := make([]gsvc.Message, 0, len(ids))
	for _, id := range ids {
		if m, ok := cached[id]; ok {
			out = append(out, fromStoreMessage(m))
		}
	}
	return out, nil
}

// prewarmInboxBodies fetches and caches full conversation threads for the newest Inbox
// emails so opening recent conversations is instant.
func (s *Syncer) prewarmInboxBodies(ctx context.Context, email string, ts oauth2.TokenSource) {
	threadIDs, _, err := s.store.QueryThreadIDs(ctx, email, "INBOX", "", prewarmCount, false)
	if err != nil || len(threadIDs) == 0 {
		return
	}

	sem := make(chan struct{}, prewarmConcurrency)
	var wg sync.WaitGroup
	for _, tid := range threadIDs {
		if synced, err := s.store.IsThreadSynced(ctx, email, tid); err == nil && synced {
			continue
		}
		threadID := tid
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}
			detail, err := gsvc.GetThread(ctx, ts, threadID)
			if err != nil {
				return
			}
			s.cacheThreadDetail(ctx, email, detail)
		})
	}
	wg.Wait()
}
