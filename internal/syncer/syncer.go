package syncer

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"github.com/thekiharani/Mailfold/internal/gsvc"
	"github.com/thekiharani/Mailfold/internal/store"
	"github.com/thekiharani/Mailfold/internal/zohosvc"
)

const (
	activeSyncInterval = 15 * time.Second
	idleSyncInterval   = 2 * time.Minute
	pollTickInterval   = 15 * time.Second
	prewarmCount       = 8
	prewarmConcurrency = 4
)

// Store is the persistence contract required by Syncer.
type Store interface {
	Emails(ctx context.Context) ([]string, error)
	GetSyncState(ctx context.Context, email string) (store.SyncState, error)
	SaveSyncState(ctx context.Context, st store.SyncState) error
	ReplaceLabels(ctx context.Context, email string, labels []store.MailLabel) error
	ListLabels(ctx context.Context, email string) ([]store.MailLabel, error)
	UpsertMessages(ctx context.Context, email string, msgs []store.MailMessage) error
	ApplyLabelDelta(ctx context.Context, email string, ids, add, remove []string) ([]string, error)
	DeleteMessages(ctx context.Context, email string, ids []string) error
	CachedMessageIDs(ctx context.Context, email, after string, limit int) ([]string, error)
	InvalidateThreads(ctx context.Context, email string) error
	QueryMessages(ctx context.Context, email, labelID, cursor string, limit int) ([]store.MailMessage, string, error)
	CountCachedMessages(ctx context.Context, email, labelID string) (int64, error)
	OldestCachedDate(ctx context.Context, email, labelID string) (int64, error)
	GetMessagesByIDs(ctx context.Context, email string, ids []string) (map[string]store.MailMessage, error)
	GetMessageBody(ctx context.Context, email, id string) (string, bool, error)
	SaveMessageBody(ctx context.Context, email string, msg store.MailMessage) error
	QueryThreadIDs(ctx context.Context, email, labelID, cursor string, limit int, unreadOnly bool) ([]string, string, error)
	GetThreadHeaders(ctx context.Context, email string, threadIDs []string) (map[string][]store.MailMessage, error)
	GetThreadMessages(ctx context.Context, email, threadID string) ([]store.MailMessage, error)
	IsThreadSynced(ctx context.Context, email, threadID string) (bool, error)
	MarkThreadSynced(ctx context.Context, email, threadID string, ts int64) error
	ApplyThreadLabelDelta(ctx context.Context, email, threadID string, add, remove []string) error
	GetAccount(ctx context.Context, email string) (store.AccountInfo, error)
	ListAccounts(ctx context.Context) ([]store.AccountInfo, error)
	FindAccountByKey(ctx context.Context, accountKey string) (store.AccountInfo, error)
	DeleteAccount(ctx context.Context, email string) error
	GetAccountMetadata(ctx context.Context, email string) (map[string]any, error)
	MergeAccountMetadata(ctx context.Context, email string, patch map[string]any) error
	CountLabelStats(ctx context.Context, email string) (map[string][2]int64, error)
	ReconcileFolderLabels(ctx context.Context, email, labelID string, keepIDs []string, sinceMs int64) error
	ReplaceFolderMap(ctx context.Context, email string, m map[string]string) error
	GetFolderMap(ctx context.Context, email string) (map[string]string, error)
	ReplaceCalendarEvents(ctx context.Context, email string, events []store.CalendarEvent) error
	UpsertCalendarEvent(ctx context.Context, email string, ev store.CalendarEvent) error
	DeleteCalendarEvent(ctx context.Context, email, providerEventID string) error
	ListCalendarEvents(ctx context.Context, emails []string, from, to time.Time, limit int) ([]store.CalendarEvent, error)
	CountCalendarEvents(ctx context.Context, email string) (int64, error)
	ReplaceContacts(ctx context.Context, email string, contacts []store.Contact) error
	UpsertContact(ctx context.Context, email string, c store.Contact) error
	DeleteContact(ctx context.Context, email, providerContactID string) error
	ListContacts(ctx context.Context, emails []string, query string, limit int) ([]store.Contact, error)
	CountContacts(ctx context.Context, email string) (int64, error)
}

// Syncer coordinates incremental Gmail/Zoho Mail sync, read-through caching, and SSE updates.
type Syncer struct {
	tokens *gsvc.Tokens
	zoho   *zohosvc.Client
	store  Store
	hub    *Hub

	mu         sync.Mutex
	acctMu     map[string]*sync.Mutex
	inFlight   map[string]bool
	lastSync   map[string]time.Time
	recovery   map[string]recoveryProgress
	wsInFlight map[string]bool
	lastWSSync map[string]time.Time
	baseCtx    context.Context
}

