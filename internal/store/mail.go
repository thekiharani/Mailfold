package store

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// AccountInfo describes a connected mailbox and its upstream provider.
type AccountInfo struct {
	Email      string
	Provider   string // "gmail" or "zoho"
	AccountKey string // Zoho Mail accountId (empty for Gmail)
}

// SaveAccount upserts provider metadata for an authenticated mailbox.
func (t *Tokens) SaveAccount(ctx context.Context, info AccountInfo) error {
	if info.Provider == "" {
		info.Provider = "gmail"
	}
	_, err := t.db.ExecContext(ctx,
		`INSERT INTO accounts (email, provider, provider_account_id, updated_at)
		 VALUES ($1, $2, $3, NOW())
		 ON CONFLICT (email) DO UPDATE SET
		     provider = EXCLUDED.provider,
		     provider_account_id = EXCLUDED.provider_account_id,
		     updated_at = NOW()`,
		info.Email, info.Provider, info.AccountKey,
	)
	return err
}

// GetAccount returns provider metadata for email, defaulting unknown rows to "gmail".
func (t *Tokens) GetAccount(ctx context.Context, email string) (AccountInfo, error) {
	var info AccountInfo
	err := t.db.QueryRowContext(ctx,
		`SELECT email, provider, provider_account_id FROM accounts WHERE email = $1`, email,
	).Scan(&info.Email, &info.Provider, &info.AccountKey)
	if errors.Is(err, sql.ErrNoRows) {
		return AccountInfo{Email: email, Provider: "gmail"}, nil
	}
	if err != nil {
		return AccountInfo{}, err
	}
	if info.Provider == "" {
		info.Provider = "gmail"
	}
	return info, nil
}

