package store

import (
	"context"
	"strings"
	"time"
)

// CalendarEvent represents a cached calendar event row.
type CalendarEvent struct {
	ID            string // provider_event_id
	Account       string
	CalendarID    string
	Summary       string
	Description   string
	Location      string
	StartAt       time.Time
	EndAt         time.Time
	AllDay        bool
	Status        string
	HTMLLink      string
	HangoutLink   string
	AttendeesJSON string
}

// Contact represents a cached Google Contact row.
type Contact struct {
	ID           string // provider_contact_id (e.g. "people/c123")
	Account      string
	Name         string
	Email        string
	Phone        string
	Organization string
	PhotoURL     string
}

// ReplaceCalendarEvents atomically replaces all cached calendar events for email.
func (t *Tokens) ReplaceCalendarEvents(ctx context.Context, email string, events []CalendarEvent) error {
	tx, err := t.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	accountID, err := ensureAccountID(ctx, tx, email)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM calendar_events WHERE account_id = $1`, accountID); err != nil {
		return err
	}
	for _, ev := range events {
		if err := upsertCalendarEventTx(ctx, tx, accountID, ev); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// UpsertCalendarEvent inserts or updates a single calendar event for email.
func (t *Tokens) UpsertCalendarEvent(ctx context.Context, email string, ev CalendarEvent) error {
	accountID, err := ensureAccountID(ctx, t.db, email)
	if err != nil {
		return err
	}
	return upsertCalendarEventTx(ctx, t.db, accountID, ev)
}

func upsertCalendarEventTx(ctx context.Context, q querier, accountID string, ev CalendarEvent) error {
	calID := ev.CalendarID
	if calID == "" {
		calID = "primary"
	}
	att := strings.TrimSpace(ev.AttendeesJSON)
	if att == "" {
		att = "[]"
	}
	status := ev.Status
	if status == "" {
		status = "confirmed"
	}
	_, err := q.ExecContext(ctx,
		`INSERT INTO calendar_events (
			account_id, provider_event_id, calendar_id, summary, description, location,
			start_at, end_at, all_day, status, html_link, hangout_link, attendees, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13::jsonb, NOW())
		ON CONFLICT (account_id, provider_event_id) DO UPDATE SET
			calendar_id = EXCLUDED.calendar_id,
			summary = EXCLUDED.summary,
			description = EXCLUDED.description,
			location = EXCLUDED.location,
			start_at = EXCLUDED.start_at,
			end_at = EXCLUDED.end_at,
			all_day = EXCLUDED.all_day,
			status = EXCLUDED.status,
			html_link = EXCLUDED.html_link,
			hangout_link = EXCLUDED.hangout_link,
			attendees = EXCLUDED.attendees,
			updated_at = NOW()`,
		accountID, ev.ID, calID, ev.Summary, ev.Description, ev.Location,
		ev.StartAt.UTC(), ev.EndAt.UTC(), ev.AllDay, status, ev.HTMLLink, ev.HangoutLink, att,
	)
	return err
}

// DeleteCalendarEvent deletes a single cached calendar event for email.
func (t *Tokens) DeleteCalendarEvent(ctx context.Context, email, providerEventID string) error {
	accountID, found, err := lookupAccountID(ctx, t.db, email)
	if err != nil || !found {
		return err
	}
	_, err = t.db.ExecContext(ctx,
		`DELETE FROM calendar_events WHERE account_id = $1 AND provider_event_id = $2`,
		accountID, providerEventID,
	)
	return err
}

// ListCalendarEvents returns cached calendar events across emails ordered by start_at ASC.
func (t *Tokens) ListCalendarEvents(ctx context.Context, emails []string, from, to time.Time, limit int) ([]CalendarEvent, error) {
	if len(emails) == 0 {
		return []CalendarEvent{}, nil
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := t.db.QueryContext(ctx,
		`SELECT e.provider_event_id, a.email, e.calendar_id, e.summary, e.description, e.location,
		        e.start_at, e.end_at, e.all_day, e.status, e.html_link, e.hangout_link, e.attendees::text
		 FROM calendar_events e
		 JOIN accounts a ON a.id = e.account_id
		 WHERE a.email = ANY($1)
		   AND e.end_at >= $2
		   AND e.start_at <= $3
		 ORDER BY e.start_at ASC, e.provider_event_id ASC
		 LIMIT $4`,
		emails, from.UTC(), to.UTC(), limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []CalendarEvent{}
	for rows.Next() {
		var ev CalendarEvent
		if err := rows.Scan(
			&ev.ID, &ev.Account, &ev.CalendarID, &ev.Summary, &ev.Description, &ev.Location,
			&ev.StartAt, &ev.EndAt, &ev.AllDay, &ev.Status, &ev.HTMLLink, &ev.HangoutLink, &ev.AttendeesJSON,
		); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// CountCalendarEvents returns the number of cached events for email.
func (t *Tokens) CountCalendarEvents(ctx context.Context, email string) (int64, error) {
	accountID, found, err := lookupAccountID(ctx, t.db, email)
	if err != nil || !found {
		return 0, err
	}
	var count int64
	err = t.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM calendar_events WHERE account_id = $1`, accountID).Scan(&count)
	return count, err
}