func New(tokens *gsvc.Tokens, zoho *zohosvc.Client, st Store) *Syncer {
	return &Syncer{
		tokens:   tokens,
		zoho:     zoho,
		store:    st,
		hub:      NewHub(),
		acctMu:   make(map[string]*sync.Mutex),
		inFlight: make(map[string]bool),
		lastSync: make(map[string]time.Time),
		recovery: make(map[string]recoveryProgress),
		baseCtx:  context.Background(),
	}
}

func (s *Syncer) accountLock(email string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.acctMu[email]
	if !ok {
		m = &sync.Mutex{}
		s.acctMu[email] = m
	}
	return m
}

func (s *Syncer) markSyncing(email string, syncing bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if syncing {
		if s.inFlight[email] {
			return false
		}
		s.inFlight[email] = true
		return true
	}
	delete(s.inFlight, email)
	s.lastSync[email] = time.Now()
	return true
}

func (s *Syncer) Subscribe(email string) (<-chan Event, func()) {
	return s.hub.Subscribe(email)
}

// Start runs background initial syncs and periodic incremental delta syncs until ctx is cancelled.
func (s *Syncer) Start(ctx context.Context) {
	s.mu.Lock()
	s.baseCtx = ctx
	s.mu.Unlock()

	if emails, err := s.store.Emails(ctx); err == nil {
		for _, e := range emails {
			s.TriggerSync(e)
			s.TriggerWorkspaceSync(e)
		}
	} else {
		slog.Warn("syncer failed to list accounts", "err", err)
	}

	go func() {
		ticker := time.NewTicker(pollTickInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.pollAccounts(ctx)
			}
		}
	}()
}

func (s *Syncer) pollAccounts(ctx context.Context) {
	emails, err := s.store.Emails(ctx)
	if err != nil {
		slog.Warn("syncer poll failed to list accounts", "err", err)
		return
	}
	now := time.Now()
	for _, email := range emails {
		acct := s.accountInfo(ctx, email)
		interval := idleSyncInterval
		if s.hub.HasSubscribers(email) {
			if s.isZoho(acct) {
				interval = 30 * time.Second // stay well under Zoho Mail's 30 req/min limit
			} else {
				interval = activeSyncInterval
			}
		}
		s.mu.Lock()
		last := s.lastSync[email]
		busy := s.inFlight[email]
		s.mu.Unlock()
		if !s.isZoho(acct) {
			s.TriggerWorkspaceSync(email)
		}
		if busy || now.Sub(last) < interval {
			continue
		}
		s.TriggerSync(email)
	}
}

