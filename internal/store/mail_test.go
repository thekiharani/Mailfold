package store

import (
	"context"
	"encoding/json/v2"
	"slices"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func openTestStore(t *testing.T) *Tokens {
	t.Helper()
	return openTestStoreWithKey(t, testKey())
}

func TestSyncState(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	got, err := st.GetSyncState(ctx, "u@example.com")
	if err != nil || got.HistoryID != 0 || got.InitialComplete {
		t.Fatalf("empty state: %+v, %v", got, err)
	}

	want := SyncState{Email: "u@example.com", HistoryID: 98765, SyncedAt: 1735000000, InitialComplete: true}
	if err := st.SaveSyncState(ctx, want); err != nil {
		t.Fatal(err)
	}
	got, err = st.GetSyncState(ctx, "u@example.com")
	if err != nil || got != want {
		t.Fatalf("got %+v, want %+v, err %v", got, want, err)
	}
}

func TestCachedMessageIDsAndThreadInvalidation(t *testing.T) {
	st := openTestStore(t)
	ctx := t.Context()
	const email = "user@example.com"
	const other = "other@example.com"
	for _, account := range []string{email, other} {
		if err := st.UpsertMessages(ctx, account, []MailMessage{
			{ID: "b", LabelIDs: []string{"TRASH"}},
			{ID: "a", LabelIDs: []string{"SPAM"}},
		}); err != nil {
			t.Fatal(err)
		}
		if err := st.MarkThreadSynced(ctx, account, "a", 1735000000); err != nil {
			t.Fatal(err)
		}
	}
	ids, err := st.CachedMessageIDs(ctx, email, "", 1)
	if err != nil || !slices.Equal(ids, []string{"a"}) {
		t.Fatalf("first page: %v, %v", ids, err)
	}
	if err := st.DeleteMessages(ctx, email, ids); err != nil {
		t.Fatal(err)
	}
	ids, err = st.CachedMessageIDs(ctx, email, "a", 10)
	if err != nil || !slices.Equal(ids, []string{"b"}) {
		t.Fatalf("next page: %v, %v", ids, err)
	}
	if err := st.InvalidateThreads(ctx, email); err != nil {
		t.Fatal(err)
	}
	for _, account := range []string{email, other} {
		synced, err := st.IsThreadSynced(ctx, account, "a")
		if err != nil || synced != (account == other) {
			t.Fatalf("synced for %s: %v, %v", account, synced, err)
		}
	}
}

func TestUpsertPreservesBodyAndQueryPagination(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	const email = "u@example.com"

	msgs := []MailMessage{
		{ID: "m1", ThreadID: "t1", Subject: "One", InternalDate: 1000, LabelIDs: []string{"INBOX", "UNREAD"}, BodyJSON: `{"text":"hello"}`},
		{ID: "m2", ThreadID: "t2", Subject: "Two", InternalDate: 2000, LabelIDs: []string{"INBOX"}},
		{ID: "m3", ThreadID: "t3", Subject: "Three", InternalDate: 2000, LabelIDs: []string{"INBOX"}},
		{ID: "m4", ThreadID: "t4", Subject: "Trashed", InternalDate: 3000, LabelIDs: []string{"TRASH"}},
		{ID: "m5", ThreadID: "t5", Subject: "Spammed", InternalDate: 3500, LabelIDs: []string{"SPAM"}},
	}
	if err := st.UpsertMessages(ctx, email, msgs); err != nil {
		t.Fatal(err)
	}

	// Re-upserting metadata without BodyJSON must preserve existing body.
	if err := st.UpsertMessages(ctx, email, []MailMessage{
		{ID: "m1", ThreadID: "t1", Subject: "One Updated", InternalDate: 1000, LabelIDs: []string{"INBOX"}},
	}); err != nil {
		t.Fatal(err)
	}
	body, ok, err := st.GetMessageBody(ctx, email, "m1")
	if err != nil || !ok {
		t.Fatalf("body not preserved: %q, ok=%v, err=%v", body, ok, err)
	}
	var decoded map[string]string
	if err := json.Unmarshal([]byte(body), &decoded); err != nil || decoded["text"] != "hello" {
		t.Fatalf("unexpected body jsonb: %q, err=%v", body, err)
	}

	// Keyset pagination on INBOX (order: m3, m2, m1).
	page1, cursor, err := st.QueryMessages(ctx, email, "INBOX", "", 2)
	if err != nil || len(page1) != 2 || cursor == "" {
		t.Fatalf("page1: len=%d cursor=%q err=%v", len(page1), cursor, err)
	}
	if page1[0].ID != "m3" || page1[1].ID != "m2" {
		t.Errorf("page1 order: %s, %s", page1[0].ID, page1[1].ID)
	}

	page2, cursor2, err := st.QueryMessages(ctx, email, "INBOX", cursor, 2)
	if err != nil || len(page2) != 1 || cursor2 != "" || page2[0].ID != "m1" {
		t.Fatalf("page2: %+v cursor=%q err=%v", page2, cursor2, err)
	}

	// All Mail excludes TRASH and SPAM.
	all, _, err := st.QueryMessages(ctx, email, "", "", 10)
	if err != nil || len(all) != 3 {
		t.Fatalf("all mail: got %d want 3, err=%v", len(all), err)
	}
	for _, m := range all {
		if m.ID == "m4" || m.ID == "m5" {
			t.Errorf("all mail leaked %s", m.ID)
		}
	}

	// Verify UUIDv7 PKs/FKs and TIMESTAMPTZ columns.
	var accVer, threadVer, msgVer string
	var colType string
	if err := st.db.QueryRowContext(ctx,
		`SELECT substring(a.id::text, 15, 1), substring(t.id::text, 15, 1), substring(m.id::text, 15, 1)
		 FROM mail_messages m
		 JOIN mail_threads t ON t.id = m.thread_id
		 JOIN accounts a ON a.id = m.account_id
		 WHERE m.provider_message_id = 'm1'`,
	).Scan(&accVer, &threadVer, &msgVer); err != nil {
		t.Fatal(err)
	}
	if accVer != "7" || threadVer != "7" || msgVer != "7" {
		t.Errorf("expected UUIDv7 keys, got account=%s thread=%s message=%s", accVer, threadVer, msgVer)
	}
	if err := st.db.QueryRowContext(ctx,
		`SELECT data_type FROM information_schema.columns
		 WHERE table_name = 'mail_messages' AND column_name = 'internal_at'`,
	).Scan(&colType); err != nil {
		t.Fatal(err)
	}
	if colType != "timestamp with time zone" {
		t.Errorf("internal_at type = %q, want timestamp with time zone", colType)
	}
}

func TestApplyLabelDeltaAndDelete(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	const email = "u@example.com"

	if err := st.ReplaceLabels(ctx, email, []MailLabel{
		{ID: "INBOX", Name: "INBOX", Type: "system", MessagesTotal: 2, MessagesUnread: 1},
		{ID: "STARRED", Name: "STARRED", Type: "system", MessagesTotal: 0, MessagesUnread: 0},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertMessages(ctx, email, []MailMessage{
		{ID: "m1", ThreadID: "t1", InternalDate: 1000, LabelIDs: []string{"INBOX", "UNREAD"}},
		{ID: "m2", ThreadID: "t2", InternalDate: 2000, LabelIDs: []string{"INBOX"}},
	}); err != nil {
		t.Fatal(err)
	}

	missing, err := st.ApplyLabelDelta(ctx, email, []string{"m1", "does_not_exist"}, []string{"STARRED"}, []string{"UNREAD"})
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 || missing[0] != "does_not_exist" {
		t.Fatalf("missing = %v", missing)
	}

	byID, err := st.GetMessagesByIDs(ctx, email, []string{"m1"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(byID["m1"].LabelIDs, "STARRED") || slices.Contains(byID["m1"].LabelIDs, "UNREAD") {
		t.Errorf("m1 labels unexpected: %v", byID["m1"].LabelIDs)
	}

	labels, err := st.ListLabels(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range labels {
		if l.ID == "INBOX" && l.MessagesUnread != 0 {
			t.Errorf("INBOX unread = %d, want 0", l.MessagesUnread)
		}
		if l.ID == "STARRED" && l.MessagesTotal != 1 {
			t.Errorf("STARRED total = %d, want 1", l.MessagesTotal)
		}
	}

	if err := st.DeleteMessages(ctx, email, []string{"m1"}); err != nil {
		t.Fatal(err)
	}
	cnt, err := st.CountCachedMessages(ctx, email, "INBOX")
	if err != nil || cnt != 1 {
		t.Errorf("count after delete = %d, err=%v", cnt, err)
	}
}

func TestQueryThreadsGrouping(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	const email = "u@example.com"

	if err := st.UpsertMessages(ctx, email, []MailMessage{
		{ID: "m1", ThreadID: "t1", From: "a@example.com", Subject: "Hello", InternalDate: 1000, LabelIDs: []string{"INBOX"}},
		{ID: "m2", ThreadID: "t1", From: "b@example.com", Subject: "Re: Hello", InternalDate: 3000, LabelIDs: []string{"SENT"}},
		{ID: "m3", ThreadID: "t2", From: "c@example.com", Subject: "Other", InternalDate: 2000, LabelIDs: []string{"INBOX", "UNREAD"}},
		{ID: "m4", ThreadID: "t3", From: "d@example.com", Subject: "Old", InternalDate: 500, LabelIDs: []string{"INBOX"}},
	}); err != nil {
		t.Fatal(err)
	}

	// All Mail groups m1 & m2 into t1 (latest_date=3000), then t2 (2000), then t3 (500).
	page1, cursor, err := st.QueryThreadIDs(ctx, email, "", "", 2, false)
	if err != nil || len(page1) != 2 || cursor == "" {
		t.Fatalf("page1: %v cursor=%q err=%v", page1, cursor, err)
	}
	if page1[0] != "t1" || page1[1] != "t2" {
		t.Errorf("page1 order = %v, want [t1 t2]", page1)
	}
	page2, cursor2, err := st.QueryThreadIDs(ctx, email, "", cursor, 2, false)
	if err != nil || len(page2) != 1 || cursor2 != "" || page2[0] != "t3" {
		t.Fatalf("page2: %v cursor=%q err=%v", page2, cursor2, err)
	}

	// Unread filter returns only threads with at least one UNREAD message.
	unreadIDs, unreadCursor, err := st.QueryThreadIDs(ctx, email, "INBOX", "", 10, true)
	if err != nil || unreadCursor != "" || len(unreadIDs) != 1 || unreadIDs[0] != "t2" {
		t.Fatalf("unread INBOX: %v cursor=%q err=%v, want [t2]", unreadIDs, unreadCursor, err)
	}
	unreadAll, _, err := st.QueryThreadIDs(ctx, email, "", "", 10, true)
	if err != nil || len(unreadAll) != 1 || unreadAll[0] != "t2" {
		t.Fatalf("unread All Mail: %v err=%v, want [t2]", unreadAll, err)
	}

	// GetThreadMessages returns oldest -> newest.
	t1Msgs, err := st.GetThreadMessages(ctx, email, "t1")
	if err != nil || len(t1Msgs) != 2 || t1Msgs[0].ID != "m1" || t1Msgs[1].ID != "m2" {
		t.Fatalf("t1Msgs unexpected: %+v, err=%v", t1Msgs, err)
	}

	// ApplyThreadLabelDelta updates every message in t1.
	if err := st.ApplyThreadLabelDelta(ctx, email, "t1", []string{"STARRED"}, nil); err != nil {
		t.Fatal(err)
	}
	t1Msgs, err = st.GetThreadMessages(ctx, email, "t1")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range t1Msgs {
		if !slices.Contains(m.LabelIDs, "STARRED") {
			t.Errorf("message %s missing STARRED: %v", m.ID, m.LabelIDs)
		}
	}

	// Synced tracking.
	if ok, err := st.IsThreadSynced(ctx, email, "t1"); err != nil || ok {
		t.Fatalf("expected unsynced: ok=%v err=%v", ok, err)
	}
	if err := st.MarkThreadSynced(ctx, email, "t1", 1234); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.IsThreadSynced(ctx, email, "t1"); err != nil || !ok {
		t.Fatalf("expected synced: ok=%v err=%v", ok, err)
	}
}

func TestMultiProviderAccountsAndFolderMap(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	// Account without explicit SaveAccount defaults to "gmail".
	if err := st.Save(ctx, "legacy@gmail.com", &oauth2.Token{AccessToken: "g1"}); err != nil {
		t.Fatal(err)
	}
	info, err := st.GetAccount(ctx, "legacy@gmail.com")
	if err != nil || info.Provider != "gmail" || info.AccountKey != "" {
		t.Fatalf("legacy account = %+v, %v", info, err)
	}

	// Zoho Mail account with accountId.
	if err := st.Save(ctx, "ceo@acme.com", &oauth2.Token{AccessToken: "z1", RefreshToken: "zr1"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveAccount(ctx, AccountInfo{Email: "ceo@acme.com", Provider: "zoho", AccountKey: "zkey_42"}); err != nil {
		t.Fatal(err)
	}

	accounts, err := st.ListAccounts(ctx)
	if err != nil || len(accounts) != 2 {
		t.Fatalf("ListAccounts = %+v, %v", accounts, err)
	}
	if accounts[0].Email != "ceo@acme.com" || accounts[0].Provider != "zoho" || accounts[0].AccountKey != "zkey_42" {
		t.Errorf("accounts[0] unexpected: %+v", accounts[0])
	}
	if accounts[1].Email != "legacy@gmail.com" || accounts[1].Provider != "gmail" {
		t.Errorf("accounts[1] unexpected: %+v", accounts[1])
	}

	found, err := st.FindAccountByKey(ctx, "zkey_42")
	if err != nil || found.Email != "ceo@acme.com" {
		t.Fatalf("FindAccountByKey = %+v, %v", found, err)
	}

	wantMap := map[string]string{"INBOX": "1001", "SENT": "1002", "TRASH": "1005"}
	if err := st.ReplaceFolderMap(ctx, "ceo@acme.com", wantMap); err != nil {
		t.Fatal(err)
	}
	gotMap, err := st.GetFolderMap(ctx, "ceo@acme.com")
	if err != nil || gotMap["INBOX"] != "1001" || gotMap["TRASH"] != "1005" || len(gotMap) != 3 {
		t.Fatalf("GetFolderMap = %+v, %v", gotMap, err)
	}
}

func TestLabelStatsReconcileAndDeleteAccount(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	const email = "z@example.com"

	if err := st.Save(ctx, email, &oauth2.Token{AccessToken: "z1"}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertMessages(ctx, email, []MailMessage{
		{ID: "m1", ThreadID: "t1", InternalDate: 1000, LabelIDs: []string{"INBOX", "UNREAD"}},
		{ID: "m2", ThreadID: "t2", InternalDate: 2000, LabelIDs: []string{"INBOX", "UNREAD"}},
		{ID: "m3", ThreadID: "t3", InternalDate: 3000, LabelIDs: []string{"INBOX"}},
	}); err != nil {
		t.Fatal(err)
	}

	stats, err := st.CountLabelStats(ctx, email)
	if err != nil || stats["INBOX"] != [2]int64{3, 2} {
		t.Fatalf("CountLabelStats = %+v, %v (want [3,2])", stats, err)
	}

	// Reconcile INBOX since 2000 keeping only m3 -> m2 loses INBOX, m1 (older than 2000) is untouched.
	if err := st.ReconcileFolderLabels(ctx, email, "INBOX", []string{"m3"}, 2000); err != nil {
		t.Fatal(err)
	}
	stats, err = st.CountLabelStats(ctx, email)
	if err != nil || stats["INBOX"] != [2]int64{2, 1} {
		t.Fatalf("CountLabelStats after reconcile = %+v, %v (want [2,1])", stats, err)
	}
	byID, err := st.GetMessagesByIDs(ctx, email, []string{"m2"})
	if err != nil || slices.Contains(byID["m2"].LabelIDs, "INBOX") {
		t.Fatalf("m2 should have lost INBOX: %+v, %v", byID["m2"].LabelIDs, err)
	}

	// DeleteAccount cascades tokens and cached mail.
	if err := st.DeleteAccount(ctx, email); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Get(ctx, email); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound after DeleteAccount, got %v", err)
	}
	cnt, err := st.CountCachedMessages(ctx, email, "INBOX")
	if err != nil || cnt != 0 {
		t.Fatalf("expected 0 cached messages after DeleteAccount, got %d, %v", cnt, err)
	}
}

func TestMetadataAIInsightsAndContactSuggestions(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	const email = "me@noria.co.ke"

	if err := st.Save(ctx, email, &oauth2.Token{AccessToken: "t1"}); err != nil {
		t.Fatal(err)
	}
	if err := st.MergeAccountMetadata(ctx, email, map[string]any{
		"signature_text":    "Best,\nJoseph",
		"signature_enabled": true,
	}); err != nil {
		t.Fatal(err)
	}
	meta, err := st.GetAccountMetadata(ctx, email)
	if err != nil || meta["signature_text"] != "Best,\nJoseph" || meta["signature_enabled"] != true {
		t.Fatalf("GetAccountMetadata = %+v, %v", meta, err)
	}

	if err := st.SaveThreadAIInsights(ctx, email, "th1", `{"summary":"All good","msg_count":2}`); err != nil {
		t.Fatal(err)
	}
	raw, err := st.GetThreadAIInsights(ctx, email, "th1")
	if err != nil || !slices.Contains([]string{raw}, raw) || raw == "{}" {
		t.Fatalf("GetThreadAIInsights = %q, %v", raw, err)
	}

	if err := st.UpsertMessages(ctx, email, []MailMessage{
		{ID: "c1", ThreadID: "th1", From: "Alice Smith <alice@acme.com>", To: email, InternalDate: 1000, LabelIDs: []string{"INBOX"}},
		{ID: "c2", ThreadID: "th2", From: "Bob <bob@noria.co.ke>", To: "alice@acme.com", InternalDate: 2000, LabelIDs: []string{"INBOX"}},
	}); err != nil {
		t.Fatal(err)
	}
	suggestions, err := st.SuggestContacts(ctx, []string{email}, "ali", 5)
	if err != nil || len(suggestions) != 1 || suggestions[0].Email != "alice@acme.com" || suggestions[0].Name != "Alice Smith" {
		t.Fatalf("SuggestContacts = %+v, %v", suggestions, err)
	}
}

func TestCalendarEventsAndContactsSyncStore(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	const email = "me@gmail.com"

	if err := st.Save(ctx, email, &oauth2.Token{AccessToken: "g1"}); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	ev := CalendarEvent{
		ID:            "ev1",
		Summary:       "Team Standup",
		Location:      "Meet",
		StartAt:       now.Add(time.Hour),
		EndAt:         now.Add(2 * time.Hour),
		AttendeesJSON: `[{"email":"bob@acme.com"}]`,
	}
	if err := st.ReplaceCalendarEvents(ctx, email, []CalendarEvent{ev}); err != nil {
		t.Fatal(err)
	}
	events, err := st.ListCalendarEvents(ctx, []string{email}, now, now.Add(24*time.Hour), 10)
	if err != nil || len(events) != 1 || events[0].Summary != "Team Standup" || events[0].Account != email {
		t.Fatalf("ListCalendarEvents = %+v, %v", events, err)
	}
	if err := st.DeleteCalendarEvent(ctx, email, "ev1"); err != nil {
		t.Fatal(err)
	}
	if cnt, err := st.CountCalendarEvents(ctx, email); err != nil || cnt != 0 {
		t.Fatalf("CountCalendarEvents = %d, %v", cnt, err)
	}

	if err := st.ReplaceContacts(ctx, email, []Contact{
		{ID: "people/c1", Name: "Jane Doe", Email: "jane@acme.com", Phone: "+254700000000", Organization: "Acme"},
	}); err != nil {
		t.Fatal(err)
	}
	contacts, err := st.ListContacts(ctx, []string{email}, "jane", 10)
	if err != nil || len(contacts) != 1 || contacts[0].Organization != "Acme" || contacts[0].Account != email {
		t.Fatalf("ListContacts = %+v, %v", contacts, err)
	}
	sugg, err := st.SuggestContacts(ctx, []string{email}, "jane", 5)
	if err != nil || len(sugg) != 1 || sugg[0].Email != "jane@acme.com" {
		t.Fatalf("SuggestContacts merged = %+v, %v", sugg, err)
	}
	if err := st.DeleteContact(ctx, email, "people/c1"); err != nil {
		t.Fatal(err)
	}
	if cnt, err := st.CountContacts(ctx, email); err != nil || cnt != 0 {
		t.Fatalf("CountContacts = %d, %v", cnt, err)
	}
}