// ReplaceContacts atomically replaces all cached contacts for email.
func (t *Tokens) ReplaceContacts(ctx context.Context, email string, contacts []Contact) error {
	tx, err := t.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	accountID, err := ensureAccountID(ctx, tx, email)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM contacts WHERE account_id = $1`, accountID); err != nil {
		return err
	}
	for _, c := range contacts {
		if err := upsertContactTx(ctx, tx, accountID, c); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// UpsertContact inserts or updates a single contact for email.
func (t *Tokens) UpsertContact(ctx context.Context, email string, c Contact) error {
	accountID, err := ensureAccountID(ctx, t.db, email)
	if err != nil {
		return err
	}
	return upsertContactTx(ctx, t.db, accountID, c)
}

func upsertContactTx(ctx context.Context, q querier, accountID string, c Contact) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO contacts (
			account_id, provider_contact_id, name, email, phone, organization, photo_url, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
		ON CONFLICT (account_id, provider_contact_id) DO UPDATE SET
			name = EXCLUDED.name,
			email = EXCLUDED.email,
			phone = EXCLUDED.phone,
			organization = EXCLUDED.organization,
			photo_url = EXCLUDED.photo_url,
			updated_at = NOW()`,
		accountID, c.ID, c.Name, c.Email, c.Phone, c.Organization, c.PhotoURL,
	)
	return err
}

// DeleteContact deletes a single cached contact for email.
func (t *Tokens) DeleteContact(ctx context.Context, email, providerContactID string) error {
	accountID, found, err := lookupAccountID(ctx, t.db, email)
	if err != nil || !found {
		return err
	}
	_, err = t.db.ExecContext(ctx,
		`DELETE FROM contacts WHERE account_id = $1 AND provider_contact_id = $2`,
		accountID, providerContactID,
	)
	return err
}

// ListContacts returns cached contacts across emails matching query, ordered by name ASC.
func (t *Tokens) ListContacts(ctx context.Context, emails []string, query string, limit int) ([]Contact, error) {
	if len(emails) == 0 {
		return []Contact{}, nil
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	q := strings.TrimSpace(query)
	pattern := "%" + q + "%"
	rows, err := t.db.QueryContext(ctx,
		`SELECT c.provider_contact_id, a.email, c.name, c.email, c.phone, c.organization, c.photo_url
		 FROM contacts c
		 JOIN accounts a ON a.id = c.account_id
		 WHERE a.email = ANY($1)
		   AND ($2 = '' OR c.name ILIKE $3 OR c.email ILIKE $3 OR c.phone ILIKE $3 OR c.organization ILIKE $3)
		 ORDER BY LOWER(COALESCE(NULLIF(c.name, ''), c.email)) ASC, c.provider_contact_id ASC
		 LIMIT $4`,
		emails, q, pattern, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Contact{}
	for rows.Next() {
		var c Contact
		if err := rows.Scan(&c.ID, &c.Account, &c.Name, &c.Email, &c.Phone, &c.Organization, &c.PhotoURL); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CountContacts returns the number of cached contacts for email.
func (t *Tokens) CountContacts(ctx context.Context, email string) (int64, error) {
	accountID, found, err := lookupAccountID(ctx, t.db, email)
	if err != nil || !found {
		return 0, err
	}
	var count int64
	err = t.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM contacts WHERE account_id = $1`, accountID).Scan(&count)
	return count, err
}