// TriggerSync schedules a non-blocking background sync for email if one is not already running.
func (s *Syncer) TriggerSync(email string) {
	s.mu.Lock()
	ctx := s.baseCtx
	if s.inFlight[email] {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()

	go func() {
		if ctx.Err() != nil {
			return
		}
		syncCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		if err := s.SyncAccount(syncCtx, email); err != nil && ctx.Err() == nil {
			slog.Warn("background sync failed", "email", email, "err", err)
		}
	}()
}

// SyncAccount runs bootstrap (if never synced) or incremental delta sync for email.
func (s *Syncer) SyncAccount(ctx context.Context, email string) error {
	if !s.markSyncing(email, true) {
		return nil
	}
	defer s.markSyncing(email, false)

	lock := s.accountLock(email)
	lock.Lock()
	defer lock.Unlock()

	acct := s.accountInfo(ctx, email)
	st, err := s.store.GetSyncState(ctx, email)
	if err != nil {
		return err
	}
	if s.isZoho(acct) {
		if st.HistoryID == 0 || !st.InitialComplete {
			return s.bootstrapZoho(ctx, acct)
		}
		return s.deltaSyncZoho(ctx, acct)
	}
	if st.HistoryID == 0 || !st.InitialComplete {
		return s.bootstrap(ctx, st)
	}
	return s.deltaSync(ctx, st)
}

func (s *Syncer) bootstrap(ctx context.Context, previous store.SyncState) error {
	email := previous.Email
	ts, err := s.tokens.Source(ctx, email)
	if err != nil {
		return err
	}

	// Capture historyId BEFORE listing so any change during bootstrap is caught on next delta.
	profile, err := gsvc.GetProfile(ctx, ts)
	if err != nil {
		return fmt.Errorf("get profile: %w", err)
	}
	s.saveProfileTotals(ctx, email, profile)
	historyID := profile.HistoryID
	if previous.InitialComplete {
		// Keep the expired cursor until reconciliation succeeds so failures retry recovery.
		historyID, err = s.reconcileCachedMessages(ctx, previous, profile.HistoryID, func(ids []string) ([]gsvc.Message, error) {
			return gsvc.BatchGetMessages(ctx, ts, ids)
		})
		if err != nil {
			return fmt.Errorf("reconcile expired Gmail history: %w", err)
		}
	} else if previous.HistoryID != 0 {
		// Resume an interrupted backfill without skipping changes since its first page.
		historyID = previous.HistoryID
	}

	labels, err := gsvc.ListLabels(ctx, ts)
	if err != nil {
		return fmt.Errorf("list labels: %w", err)
	}
	if err := s.store.ReplaceLabels(ctx, email, toStoreLabels(labels)); err != nil {
		return err
	}
	s.hub.Publish(Event{Type: "labels_changed", Account: email, Syncing: true})

	// Fast path: cache Inbox page 1 immediately so the UI renders in <5ms.
	if err := s.syncFolder(ctx, email, ts, "INBOX", 50); err != nil {
		return fmt.Errorf("bootstrap inbox page 1: %w", err)
	}
	// Save historyId with InitialComplete=false so Inbox page 1 is already readable
	// while backfill completes (and an interrupted backfill will resume on next sync).
	if err := s.store.SaveSyncState(ctx, store.SyncState{
		Email:           email,
		HistoryID:       historyID,
		SyncedAt:        time.Now().Unix(),
		InitialComplete: false,
	}); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.recovery, email)
	s.mu.Unlock()
	s.hub.Publish(Event{Type: "messages_changed", Account: email, Syncing: true})

	// Backfill deeper folders + pre-warm recent bodies without holding up first paint.
	backfill := []struct {
		label string
		limit int
	}{
		{"INBOX", 200},
		{"SENT", 100},
		{"STARRED", 100},
		{"DRAFT", 50},
		{"SPAM", 50},
		{"TRASH", 50},
	}
	for _, f := range backfill {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := s.syncFolder(ctx, email, ts, f.label, f.limit); err != nil {
			return fmt.Errorf("bootstrap folder %s: %w", f.label, err)
		}
	}

	s.prewarmInboxBodies(ctx, email, ts)
	return s.finishBootstrap(ctx, email, historyID)
}

func (s *Syncer) finishBootstrap(ctx context.Context, email string, historyID uint64) error {
	if err := s.store.SaveSyncState(ctx, store.SyncState{
		Email:           email,
		HistoryID:       historyID,
		SyncedAt:        time.Now().Unix(),
		InitialComplete: true,
	}); err != nil {
		return fmt.Errorf("save completed Gmail sync: %w", err)
	}
	s.hub.Publish(Event{Type: "messages_changed", Account: email})
	s.hub.Publish(Event{Type: "sync_complete", Account: email})
	return nil
}

// (syncFolder, hydrateIDs and prewarmInboxBodies live in helpers.go)

func (s *Syncer) deltaSync(ctx context.Context, st store.SyncState) error {
	email := st.Email
	ts, err := s.tokens.Source(ctx, email)
	if err != nil {
		return err
	}

	hist, err := gsvc.ListHistory(ctx, ts, st.HistoryID)
	if errors.Is(err, gsvc.ErrHistoryExpired) {
		slog.Info("gmail history expired; re-bootstrapping", "email", email, "history_id", st.HistoryID)
		return s.bootstrap(ctx, st)
	}
	if err != nil {
		return err
	}

	hasChanges := len(hist.AddedIDs) > 0 || len(hist.DeletedIDs) > 0 || len(hist.LabelChanges) > 0
	if !hasChanges {
		return s.store.SaveSyncState(ctx, store.SyncState{
			Email:           email,
			HistoryID:       hist.HistoryID,
			SyncedAt:        time.Now().Unix(),
			InitialComplete: true,
		})
	}

	if len(hist.DeletedIDs) > 0 {
		if err := s.store.DeleteMessages(ctx, email, hist.DeletedIDs); err != nil {
			return err
		}
	}

	fetchSet := make(map[string]struct{}, len(hist.AddedIDs))
	for _, id := range hist.AddedIDs {
		fetchSet[id] = struct{}{}
	}
	for id, delta := range hist.LabelChanges {
		missing, err := s.store.ApplyLabelDelta(ctx, email, []string{id}, delta.Added, delta.Removed)
		if err != nil {
			return err
		}
		for _, mid := range missing {
			fetchSet[mid] = struct{}{}
		}
	}

	if len(fetchSet) > 0 {
		ids := make([]string, 0, len(fetchSet))
		for id := range fetchSet {
			ids = append(ids, id)
		}
		msgs, err := gsvc.BatchGetMessages(ctx, ts, ids)
		if err != nil {
			return err
		}
		if err := s.store.UpsertMessages(ctx, email, toStoreMessages(msgs)); err != nil {
			return err
		}
	}

	labels, err := gsvc.ListLabels(ctx, ts)
	if err != nil {
		return err
	}
	if err := s.store.ReplaceLabels(ctx, email, toStoreLabels(labels)); err != nil {
		return err
	}
	if profile, err := gsvc.GetProfile(ctx, ts); err == nil {
		s.saveProfileTotals(ctx, email, profile)
	}
	if err := s.store.SaveSyncState(ctx, store.SyncState{
		Email:           email,
		HistoryID:       hist.HistoryID,
		SyncedAt:        time.Now().Unix(),
		InitialComplete: true,
	}); err != nil {
		return err
	}

	s.hub.Publish(Event{Type: "messages_changed", Account: email})
	s.hub.Publish(Event{Type: "labels_changed", Account: email})
	return nil
}