// ListAccounts returns all authenticated accounts with provider metadata.
func (t *Tokens) ListAccounts(ctx context.Context) ([]AccountInfo, error) {
	rows, err := t.db.QueryContext(ctx,
		`SELECT a.email, COALESCE(NULLIF(a.provider, ''), 'gmail'), COALESCE(a.provider_account_id, '')
		 FROM accounts a
		 JOIN account_tokens t ON t.account_id = a.id
		 ORDER BY a.email`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []AccountInfo{}
	for rows.Next() {
		var info AccountInfo
		if err := rows.Scan(&info.Email, &info.Provider, &info.AccountKey); err != nil {
			return nil, err
		}
		out = append(out, info)
	}
	return out, rows.Err()
}

// FindAccountByKey looks up a Zoho Mail account by its upstream accountId.
func (t *Tokens) FindAccountByKey(ctx context.Context, accountKey string) (AccountInfo, error) {
	var info AccountInfo
	err := t.db.QueryRowContext(ctx,
		`SELECT email, provider, provider_account_id FROM accounts WHERE provider_account_id = $1`,
		accountKey,
	).Scan(&info.Email, &info.Provider, &info.AccountKey)
	if errors.Is(err, sql.ErrNoRows) {
		return AccountInfo{}, ErrNotFound
	}
	return info, err
}

// ReplaceFolderMap atomically replaces the canonical -> provider folder ID mapping for email.
func (t *Tokens) ReplaceFolderMap(ctx context.Context, email string, m map[string]string) error {
	if m == nil {
		m = map[string]string{}
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	_, err = t.db.ExecContext(ctx,
		`INSERT INTO accounts (email, folder_map, updated_at)
		 VALUES ($1, $2::jsonb, NOW())
		 ON CONFLICT (email) DO UPDATE SET
		     folder_map = EXCLUDED.folder_map,
		     updated_at = NOW()`,
		email, string(raw),
	)
	return err
}

// GetFolderMap returns the canonical -> provider folder ID mapping for email.
func (t *Tokens) GetFolderMap(ctx context.Context, email string) (map[string]string, error) {
	var raw string
	err := t.db.QueryRowContext(ctx,
		`SELECT folder_map::text FROM accounts WHERE email = $1`, email,
	).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := make(map[string]string)
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// SyncState tracks incremental sync progress for an account.
type SyncState struct {
	Email           string
	HistoryID       uint64
	SyncedAt        int64
	InitialComplete bool
}

// MailLabel represents a cached label/folder and its counts.
type MailLabel struct {
	ID             string
	Name           string
	Type           string
	MessagesTotal  int64
	MessagesUnread int64
	ThreadsUnread  int64
}

// MailMessage represents a cached message header row (plus optional body JSON).
type MailMessage struct {
	ID           string
	ThreadID     string
	From         string
	To           string
	Subject      string
	Date         string
	Snippet      string
	InternalDate int64
	LabelIDs     []string
	BodyJSON     string
}

// GetSyncState returns the stored sync state for email, or a zero SyncState if never synced.
func (t *Tokens) GetSyncState(ctx context.Context, email string) (SyncState, error) {
	var (
		st       SyncState
		histID   int64
		syncedAt sql.NullTime
	)
	err := t.db.QueryRowContext(ctx,
		`SELECT email, history_id, synced_at, initial_complete FROM accounts WHERE email = $1`,
		email,
	).Scan(&st.Email, &histID, &syncedAt, &st.InitialComplete)
	if errors.Is(err, sql.ErrNoRows) {
		return SyncState{Email: email}, nil
	}
	if err != nil {
		return SyncState{}, err
	}
	st.HistoryID = uint64(histID)
	if syncedAt.Valid {
		st.SyncedAt = syncedAt.Time.Unix()
	}
	return st, nil
}

// SaveSyncState upserts the sync state for st.Email.
func (t *Tokens) SaveSyncState(ctx context.Context, st SyncState) error {
	var syncedAt sql.NullTime
	if st.SyncedAt > 0 {
		syncedAt = sql.NullTime{Time: time.Unix(st.SyncedAt, 0).UTC(), Valid: true}
	}
	_, err := t.db.ExecContext(ctx,
		`INSERT INTO accounts (email, history_id, synced_at, initial_complete, updated_at)
		 VALUES ($1, $2, $3, $4, NOW())
		 ON CONFLICT (email) DO UPDATE SET
		     history_id = EXCLUDED.history_id,
		     synced_at = EXCLUDED.synced_at,
		     initial_complete = EXCLUDED.initial_complete,
		     updated_at = NOW()`,
		st.Email, int64(st.HistoryID), syncedAt, st.InitialComplete,
	)
	return err
}

// ReplaceLabels atomically replaces all cached labels for email.
func (t *Tokens) ReplaceLabels(ctx context.Context, email string, labels []MailLabel) error {
	tx, err := t.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	accountID, err := ensureAccountID(ctx, tx, email)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM mail_labels WHERE account_id = $1`, accountID); err != nil {
		return err
	}
	for _, l := range labels {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO mail_labels (
				account_id, provider_label_id, name, label_type, messages_total, messages_unread, threads_unread, updated_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
			ON CONFLICT (account_id, provider_label_id) DO UPDATE SET
				name = EXCLUDED.name,
				label_type = EXCLUDED.label_type,
				messages_total = EXCLUDED.messages_total,
				messages_unread = EXCLUDED.messages_unread,
				threads_unread = EXCLUDED.threads_unread,
				updated_at = NOW()`,
			accountID, l.ID, l.Name, l.Type, l.MessagesTotal, l.MessagesUnread, l.ThreadsUnread,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListLabels returns all cached labels for email.
func (t *Tokens) ListLabels(ctx context.Context, email string) ([]MailLabel, error) {
	accountID, found, err := lookupAccountID(ctx, t.db, email)
	if err != nil || !found {
		return []MailLabel{}, err
	}
	rows, err := t.db.QueryContext(ctx,
		`SELECT provider_label_id, name, label_type, messages_total, messages_unread, threads_unread
		 FROM mail_labels WHERE account_id = $1 ORDER BY name`,
		accountID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []MailLabel{}
	for rows.Next() {
		var l MailLabel
		if err := rows.Scan(&l.ID, &l.Name, &l.Type, &l.MessagesTotal, &l.MessagesUnread, &l.ThreadsUnread); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// UpsertMessages writes threads, message headers, and label index rows in one transaction,
// preserving any already-cached body JSONB unless EXCLUDED.body is non-null.
func (t *Tokens) UpsertMessages(ctx context.Context, email string, msgs []MailMessage) error {
	if len(msgs) == 0 {
		return nil
	}
	tx, err := t.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	accountID, err := ensureAccountID(ctx, tx, email)
	if err != nil {
		return err
	}

	threadUUIDs := make(map[string]string, len(msgs))
	for _, m := range msgs {
		tid := m.ThreadID
		if tid == "" {
			tid = m.ID
		}
		if _, ok := threadUUIDs[tid]; ok {
			continue
		}
		var threadID string
		if err := tx.QueryRowContext(ctx,
			`INSERT INTO mail_threads (account_id, provider_thread_id)
			 VALUES ($1, $2)
			 ON CONFLICT (account_id, provider_thread_id) DO UPDATE SET
			     provider_thread_id = EXCLUDED.provider_thread_id
			 RETURNING id`,
			accountID, tid,
		).Scan(&threadID); err != nil {
			return err
		}
		threadUUIDs[tid] = threadID
	}

	for _, m := range msgs {
		tid := m.ThreadID
		if tid == "" {
			tid = m.ID
		}
		labels := m.LabelIDs
		if labels == nil {
			labels = []string{}
		}
		rawLabels, err := json.Marshal(labels)
		if err != nil {
			return err
		}
		internalAt := time.UnixMilli(m.InternalDate).UTC()
		var body sql.NullString
		if m.BodyJSON != "" {
			body.String, err = t.sealer.sealJSON(m.BodyJSON, "body:"+email+"\x00"+m.ID)
			if err != nil {
				return err
			}
			body.Valid = true
		}

		var msgUUID string
		if err := tx.QueryRowContext(ctx,
			`INSERT INTO mail_messages (
				account_id, thread_id, provider_message_id, provider_thread_id,
				from_addr, to_addr, subject, date_header, snippet, internal_at, label_ids, body, updated_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11::jsonb, $12::jsonb, NOW())
			ON CONFLICT (account_id, provider_message_id) DO UPDATE SET
				thread_id = EXCLUDED.thread_id,
				provider_thread_id = EXCLUDED.provider_thread_id,
				from_addr = EXCLUDED.from_addr,
				to_addr = EXCLUDED.to_addr,
				subject = EXCLUDED.subject,
				date_header = EXCLUDED.date_header,
				snippet = EXCLUDED.snippet,
				internal_at = EXCLUDED.internal_at,
				label_ids = EXCLUDED.label_ids,
				body = COALESCE(EXCLUDED.body, mail_messages.body),
				updated_at = NOW()
			RETURNING id`,
			accountID, threadUUIDs[tid], m.ID, tid,
			m.From, m.To, m.Subject, m.Date, m.Snippet, internalAt, string(rawLabels), body,
		).Scan(&msgUUID); err != nil {
			return err
		}

		if _, err := tx.ExecContext(ctx,
			`DELETE FROM mail_message_labels WHERE account_id = $1 AND message_id = $2`,
			accountID, msgUUID,
		); err != nil {
			return err
		}
		for _, lid := range labels {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO mail_message_labels (
					account_id, message_id, provider_message_id, provider_label_id, internal_at
				) VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (account_id, message_id, provider_label_id) DO NOTHING`,
				accountID, msgUUID, m.ID, lid, internalAt,
			); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// ApplyLabelDelta applies label additions/removals to cached messages and adjusts
// cached label unread/total counters. Any IDs not present locally are returned as missing.
func (t *Tokens) ApplyLabelDelta(ctx context.Context, email string, ids, add, remove []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	tx, err := t.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	accountID, found, err := lookupAccountID(ctx, tx, email)
	if err != nil {
		return nil, err
	}
	if !found {
		missing := make([]string, len(ids))
		copy(missing, ids)
		return missing, nil
	}

	unreadDelta := make(map[string]int64)
	totalDelta := make(map[string]int64)
	var missing []string

	for _, id := range ids {
		var (
			msgUUID    string
			internalAt time.Time
			rawLabels  string
		)
		err := tx.QueryRowContext(ctx,
			`SELECT id, internal_at, label_ids::text FROM mail_messages
			 WHERE account_id = $1 AND provider_message_id = $2`,
			accountID, id,
		).Scan(&msgUUID, &internalAt, &rawLabels)
		if errors.Is(err, sql.ErrNoRows) {
			missing = append(missing, id)
			continue
		}
		if err != nil {
			return nil, err
		}

		var oldLabels []string
		if err := json.Unmarshal([]byte(rawLabels), &oldLabels); err != nil {
			oldLabels = []string{}
		}
		newLabels := applyLabelsSlice(oldLabels, add, remove)
		encoded, err := json.Marshal(newLabels)
		if err != nil {
			return nil, err
		}

		if _, err := tx.ExecContext(ctx,
			`UPDATE mail_messages SET label_ids = $1::jsonb, updated_at = NOW() WHERE id = $2`,
			string(encoded), msgUUID,
		); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM mail_message_labels WHERE account_id = $1 AND message_id = $2`,
			accountID, msgUUID,
		); err != nil {
			return nil, err
		}
		for _, lid := range newLabels {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO mail_message_labels (
					account_id, message_id, provider_message_id, provider_label_id, internal_at
				) VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (account_id, message_id, provider_label_id) DO NOTHING`,
				accountID, msgUUID, id, lid, internalAt,
			); err != nil {
				return nil, err
			}
		}

		wasUnread := slices.Contains(oldLabels, "UNREAD")
		isUnread := slices.Contains(newLabels, "UNREAD")
		for _, lid := range oldLabels {
			if !slices.Contains(newLabels, lid) {
				totalDelta[lid]--
			}
			if wasUnread && !(isUnread && slices.Contains(newLabels, lid)) {
				unreadDelta[lid]--
			}
		}
		for _, lid := range newLabels {
			if !slices.Contains(oldLabels, lid) {
				totalDelta[lid]++
			}
			if isUnread && !(wasUnread && slices.Contains(oldLabels, lid)) {
				unreadDelta[lid]++
			}
		}
	}

	for lid, d := range unreadDelta {
		if d == 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE mail_labels
			 SET messages_unread = GREATEST(0, messages_unread + $1), updated_at = NOW()
			 WHERE account_id = $2 AND provider_label_id = $3`,
			d, accountID, lid,
		); err != nil {
			return nil, err
		}
	}
	for lid, d := range totalDelta {
		if d == 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE mail_labels
			 SET messages_total = GREATEST(0, messages_total + $1), updated_at = NOW()
			 WHERE account_id = $2 AND provider_label_id = $3`,
			d, accountID, lid,
		); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return missing, nil
}

func applyLabelsSlice(current, add, remove []string) []string {
	out := make([]string, 0, len(current)+len(add))
	for _, l := range current {
		if !slices.Contains(remove, l) && !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	for _, l := range add {
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out
}

// DeleteMessages removes messages and (via FK cascade) their label index rows.
func (t *Tokens) DeleteMessages(ctx context.Context, email string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	accountID, found, err := lookupAccountID(ctx, t.db, email)
	if err != nil || !found {
		return err
	}
	_, err = t.db.ExecContext(ctx,
		`DELETE FROM mail_messages WHERE account_id = $1 AND provider_message_id = ANY($2)`,
		accountID, ids,
	)
	return err
}

// CachedMessageIDs pages by immutable ID across all folders, including spam and trash.
func (t *Tokens) CachedMessageIDs(ctx context.Context, email, after string, limit int) ([]string, error) {
	rows, err := t.db.QueryContext(ctx, `
		SELECT provider_message_id FROM mail_messages
		WHERE account_id = (SELECT id FROM accounts WHERE email = $1)
		  AND provider_message_id > $2
		ORDER BY provider_message_id LIMIT $3`, email, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// InvalidateThreads forces a fresh thread read after a gap in provider history.
func (t *Tokens) InvalidateThreads(ctx context.Context, email string) error {
	_, err := t.db.ExecContext(ctx, `
		UPDATE mail_threads SET synced_at = NULL
		WHERE account_id = (SELECT id FROM accounts WHERE email = $1)
		  AND synced_at IS NOT NULL`, email)
	return err
}

func parseCursor(cursor string) (date int64, id string, ok bool) {
	rawDate, msgID, found := strings.Cut(cursor, ":")
	if !found || msgID == "" {
		return 0, "", false
	}
	d, err := strconv.ParseInt(rawDate, 10, 64)
	if err != nil {
		return 0, "", false
	}
	return d, msgID, true
}

func formatCursor(date int64, id string) string {
	return fmt.Sprintf("%d:%s", date, id)
}

// QueryMessages returns a keyset-paginated slice of cached messages for a label
// (or All Mail excluding TRASH/SPAM when labelID is empty).
func (t *Tokens) QueryMessages(ctx context.Context, email, labelID, cursor string, limit int) ([]MailMessage, string, error) {
	if limit <= 0 {
		limit = 30
	}
	accountID, found, err := lookupAccountID(ctx, t.db, email)
	if err != nil || !found {
		return []MailMessage{}, "", err
	}
	cDate, cID, hasCursor := parseCursor(cursor)

	var (
		query strings.Builder
		args  []any
	)
	nextArg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}

	if labelID != "" {
		pAcc := nextArg(accountID)
		pLbl := nextArg(labelID)
		query.WriteString(`SELECT m.provider_message_id, m.provider_thread_id, m.from_addr, m.to_addr, m.subject, m.date_header, m.snippet, m.internal_at, m.label_ids::text
			FROM mail_message_labels l
			JOIN mail_messages m ON m.id = l.message_id
			WHERE l.account_id = ` + pAcc + ` AND l.provider_label_id = ` + pLbl)
		if hasCursor {
			pDate := nextArg(time.UnixMilli(cDate).UTC())
			pID := nextArg(cID)
			query.WriteString(` AND (l.internal_at < ` + pDate + ` OR (l.internal_at = ` + pDate + ` AND l.provider_message_id < ` + pID + `))`)
		}
		pLim := nextArg(limit + 1)
		query.WriteString(` ORDER BY l.internal_at DESC, l.provider_message_id DESC LIMIT ` + pLim)
	} else {
		pAcc := nextArg(accountID)
		query.WriteString(`SELECT m.provider_message_id, m.provider_thread_id, m.from_addr, m.to_addr, m.subject, m.date_header, m.snippet, m.internal_at, m.label_ids::text
			FROM mail_messages m
			WHERE m.account_id = ` + pAcc + `
			AND NOT EXISTS (
				SELECT 1 FROM mail_message_labels l
				WHERE l.message_id = m.id AND l.provider_label_id IN ('TRASH', 'SPAM')
			)`)
		if hasCursor {
			pDate := nextArg(time.UnixMilli(cDate).UTC())
			pID := nextArg(cID)
			query.WriteString(` AND (m.internal_at < ` + pDate + ` OR (m.internal_at = ` + pDate + ` AND m.provider_message_id < ` + pID + `))`)
		}
		pLim := nextArg(limit + 1)
		query.WriteString(` ORDER BY m.internal_at DESC, m.provider_message_id DESC LIMIT ` + pLim)
	}

	rows, err := t.db.QueryContext(ctx, query.String(), args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()

	out := make([]MailMessage, 0, min(limit, 32))
	for rows.Next() {
		var (
			m          MailMessage
			internalAt time.Time
			rawLabels  string
		)
		if err := rows.Scan(&m.ID, &m.ThreadID, &m.From, &m.To, &m.Subject, &m.Date, &m.Snippet, &internalAt, &rawLabels); err != nil {
			return nil, "", err
		}
		m.InternalDate = internalAt.UnixMilli()
		if err := json.Unmarshal([]byte(rawLabels), &m.LabelIDs); err != nil || m.LabelIDs == nil {
			m.LabelIDs = []string{}
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}

	nextCursor := ""
	if len(out) > limit {
		out = out[:limit]
		last := out[len(out)-1]
		nextCursor = formatCursor(last.InternalDate, last.ID)
	}
	return out, nextCursor, nil
}

// CountCachedMessages returns the number of cached messages matching labelID
// (or non-TRASH/SPAM messages when labelID is empty).
func (t *Tokens) CountCachedMessages(ctx context.Context, email, labelID string) (int64, error) {
	accountID, found, err := lookupAccountID(ctx, t.db, email)
	if err != nil || !found {
		return 0, err
	}
	var count int64
	if labelID != "" {
		err = t.db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM mail_message_labels WHERE account_id = $1 AND provider_label_id = $2`,
			accountID, labelID,
		).Scan(&count)
	} else {
		err = t.db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM mail_messages m
			 WHERE m.account_id = $1 AND NOT EXISTS (
				SELECT 1 FROM mail_message_labels l
				WHERE l.message_id = m.id AND l.provider_label_id IN ('TRASH', 'SPAM')
			 )`,
			accountID,
		).Scan(&count)
	}
	return count, err
}

// OldestCachedDate returns the oldest internal_at (unix millis) cached for labelID.
func (t *Tokens) OldestCachedDate(ctx context.Context, email, labelID string) (int64, error) {
	accountID, found, err := lookupAccountID(ctx, t.db, email)
	if err != nil || !found {
		return 0, err
	}
	var d sql.NullTime
	if labelID != "" {
		err = t.db.QueryRowContext(ctx,
			`SELECT MIN(internal_at) FROM mail_message_labels WHERE account_id = $1 AND provider_label_id = $2`,
			accountID, labelID,
		).Scan(&d)
	} else {
		err = t.db.QueryRowContext(ctx,
			`SELECT MIN(m.internal_at) FROM mail_messages m
			 WHERE m.account_id = $1 AND NOT EXISTS (
				SELECT 1 FROM mail_message_labels l
				WHERE l.message_id = m.id AND l.provider_label_id IN ('TRASH', 'SPAM')
			 )`,
			accountID,
		).Scan(&d)
	}
	if err != nil || !d.Valid {
		return 0, err
	}
	return d.Time.UnixMilli(), nil
}

// GetMessagesByIDs bulk-loads cached messages keyed by provider message ID.
func (t *Tokens) GetMessagesByIDs(ctx context.Context, email string, ids []string) (map[string]MailMessage, error) {
	out := make(map[string]MailMessage, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	accountID, found, err := lookupAccountID(ctx, t.db, email)
	if err != nil || !found {
		return out, err
	}

	rows, err := t.db.QueryContext(ctx,
		`SELECT provider_message_id, provider_thread_id, from_addr, to_addr, subject, date_header, snippet, internal_at, label_ids::text
		 FROM mail_messages
		 WHERE account_id = $1 AND provider_message_id = ANY($2)`,
		accountID, ids,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			m          MailMessage
			internalAt time.Time
			rawLabels  string
		)
		if err := rows.Scan(&m.ID, &m.ThreadID, &m.From, &m.To, &m.Subject, &m.Date, &m.Snippet, &internalAt, &rawLabels); err != nil {
			return nil, err
		}
		m.InternalDate = internalAt.UnixMilli()
		if err := json.Unmarshal([]byte(rawLabels), &m.LabelIDs); err != nil || m.LabelIDs == nil {
			m.LabelIDs = []string{}
		}
		out[m.ID] = m
	}
	return out, rows.Err()
}

// GetMessageBody returns the cached body JSONB for id if present and non-null.
func (t *Tokens) GetMessageBody(ctx context.Context, email, id string) (string, bool, error) {
	accountID, found, err := lookupAccountID(ctx, t.db, email)
	if err != nil || !found {
		return "", false, err
	}
	var body sql.NullString
	err = t.db.QueryRowContext(ctx,
		`SELECT body::text FROM mail_messages WHERE account_id = $1 AND provider_message_id = $2`,
		accountID, id,
	).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if !body.Valid {
		return "", false, nil
	}
	raw, err := t.sealer.openJSON(body.String, "body:"+email+"\x00"+id)
	return raw, err == nil, err
}

// SaveMessageBody stores body JSONB for a message, upserting metadata if absent.
func (t *Tokens) SaveMessageBody(ctx context.Context, email string, msg MailMessage) error {
	return t.UpsertMessages(ctx, email, []MailMessage{msg})
}

// QueryThreadIDs returns keyset-paginated provider thread IDs ordered by latest message date descending.
func (t *Tokens) QueryThreadIDs(ctx context.Context, email, labelID, cursor string, limit int, unreadOnly bool) ([]string, string, error) {
	if limit <= 0 {
		limit = 30
	}
	accountID, found, err := lookupAccountID(ctx, t.db, email)
	if err != nil || !found {
		return []string{}, "", err
	}
	cDate, cThreadID, hasCursor := parseCursor(cursor)

	var (
		query strings.Builder
		args  []any
	)
	nextArg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}

	query.WriteString(`SELECT thread_key, latest_at FROM (`)
	if labelID != "" {
		pAcc := nextArg(accountID)
		pLbl := nextArg(labelID)
		query.WriteString(`SELECT m.provider_thread_id AS thread_key, MAX(l.internal_at) AS latest_at
			FROM mail_message_labels l
			JOIN mail_messages m ON m.id = l.message_id
			WHERE l.account_id = ` + pAcc + ` AND l.provider_label_id = ` + pLbl)
		if unreadOnly && labelID != "UNREAD" {
			query.WriteString(` AND m.label_ids ? 'UNREAD'`)
		}
		query.WriteString(` GROUP BY m.provider_thread_id`)
	} else {
		pAcc := nextArg(accountID)
		query.WriteString(`SELECT m.provider_thread_id AS thread_key, MAX(m.internal_at) AS latest_at
			FROM mail_messages m
			WHERE m.account_id = ` + pAcc + `
			AND NOT EXISTS (
				SELECT 1 FROM mail_message_labels l
				WHERE l.message_id = m.id AND l.provider_label_id IN ('TRASH', 'SPAM')
			)`)
		if unreadOnly {
			query.WriteString(` AND m.label_ids ? 'UNREAD'`)
		}
		query.WriteString(` GROUP BY m.provider_thread_id`)
	}
	query.WriteString(`) t`)
	if hasCursor {
		pDate := nextArg(time.UnixMilli(cDate).UTC())
		pTID := nextArg(cThreadID)
		query.WriteString(` WHERE (latest_at < ` + pDate + ` OR (latest_at = ` + pDate + ` AND thread_key < ` + pTID + `))`)
	}
	pLim := nextArg(limit + 1)
	query.WriteString(` ORDER BY latest_at DESC, thread_key DESC LIMIT ` + pLim)

	rows, err := t.db.QueryContext(ctx, query.String(), args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()

	type threadKey struct {
		id       string
		latestAt time.Time
	}
	keys := make([]threadKey, 0, min(limit+1, 32))
	for rows.Next() {
		var k threadKey
		if err := rows.Scan(&k.id, &k.latestAt); err != nil {
			return nil, "", err
		}
		keys = append(keys, k)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}

	nextCursor := ""
	if len(keys) > limit {
		keys = keys[:limit]
		last := keys[len(keys)-1]
		nextCursor = formatCursor(last.latestAt.UnixMilli(), last.id)
	}
	ids := make([]string, len(keys))
	for i, k := range keys {
		ids[i] = k.id
	}
	return ids, nextCursor, nil
}

// GetMessagesByThreads loads all cached messages belonging to threadIDs ordered oldest -> newest.
func (t *Tokens) GetMessagesByThreads(ctx context.Context, email string, threadIDs []string) (map[string][]MailMessage, error) {
	return t.getMessagesByThreads(ctx, email, threadIDs, true)
}

// Thread summaries only need envelope fields. Skip large encrypted bodies.
func (t *Tokens) GetThreadHeaders(ctx context.Context, email string, threadIDs []string) (map[string][]MailMessage, error) {
	return t.getMessagesByThreads(ctx, email, threadIDs, false)
}

func (t *Tokens) getMessagesByThreads(ctx context.Context, email string, threadIDs []string, includeBody bool) (map[string][]MailMessage, error) {
	out := make(map[string][]MailMessage, len(threadIDs))
	if len(threadIDs) == 0 {
		return out, nil
	}
	accountID, found, err := lookupAccountID(ctx, t.db, email)
	if err != nil || !found {
		return out, err
	}

	bodyColumn := "NULL::text"
	if includeBody {
		bodyColumn = "body::text"
	}
	rows, err := t.db.QueryContext(ctx,
		`SELECT provider_message_id, provider_thread_id, from_addr, to_addr, subject, date_header, snippet, internal_at, label_ids::text, `+bodyColumn+`
		 FROM mail_messages
		 WHERE account_id = $1 AND provider_thread_id = ANY($2)
		 ORDER BY internal_at ASC, provider_message_id ASC`,
		accountID, threadIDs,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			m          MailMessage
			internalAt time.Time
			rawLabels  string
			body       sql.NullString
		)
		if err := rows.Scan(&m.ID, &m.ThreadID, &m.From, &m.To, &m.Subject, &m.Date, &m.Snippet, &internalAt, &rawLabels, &body); err != nil {
			return nil, err
		}
		m.InternalDate = internalAt.UnixMilli()
		if body.Valid {
			m.BodyJSON, err = t.sealer.openJSON(body.String, "body:"+email+"\x00"+m.ID)
			if err != nil {
				return nil, err
			}
		}
		if err := json.Unmarshal([]byte(rawLabels), &m.LabelIDs); err != nil || m.LabelIDs == nil {
			m.LabelIDs = []string{}
		}
		out[m.ThreadID] = append(out[m.ThreadID], m)
	}
	return out, rows.Err()
}

// GetThreadMessages loads all cached messages in a single thread ordered oldest -> newest.
func (t *Tokens) GetThreadMessages(ctx context.Context, email, threadID string) ([]MailMessage, error) {
	m, err := t.GetMessagesByThreads(ctx, email, []string{threadID})
	if err != nil {
		return nil, err
	}
	return m[threadID], nil
}

// IsThreadSynced reports whether a full upstream thread fetch has been persisted for threadID.
func (t *Tokens) IsThreadSynced(ctx context.Context, email, threadID string) (bool, error) {
	accountID, found, err := lookupAccountID(ctx, t.db, email)
	if err != nil || !found {
		return false, err
	}
	var synced bool
	err = t.db.QueryRowContext(ctx,
		`SELECT synced_at IS NOT NULL FROM mail_threads
		 WHERE account_id = $1 AND provider_thread_id = $2`,
		accountID, threadID,
	).Scan(&synced)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return synced, nil
}

// MarkThreadSynced records that threadID has been fully fetched from upstream.
func (t *Tokens) MarkThreadSynced(ctx context.Context, email, threadID string, ts int64) error {
	accountID, err := ensureAccountID(ctx, t.db, email)
	if err != nil {
		return err
	}
	syncedAt := time.Unix(ts, 0).UTC()
	_, err = t.db.ExecContext(ctx,
		`INSERT INTO mail_threads (account_id, provider_thread_id, synced_at, updated_at)
		 VALUES ($1, $2, $3, NOW())
		 ON CONFLICT (account_id, provider_thread_id) DO UPDATE SET
		     synced_at = EXCLUDED.synced_at,
		     updated_at = NOW()`,
		accountID, threadID, syncedAt,
	)
	return err
}

// DeleteAccount removes an account, cascading its OAuth token and cached mail.
func (t *Tokens) DeleteAccount(ctx context.Context, email string) error {
	_, err := t.db.ExecContext(ctx, `DELETE FROM accounts WHERE email = $1`, email)
	return err
}

// CountLabelStats returns [total, unread] counts per provider label ID from cached messages.
func (t *Tokens) CountLabelStats(ctx context.Context, email string) (map[string][2]int64, error) {
	accountID, found, err := lookupAccountID(ctx, t.db, email)
	out := make(map[string][2]int64)
	if err != nil || !found {
		return out, err
	}
	rows, err := t.db.QueryContext(ctx,
		`SELECT l.provider_label_id,
		        COUNT(*),
		        COUNT(*) FILTER (WHERE m.label_ids ? 'UNREAD')
		 FROM mail_message_labels l
		 JOIN mail_messages m ON m.id = l.message_id
		 WHERE l.account_id = $1
		 GROUP BY l.provider_label_id`,
		accountID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			lid           string
			total, unread int64
		)
		if err := rows.Scan(&lid, &total, &unread); err != nil {
			return nil, err
		}
		out[lid] = [2]int64{total, unread}
	}
	return out, rows.Err()
}

// ReconcileFolderLabels removes labelID from any cached messages dated at or after sinceMs
// that are no longer present in keepIDs (used to mirror upstream moves/archives/deletes).
func (t *Tokens) ReconcileFolderLabels(ctx context.Context, email, labelID string, keepIDs []string, sinceMs int64) error {
	accountID, found, err := lookupAccountID(ctx, t.db, email)
	if err != nil || !found {
		return err
	}
	if keepIDs == nil {
		keepIDs = []string{}
	}
	sinceAt := time.UnixMilli(sinceMs).UTC()
	_, err = t.db.ExecContext(ctx,
		`WITH removed AS (
			DELETE FROM mail_message_labels
			WHERE account_id = $1
			  AND provider_label_id = $2
			  AND internal_at >= $3
			  AND NOT (provider_message_id = ANY($4))
			RETURNING message_id
		)
		UPDATE mail_messages m
		SET label_ids = m.label_ids - $2::text,
		    updated_at = NOW()
		FROM removed r
		WHERE m.id = r.message_id`,
		accountID, labelID, sinceAt, keepIDs,
	)
	return err
}

// GetAccountMetadata returns the JSONB metadata map for email.
func (t *Tokens) GetAccountMetadata(ctx context.Context, email string) (map[string]any, error) {
	var raw string
	err := t.db.QueryRowContext(ctx,
		`SELECT metadata::text FROM accounts WHERE email = $1`, email,
	).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := make(map[string]any)
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// MergeAccountMetadata merges patch into accounts.metadata JSONB for email.
func (t *Tokens) MergeAccountMetadata(ctx context.Context, email string, patch map[string]any) error {
	if patch == nil {
		return nil
	}
	raw, err := json.Marshal(patch)
	if err != nil {
		return err
	}
	_, err = t.db.ExecContext(ctx,
		`INSERT INTO accounts (email, metadata, updated_at)
		 VALUES ($1, $2::jsonb, NOW())
		 ON CONFLICT (email) DO UPDATE SET
		     metadata = accounts.metadata || EXCLUDED.metadata,
		     updated_at = NOW()`,
		email, string(raw),
	)
	return err
}

// GetThreadAIInsights returns cached ai_insights JSONB for a thread.
func (t *Tokens) GetThreadAIInsights(ctx context.Context, email, threadID string) (string, error) {
	accountID, found, err := lookupAccountID(ctx, t.db, email)
	if err != nil || !found {
		return "{}", err
	}
	var raw string
	err = t.db.QueryRowContext(ctx,
		`SELECT ai_insights::text FROM mail_threads
		 WHERE account_id = $1 AND provider_thread_id = $2`,
		accountID, threadID,
	).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "{}", nil
	}
	if err != nil || raw == "{}" {
		return raw, err
	}
	return t.sealer.openJSON(raw, "insights:"+email+"\x00"+threadID)
}

// SaveThreadAIInsights stores ai_insights JSONB for a thread (creating the row if absent).
func (t *Tokens) SaveThreadAIInsights(ctx context.Context, email, threadID, insightsJSON string) error {
	accountID, err := ensureAccountID(ctx, t.db, email)
	if err != nil {
		return err
	}
	if strings.TrimSpace(insightsJSON) == "" {
		insightsJSON = "{}"
	}
	if insightsJSON != "{}" {
		insightsJSON, err = t.sealer.sealJSON(insightsJSON, "insights:"+email+"\x00"+threadID)
		if err != nil {
			return err
		}
	}
	_, err = t.db.ExecContext(ctx,
		`INSERT INTO mail_threads (account_id, provider_thread_id, ai_insights, updated_at)
		 VALUES ($1, $2, $3::jsonb, NOW())
		 ON CONFLICT (account_id, provider_thread_id) DO UPDATE SET
		     ai_insights = EXCLUDED.ai_insights,
		     updated_at = NOW()`,
		accountID, threadID, insightsJSON,
	)
	return err
}

// ContactSuggestion represents an autocompleted recipient extracted from cached mail history.
type ContactSuggestion struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// SuggestContacts returns ranked unique contacts seen in recent messages for emails.
func (t *Tokens) SuggestContacts(ctx context.Context, emails []string, query string, limit int) ([]ContactSuggestion, error) {
	if len(emails) == 0 {
		return []ContactSuggestion{}, nil
	}
	if limit <= 0 || limit > 25 {
		limit = 8
	}
	rows, err := t.db.QueryContext(ctx,
		`SELECT m.from_addr, m.to_addr
		 FROM mail_messages m
		 JOIN accounts a ON a.id = m.account_id
		 WHERE a.email = ANY($1)
		 ORDER BY m.internal_at DESC
		 LIMIT 1500`,
		emails,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type entry struct {
		name  string
		email string
		count int
	}
	seen := make(map[string]*entry)

	// Prioritize saved Google Contacts over ad-hoc correspondents.
	if cRows, cErr := t.db.QueryContext(ctx,
		`SELECT c.name, c.email
		 FROM contacts c
		 JOIN accounts a ON a.id = c.account_id
		 WHERE a.email = ANY($1) AND c.email <> ''
		 LIMIT 2000`,
		emails,
	); cErr == nil {
		for cRows.Next() {
			var name, addr string
			if err := cRows.Scan(&name, &addr); err != nil {
				continue
			}
			addr = strings.TrimSpace(addr)
			if addr == "" || !strings.Contains(addr, "@") {
				continue
			}
			key := strings.ToLower(addr)
			if e, ok := seen[key]; ok {
				e.count += 5
				if e.name == "" && name != "" {
					e.name = name
				}
			} else {
				seen[key] = &entry{name: strings.TrimSpace(name), email: addr, count: 5}
			}
		}
		_ = cRows.Close()
	}

	addAddr := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		addrs, err := mail.ParseAddressList(raw)
		if err != nil {
			if a, err2 := mail.ParseAddress(raw); err2 == nil {
				addrs = []*mail.Address{a}
			} else if strings.Contains(raw, "@") && !strings.ContainsAny(raw, " \t<>") {
				addrs = []*mail.Address{{Address: raw}}
			}
		}
		for _, a := range addrs {
			addr := strings.TrimSpace(a.Address)
			if addr == "" || !strings.Contains(addr, "@") {
				continue
			}
			key := strings.ToLower(addr)
			name := strings.TrimSpace(a.Name)
			if e, ok := seen[key]; ok {
				e.count++
				if e.name == "" && name != "" {
					e.name = name
				}
			} else {
				seen[key] = &entry{name: name, email: addr, count: 1}
			}
		}
	}

	for rows.Next() {
		var fromAddr, toAddr string
		if err := rows.Scan(&fromAddr, &toAddr); err != nil {
			return nil, err
		}
		addAddr(fromAddr)
		addAddr(toAddr)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	q := strings.ToLower(strings.TrimSpace(query))
	type scored struct {
		c     ContactSuggestion
		score int
		count int
	}
	matches := make([]scored, 0, len(seen))
	for key, e := range seen {
		nameLower := strings.ToLower(e.name)
		sc := 0
		if q == "" {
			sc = 1
		} else if strings.HasPrefix(key, q) || strings.HasPrefix(nameLower, q) {
			sc = 3
		} else if strings.Contains(key, q) || strings.Contains(nameLower, q) {
			sc = 2
		} else {
			continue
		}
		matches = append(matches, scored{
			c:     ContactSuggestion{Name: e.name, Email: e.email},
			score: sc,
			count: e.count,
		})
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		if matches[i].count != matches[j].count {
			return matches[i].count > matches[j].count
		}
		return strings.ToLower(matches[i].c.Email) < strings.ToLower(matches[j].c.Email)
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	out := make([]ContactSuggestion, len(matches))
	for i, m := range matches {
		out[i] = m.c
	}
	return out, nil
}

// ApplyThreadLabelDelta applies add/remove label changes to every cached message in threadID.
func (t *Tokens) ApplyThreadLabelDelta(ctx context.Context, email, threadID string, add, remove []string) error {
	msgs, err := t.GetThreadMessages(ctx, email, threadID)
	if err != nil {
		return err
	}
	if len(msgs) == 0 {
		return nil
	}
	ids := make([]string, len(msgs))
	for i, m := range msgs {
		ids[i] = m.ID
	}
	_, err = t.ApplyLabelDelta(ctx, email, ids, add, remove)
	return err
}
