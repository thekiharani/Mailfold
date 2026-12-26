package syncer

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/thekiharani/Mailfold/internal/gsvc"
	"github.com/thekiharani/Mailfold/internal/store"
)

type recoveryStore struct {
	Store
	ids         []string
	updated     []store.MailMessage
	deleted     []string
	invalidated int
	saveErr     error
	saved       store.SyncState
}

func (r *recoveryStore) CachedMessageIDs(_ context.Context, _ string, after string, _ int) ([]string, error) {
	for _, id := range r.ids {
		if id > after {
			return []string{id}, nil
		}
	}
	return nil, nil
}

func (r *recoveryStore) InvalidateThreads(context.Context, string) error {
	r.invalidated++
	return nil
}

func (r *recoveryStore) UpsertMessages(_ context.Context, _ string, messages []store.MailMessage) error {
	r.updated = append(r.updated, messages...)
	return nil
}

func (r *recoveryStore) DeleteMessages(_ context.Context, _ string, ids []string) error {
	r.deleted = append(r.deleted, ids...)
	return nil
}

func (r *recoveryStore) SaveSyncState(_ context.Context, st store.SyncState) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	r.saved = st
	return nil
}

func TestReconcileCachedMessages(t *testing.T) {
	st := &recoveryStore{ids: []string{"archived", "deleted", "trash"}}
	s := New(nil, nil, st)
	previous := store.SyncState{Email: "user@example.com", HistoryID: 10, InitialComplete: true}
	failed := errors.New("temporary Gmail failure")
	fetch := func(ids []string) ([]gsvc.Message, error) {
		switch ids[0] {
		case "archived":
			return []gsvc.Message{{ID: "archived", LabelIDs: []string{"STARRED"}}}, nil
		case "deleted":
			return nil, nil
		default:
			return nil, failed
		}
	}
	if _, err := s.reconcileCachedMessages(t.Context(), previous, 20, fetch); !errors.Is(err, failed) {
		t.Fatalf("expected temporary failure, got %v", err)
	}
	if !slices.Equal(st.deleted, []string{"deleted"}) {
		t.Fatalf("unexpected deletions: %v", st.deleted)
	}
	historyID, err := s.reconcileCachedMessages(t.Context(), previous, 30, func(ids []string) ([]gsvc.Message, error) {
		if !slices.Equal(ids, []string{"trash"}) {
			t.Fatalf("unexpected retry: %v", ids)
		}
		return []gsvc.Message{{ID: "trash", LabelIDs: []string{"TRASH"}}}, nil
	})
	if err != nil || historyID != 20 || st.invalidated != 1 {
		t.Fatalf("history=%d invalidations=%d err=%v", historyID, st.invalidated, err)
	}
	if len(st.updated) != 2 || !slices.Equal(st.updated[0].LabelIDs, []string{"STARRED"}) ||
		!slices.Equal(st.updated[1].LabelIDs, []string{"TRASH"}) {
		t.Fatalf("unexpected updates: %+v", st.updated)
	}
}

func TestFinishBootstrapRequiresSuccessfulSave(t *testing.T) {
	st := &recoveryStore{saveErr: errors.New("save failed")}
	s := New(nil, nil, st)
	const email = "user@example.com"
	events, cancel := s.Subscribe(email)
	defer cancel()
	if err := s.finishBootstrap(t.Context(), email, 42); !errors.Is(err, st.saveErr) || len(events) != 0 {
		t.Fatalf("failed save returned %v and published %d events", err, len(events))
	}
	st.saveErr = nil
	if err := s.finishBootstrap(t.Context(), email, 42); err != nil {
		t.Fatal(err)
	}
	if !st.saved.InitialComplete || st.saved.HistoryID != 42 || len(events) != 2 ||
		(<-events).Type != "messages_changed" || (<-events).Type != "sync_complete" {
		t.Fatal("expected a saved checkpoint followed by completion events")
	}
}

func TestHubPubSub(t *testing.T) {
	hub := NewHub()
	const email = "u@example.com"

	if hub.HasSubscribers(email) {
		t.Fatal("expected no subscribers initially")
	}

	ch1, unsub1 := hub.Subscribe(email)
	ch2, unsub2 := hub.Subscribe(email)
	if !hub.HasSubscribers(email) {
		t.Fatal("expected subscribers")
	}

	hub.Publish(Event{Type: "messages_changed", Account: email})
	hub.Publish(Event{Type: "labels_changed", Account: "other@example.com"})

	select {
	case ev := <-ch1:
		if ev.Type != "messages_changed" {
			t.Errorf("ch1 got %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("ch1 timed out")
	}

	select {
	case ev := <-ch2:
		if ev.Type != "messages_changed" {
			t.Errorf("ch2 got %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("ch2 timed out")
	}

	// Ensure unrelated account event wasn't delivered.
	select {
	case ev := <-ch1:
		t.Errorf("unexpected event for other account: %+v", ev)
	default:
	}

	unsub1()
	unsub1() // idempotent
	if !hub.HasSubscribers(email) {
		t.Fatal("expected ch2 still subscribed")
	}

	// Overflow ch2 without blocking.
	for i := 0; i < 40; i++ {
		hub.Publish(Event{Type: "burst", Account: email})
	}

	unsub2()
	if hub.HasSubscribers(email) {
		t.Fatal("expected no subscribers after unsubscribe")
	}
}