// ListMessages serves folder views from Postgres and uses read-through hydration for search and deep scroll.
func (s *Syncer) ListMessages(ctx context.Context, email, labelID, pageToken, query string, limit int) (*gsvc.MessagePage, error) {
	if limit <= 0 {
		limit = 30
	}

	acct := s.accountInfo(ctx, email)

	// Search queries go to upstream for IDs/matches, then hydrate cached rows.
	if query != "" {
		if s.isZoho(acct) {
			fmap, _ := s.store.GetFolderMap(ctx, acct.Email)
			rev := make(map[string]string, len(fmap))
			for canon, fid := range fmap {
				rev[fid] = canon
			}
			msgs, err := s.zoho.SearchMessages(ctx, acct.Email, acct.AccountKey, query, 1, limit, rev)
			if err != nil {
				return nil, err
			}
			return &gsvc.MessagePage{
				ResultSizeEstimate: int64(len(msgs)),
				Messages:           msgs,
			}, nil
		}
		return s.liveHydratePage(ctx, email, labelID, pageToken, query, limit, 0, false)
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
	} else {
		// Live continuation token for scrolling beyond cached history.
		if tok, ok := strings.CutPrefix(pageToken, "live:"); ok {
			return s.liveHydratePage(ctx, email, labelID, tok, "", limit, 0, false)
		}
		if raw, ok := strings.CutPrefix(pageToken, "tailc:"); ok {
			if beforeSec, tok, ok := strings.Cut(raw, ":"); ok && beforeSec != "" && tok != "" {
				return s.liveHydratePage(ctx, email, labelID, tok, "before:"+beforeSec, limit, 0, false)
			}
			return &gsvc.MessagePage{Messages: []gsvc.Message{}}, nil
		}
		if rawBefore, ok := strings.CutPrefix(pageToken, "tail:"); ok {
			beforeMs, err := strconv.ParseInt(rawBefore, 10, 64)
			if err == nil && beforeMs > 0 {
				beforeSec := beforeMs/1000 + 1
				return s.liveHydratePage(ctx, email, labelID, "", fmt.Sprintf("before:%d", beforeSec), limit, beforeMs, false)
			}
		}
	}

	// Ensure initial page exists if this account or folder hasn't been cached yet.
	st, err := s.store.GetSyncState(ctx, email)
	if err != nil {
		return nil, err
	}
	if st.HistoryID == 0 {
		page, err := s.liveHydratePage(ctx, email, labelID, "", "", limit, 0, false)
		if err != nil {
			return nil, err
		}
		s.TriggerSync(email)
		return page, nil
	}

	msgs, nextCursor, err := s.store.QueryMessages(ctx, email, labelID, pageToken, limit)
	if err != nil {
		return nil, err
	}
	if !st.InitialComplete && !s.isZoho(acct) && len(msgs) == 0 && pageToken == "" {
		page, err := s.liveHydratePage(ctx, email, labelID, "", "", limit, 0, false)
		if err != nil {
			return nil, err
		}
		s.TriggerSync(email)
		return page, nil
	}

	// First visit to an un-backfilled folder (e.g. a custom user label): hydrate page 1 once.
	if len(msgs) == 0 && pageToken == "" {
		if s.isZoho(acct) {
			if err := s.hydrateZohoFolder(ctx, acct, labelID, limit); err == nil {
				msgs, nextCursor, _ = s.store.QueryMessages(ctx, email, labelID, pageToken, limit)
			}
		} else {
			cached, err := s.store.CountCachedMessages(ctx, email, labelID)
			if err == nil && cached == 0 {
				if labelTotal, ok := s.labelTotal(ctx, email, labelID); !ok || labelTotal > 0 {
					return s.liveHydratePage(ctx, email, labelID, "", "", limit, 0, false)
				}
			}
		}
	}

	var est int64
	if total, ok := s.labelTotal(ctx, email, labelID); ok {
		est = total
	} else if cached, err := s.store.CountCachedMessages(ctx, email, labelID); err == nil {
		est = cached
	}

	next := nextCursor
	if next == "" && !s.isZoho(acct) && len(msgs) > 0 && labelID != "" {
		if total, ok := s.labelTotal(ctx, email, labelID); ok {
			if cached, err := s.store.CountCachedMessages(ctx, email, labelID); err == nil && total > cached {
				next = fmt.Sprintf("tail:%d", msgs[len(msgs)-1].InternalDate)
			}
		}
	} else if next == "" && !s.isZoho(acct) && len(msgs) > 0 && labelID == "" {
		// All Mail: allow scrolling deeper into older messages via Gmail.
		next = fmt.Sprintf("tail:%d", msgs[len(msgs)-1].InternalDate)
	}

	return &gsvc.MessagePage{
		NextPageToken:      next,
		ResultSizeEstimate: est,
		Messages:           fromStoreMessages(msgs),
	}, nil
}

func (s *Syncer) saveProfileTotals(ctx context.Context, email string, profile *gsvc.Profile) {
	if profile == nil || profile.MessagesTotal <= 0 {
		return
	}
	if err := s.store.MergeAccountMetadata(ctx, email, map[string]any{
		"gmail_messages_total": profile.MessagesTotal,
		"gmail_threads_total":  profile.ThreadsTotal,
	}); err != nil {
		slog.Warn("failed to persist profile totals", "email", email, "err", err)
	}
}

func metadataInt64(m map[string]any, key string) int64 {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	default:
		return 0
	}
}

func (s *Syncer) allMailEstimate(ctx context.Context, email string, acct store.AccountInfo, unreadOnly bool) int64 {
	labels, _ := s.ListLabels(ctx, email)
	if s.isZoho(acct) {
		var sum int64
		for _, l := range labels {
			if l.ID == "TRASH" || l.ID == "SPAM" || l.ID == "STARRED" || l.ID == "UNREAD" {
				continue
			}
			if l.Type != "system" && l.Type != "user" {
				continue
			}
			if unreadOnly {
				sum += l.MessagesUnread
			} else {
				sum += l.MessagesTotal
			}
		}
		if cached, err := s.store.CountCachedMessages(ctx, email, ""); err == nil && !unreadOnly && cached > sum {
			return cached
		}
		return sum
	}

	var inboxUnread, unreadTotal, unreadCount int64
	for _, l := range labels {
		switch l.ID {
		case "INBOX":
			inboxUnread = l.MessagesUnread
		case "UNREAD":
			unreadTotal = l.MessagesTotal
			unreadCount = l.MessagesUnread
		}
	}

	if unreadOnly {
		if unreadCount > 0 {
			return unreadCount
		}
		if unreadTotal > 0 {
			return unreadTotal
		}
		if inboxUnread > 0 {
			return inboxUnread
		}
		return 0
	}

	meta, _ := s.store.GetAccountMetadata(ctx, email)
	profileTotal := metadataInt64(meta, "gmail_messages_total")
	if profileTotal <= 0 {
		if ts, err := s.tokens.Source(ctx, email); err == nil {
			if profile, err := gsvc.GetProfile(ctx, ts); err == nil {
				profileTotal = profile.MessagesTotal
				s.saveProfileTotals(ctx, email, profile)
			}
		}
	}
	if profileTotal > 0 {
		return profileTotal
	}
	cached, _ := s.store.CountCachedMessages(ctx, email, "")
	return cached
}

func (s *Syncer) labelCounts(ctx context.Context, email, labelID string) (total, unread int64, ok bool) {
	if labelID == "" {
		return 0, 0, false
	}
	labels, err := s.ListLabels(ctx, email)
	if err != nil {
		return 0, 0, false
	}
	for _, l := range labels {
		if l.ID == labelID {
			return l.MessagesTotal, l.MessagesUnread, true
		}
	}
	return 0, 0, false
}

func (s *Syncer) labelTotal(ctx context.Context, email, labelID string) (int64, bool) {
	total, _, ok := s.labelCounts(ctx, email, labelID)
	return total, ok
}

func (s *Syncer) liveHydratePage(ctx context.Context, email, labelID, pageToken, query string, limit int, excludeAtOrAfterMs int64, unreadOnly bool) (*gsvc.MessagePage, error) {
	ts, err := s.tokens.Source(ctx, email)
	if err != nil {
		return nil, err
	}
	var labelFilter []string
	if labelID != "" {
		labelFilter = append(labelFilter, labelID)
	}
	if unreadOnly && labelID != "UNREAD" {
		labelFilter = append(labelFilter, "UNREAD")
	}
	ids, next, est, err := gsvc.ListMessageIDs(ctx, ts, int64(limit), pageToken, query, labelFilter)
	if err != nil {
		return nil, err
	}
	msgs, err := s.hydrateIDs(ctx, email, ts, ids)
	if err != nil {
		return nil, err
	}
	if excludeAtOrAfterMs > 0 {
		filtered := msgs[:0]
		for _, m := range msgs {
			if m.InternalDate < excludeAtOrAfterMs {
				filtered = append(filtered, m)
			}
		}
		msgs = filtered
	}
	nextTok := ""
	if len(ids) > 0 && next != "" {
		if beforeSec, ok := strings.CutPrefix(query, "before:"); ok {
			nextTok = "tailc:" + beforeSec + ":" + next
		} else if query != "" {
			nextTok = next
		} else {
			nextTok = "live:" + next
		}
	}
	return &gsvc.MessagePage{
		NextPageToken:      nextTok,
		ResultSizeEstimate: est,
		Messages:           msgs,
	}, nil
}

// GetProfile returns the account profile for either Gmail or Zoho Mail.
func (s *Syncer) GetProfile(ctx context.Context, email string) (*gsvc.Profile, error) {
	acct := s.accountInfo(ctx, email)
	if s.isZoho(acct) {
		st, err := s.store.GetSyncState(ctx, email)
		if err != nil {
			return nil, err
		}
		msgs, _ := s.store.CountCachedMessages(ctx, email, "")
		threads, _, _ := s.store.QueryThreadIDs(ctx, email, "", "", 500, false)
		return &gsvc.Profile{
			Email:         email,
			MessagesTotal: msgs,
			ThreadsTotal:  int64(len(threads)),
			HistoryID:     st.HistoryID,
		}, nil
	}
	ts, err := s.tokens.Source(ctx, email)
	if err != nil {
		return nil, err
	}
	return gsvc.GetProfile(ctx, ts)
}

// ListLabels returns cached labels instantly; fetches on cache miss.
// For Zoho Mail, total/unread counts are computed from the cached mail index
// because Zoho's GET /folders endpoint omits them.
func (s *Syncer) ListLabels(ctx context.Context, email string) ([]gsvc.Label, error) {
	cached, err := s.store.ListLabels(ctx, email)
	if err != nil {
		return nil, err
	}
	acct := s.accountInfo(ctx, email)
	if len(cached) > 0 {
		labels := fromStoreLabels(cached)
		if s.isZoho(acct) {
			s.overlayLabelStats(ctx, email, labels)
		}
		return labels, nil
	}
	if s.isZoho(acct) {
		labels, fmap, err := s.zoho.ListFolders(ctx, acct.Email, acct.AccountKey)
		if err != nil {
			return nil, err
		}
		_ = s.store.ReplaceLabels(ctx, email, toStoreLabels(labels))
		_ = s.store.ReplaceFolderMap(ctx, email, fmap)
		s.overlayLabelStats(ctx, email, labels)
		return labels, nil
	}
	ts, err := s.tokens.Source(ctx, email)
	if err != nil {
		return nil, err
	}
	labels, err := gsvc.ListLabels(ctx, ts)
	if err != nil {
		return nil, err
	}
	if err := s.store.ReplaceLabels(ctx, email, toStoreLabels(labels)); err != nil {
		slog.Warn("failed to cache labels", "email", email, "err", err)
	}
	return labels, nil
}

func (s *Syncer) overlayLabelStats(ctx context.Context, email string, labels []gsvc.Label) {
	stats, err := s.store.CountLabelStats(ctx, email)
	if err != nil || len(stats) == 0 {
		return
	}
	for i := range labels {
		st, ok := stats[labels[i].ID]
		if !ok {
			continue
		}
		if labels[i].MessagesTotal == 0 {
			labels[i].MessagesTotal = st[0]
		}
		if labels[i].MessagesUnread == 0 {
			labels[i].MessagesUnread = st[1]
			labels[i].ThreadsUnread = st[1]
		}
	}
}

// GetMessage serves full message bodies from Postgres when cached, otherwise fetches and stores them.
func (s *Syncer) GetMessage(ctx context.Context, email, id string) (*gsvc.FullMessage, error) {
	if raw, ok, err := s.store.GetMessageBody(ctx, email, id); err == nil && ok {
		var msg gsvc.FullMessage
		if err := json.Unmarshal([]byte(raw), &msg); err == nil {
			// Overlay latest cached label_ids so read/star/archive changes reflect immediately.
			if meta, err := s.store.GetMessagesByIDs(ctx, email, []string{id}); err == nil {
				if row, exists := meta[id]; exists {
					msg.LabelIDs = row.LabelIDs
				}
			}
			return &msg, nil
		}
	}

	acct := s.accountInfo(ctx, email)
	if s.isZoho(acct) {
		var meta *gsvc.Message
		if byID, err := s.store.GetMessagesByIDs(ctx, email, []string{id}); err == nil {
			if row, exists := byID[id]; exists {
				m := fromStoreMessage(row)
				meta = &m
			}
		}
		fid := s.resolveZohoFolderID(ctx, acct.Email, nil)
		if meta != nil {
			fid = s.resolveZohoFolderID(ctx, acct.Email, meta.LabelIDs)
		}
		msg, err := s.zoho.GetMessage(ctx, acct.Email, acct.AccountKey, fid, id, meta)
		if err != nil {
			return nil, err
		}
		if raw, err := json.Marshal(msg); err == nil {
			row := toStoreMessage(msg.Message)
			row.BodyJSON = string(raw)
			_ = s.store.SaveMessageBody(ctx, email, row)
		}
		return msg, nil
	}
	ts, err := s.tokens.Source(ctx, email)
	if err != nil {
		return nil, err
	}
	msg, err := gsvc.GetMessage(ctx, ts, id)
	if err != nil {
		return nil, err
	}
	if raw, err := json.Marshal(msg); err == nil {
		row := toStoreMessage(msg.Message)
		row.BodyJSON = string(raw)
		if err := s.store.SaveMessageBody(ctx, email, row); err != nil {
			slog.Warn("failed to cache message body", "email", email, "id", id, "err", err)
		}
	}
	return msg, nil
}

// ModifyMessages writes through to Gmail or Zoho Mail, updates Postgres immediately, and broadcasts SSE events.
func (s *Syncer) ModifyMessages(ctx context.Context, email string, ids, add, remove []string) error {
	acct := s.accountInfo(ctx, email)
	if s.isZoho(acct) {
		fmap, _ := s.store.GetFolderMap(ctx, email)
		if err := s.zoho.ModifyMessages(ctx, acct.Email, acct.AccountKey, ids, add, remove, fmap); err != nil {
			return err
		}
	} else {
		ts, err := s.tokens.Source(ctx, email)
		if err != nil {
			return err
		}
		if err := gsvc.ModifyMessages(ctx, ts, ids, add, remove); err != nil {
			return err
		}
	}
	if _, err := s.store.ApplyLabelDelta(ctx, email, ids, add, remove); err != nil {
		slog.Warn("failed to apply local label delta", "email", email, "err", err)
	}
	s.hub.Publish(Event{Type: "messages_changed", Account: email})
	s.hub.Publish(Event{Type: "labels_changed", Account: email})
	return nil
}

// TrashMessage writes through to Gmail or Zoho Mail, updates Postgres immediately, and broadcasts SSE events.
func (s *Syncer) TrashMessage(ctx context.Context, email, id string, restore bool) error {
	acct := s.accountInfo(ctx, email)
	if s.isZoho(acct) {
		fmap, _ := s.store.GetFolderMap(ctx, email)
		add, rem := []string{"TRASH"}, []string{"INBOX"}
		if restore {
			add, rem = []string{"INBOX"}, []string{"TRASH"}
		}
		if err := s.zoho.ModifyMessages(ctx, acct.Email, acct.AccountKey, []string{id}, add, rem, fmap); err != nil {
			return err
		}
	} else {
		ts, err := s.tokens.Source(ctx, email)
		if err != nil {
			return err
		}
		if err := gsvc.TrashMessage(ctx, ts, id, restore); err != nil {
			return err
		}
	}
	var err error
	if restore {
		_, err = s.store.ApplyLabelDelta(ctx, email, []string{id}, []string{"INBOX"}, []string{"TRASH"})
	} else {
		_, err = s.store.ApplyLabelDelta(ctx, email, []string{id}, []string{"TRASH"}, []string{"INBOX"})
	}
	if err != nil {
		slog.Warn("failed to apply local trash delta", "email", email, "err", err)
	}
	s.hub.Publish(Event{Type: "messages_changed", Account: email})
	s.hub.Publish(Event{Type: "labels_changed", Account: email})
	return nil
}

// Send sends via Gmail or Zoho Mail, immediately writes the sent message into the local cache
// so it appears in the conversation with zero lag, and schedules a reconciliation delta sync.
func (s *Syncer) Send(ctx context.Context, email string, in gsvc.SendInput) (string, string, error) {
	acct := s.accountInfo(ctx, email)
	var (
		id, threadID string
		err          error
	)
	if s.isZoho(acct) {
		id, threadID, err = s.zoho.Send(ctx, acct.Email, acct.AccountKey, in)
	} else {
		var ts oauth2.TokenSource
		ts, err = s.tokens.Source(ctx, email)
		if err != nil {
			return "", "", err
		}
		id, threadID, err = gsvc.Send(ctx, ts, in)
	}
	if err != nil {
		return "", "", err
	}
	snippet := strings.TrimSpace(in.Text)
	if len(snippet) > 160 {
		snippet = snippet[:160]
	}
	nowMs := time.Now().UnixMilli()
	sent := gsvc.FullMessage{
		Message: gsvc.Message{
			ID:           id,
			ThreadID:     threadID,
			From:         email,
			To:           in.To,
			Subject:      in.Subject,
			Date:         time.Now().UTC().Format(time.RFC1123Z),
			Snippet:      snippet,
			LabelIDs:     []string{"SENT"},
			InternalDate: nowMs,
		},
		Cc:          in.Cc,
		Bcc:         in.Bcc,
		HTML:        in.HTML,
		Text:        in.Text,
		Attachments: []gsvc.Attachment{},
	}
	if raw, err := json.Marshal(sent); err == nil {
		row := toStoreMessage(sent.Message)
		row.BodyJSON = string(raw)
		if err := s.store.SaveMessageBody(ctx, email, row); err != nil {
			slog.Warn("failed to cache sent message", "email", email, "id", id, "err", err)
		}
	}
	s.hub.Publish(Event{Type: "messages_changed", Account: email})
	s.hub.Publish(Event{Type: "labels_changed", Account: email})
	s.TriggerSync(email)
	return id, threadID, nil
}

func toStoreLabels(in []gsvc.Label) []store.MailLabel {
	out := make([]store.MailLabel, len(in))
	for i, l := range in {
		out[i] = store.MailLabel{
			ID:             l.ID,
			Name:           l.Name,
			Type:           l.Type,
			MessagesTotal:  l.MessagesTotal,
			MessagesUnread: l.MessagesUnread,
			ThreadsUnread:  l.ThreadsUnread,
		}
	}
	return out
}

func fromStoreLabels(in []store.MailLabel) []gsvc.Label {
	out := make([]gsvc.Label, len(in))
	for i, l := range in {
		out[i] = gsvc.Label{
			ID:             l.ID,
			Name:           l.Name,
			Type:           l.Type,
			MessagesTotal:  l.MessagesTotal,
			MessagesUnread: l.MessagesUnread,
			ThreadsUnread:  l.ThreadsUnread,
		}
	}
	return out
}

func toStoreMessage(m gsvc.Message) store.MailMessage {
	labels := m.LabelIDs
	if labels == nil {
		labels = []string{}
	}
	return store.MailMessage{
		ID:           m.ID,
		ThreadID:     m.ThreadID,
		From:         m.From,
		To:           m.To,
		Subject:      m.Subject,
		Date:         m.Date,
		Snippet:      m.Snippet,
		InternalDate: m.InternalDate,
		LabelIDs:     labels,
	}
}

func toStoreMessages(in []gsvc.Message) []store.MailMessage {
	out := make([]store.MailMessage, len(in))
	for i, m := range in {
		out[i] = toStoreMessage(m)
	}
	return out
}

func fromStoreMessage(m store.MailMessage) gsvc.Message {
	labels := m.LabelIDs
	if labels == nil {
		labels = []string{}
	}
	return gsvc.Message{
		ID:           m.ID,
		ThreadID:     m.ThreadID,
		From:         m.From,
		To:           m.To,
		Subject:      m.Subject,
		Date:         m.Date,
		Snippet:      m.Snippet,
		InternalDate: m.InternalDate,
		LabelIDs:     labels,
	}
}

func fromStoreMessages(in []store.MailMessage) []gsvc.Message {
	out := make([]gsvc.Message, len(in))
	for i, m := range in {
		out[i] = fromStoreMessage(m)
	}
	return out
}
