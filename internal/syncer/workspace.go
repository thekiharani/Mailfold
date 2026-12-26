package syncer

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"time"

	"github.com/thekiharani/Mailfold/internal/gsvc"
	"github.com/thekiharani/Mailfold/internal/store"
)

const workspaceSyncInterval = 5 * time.Minute

func parseEventTimes(ev gsvc.Event) (startAt, endAt time.Time) {
	if ev.AllDay {
		st, err := time.Parse("2006-01-02", ev.Start)
		if err != nil {
			st = time.Now().UTC()
		}
		et, err := time.Parse("2006-01-02", ev.End)
		if err != nil || !et.After(st) {
			et = st.Add(24 * time.Hour)
		}
		return st.UTC(), et.UTC()
	}
	st, err := time.Parse(time.RFC3339, ev.Start)
	if err != nil {
		st = time.Now().UTC()
	}
	et, err := time.Parse(time.RFC3339, ev.End)
	if err != nil || !et.After(st) {
		et = st.Add(time.Hour)
	}
	return st.UTC(), et.UTC()
}

func toStoreEvent(ev gsvc.Event) store.CalendarEvent {
	st, et := parseEventTimes(ev)
	attJSON := "[]"
	if len(ev.Attendees) > 0 {
		if raw, err := json.Marshal(ev.Attendees); err == nil {
			attJSON = string(raw)
		}
	}
	return store.CalendarEvent{
		ID:            ev.ID,
		Account:       ev.Account,
		CalendarID:    "primary",
		Summary:       ev.Summary,
		Description:   ev.Description,
		Location:      ev.Location,
		StartAt:       st,
		EndAt:         et,
		AllDay:        ev.AllDay,
		Status:        ev.Status,
		HTMLLink:      ev.HTMLLink,
		HangoutLink:   ev.HangoutLink,
		AttendeesJSON: attJSON,
	}
}

func fromStoreEvent(ev store.CalendarEvent) gsvc.Event {
	var attendees []gsvc.EventAttendee
	if ev.AttendeesJSON != "" && ev.AttendeesJSON != "[]" {
		_ = json.Unmarshal([]byte(ev.AttendeesJSON), &attendees)
	}
	startStr := ev.StartAt.UTC().Format(time.RFC3339)
	endStr := ev.EndAt.UTC().Format(time.RFC3339)
	if ev.AllDay {
		startStr = ev.StartAt.UTC().Format("2006-01-02")
		endStr = ev.EndAt.UTC().Format("2006-01-02")
	}
	return gsvc.Event{
		ID:          ev.ID,
		Account:     ev.Account,
		Summary:     ev.Summary,
		Description: ev.Description,
		Location:    ev.Location,
		Start:       startStr,
		End:         endStr,
		AllDay:      ev.AllDay,
		Status:      ev.Status,
		HTMLLink:    ev.HTMLLink,
		HangoutLink: ev.HangoutLink,
		Attendees:   attendees,
	}
}

func toStoreContact(c gsvc.Contact) store.Contact {
	return store.Contact{
		ID:           c.ID,
		Account:      c.Account,
		Name:         c.Name,
		Email:        c.Email,
		Phone:        c.Phone,
		Organization: c.Organization,
		PhotoURL:     c.PhotoURL,
	}
}

func fromStoreContact(c store.Contact) gsvc.Contact {
	return gsvc.Contact{
		ID:           c.ID,
		Account:      c.Account,
		Name:         c.Name,
		Email:        c.Email,
		Phone:        c.Phone,
		Organization: c.Organization,
		PhotoURL:     c.PhotoURL,
	}
}

func (s *Syncer) shouldSyncWorkspace(email string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.wsInFlight == nil {
		s.wsInFlight = make(map[string]bool)
		s.lastWSSync = make(map[string]time.Time)
	}
	if s.wsInFlight[email] {
		return false
	}
	if !s.lastWSSync[email].IsZero() && time.Since(s.lastWSSync[email]) < workspaceSyncInterval {
		return false
	}
	s.wsInFlight[email] = true
	return true
}

func (s *Syncer) finishWorkspaceSync(email string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.wsInFlight != nil {
		delete(s.wsInFlight, email)
	}
	if s.lastWSSync == nil {
		s.lastWSSync = make(map[string]time.Time)
	}
	s.lastWSSync[email] = time.Now()
}

// TriggerWorkspaceSync schedules a background Calendar + Contacts sync for a Google or Zoho account.
func (s *Syncer) TriggerWorkspaceSync(email string) {
	s.mu.Lock()
	ctx := s.baseCtx
	s.mu.Unlock()
	if !s.shouldSyncWorkspace(email) {
		return
	}
	go func() {
		defer s.finishWorkspaceSync(email)
		if err := s.SyncCalendar(ctx, email); err != nil {
			slog.Warn("workspace calendar sync failed", "email", email, "err", err)
		}
		if err := s.SyncContacts(ctx, email); err != nil {
			slog.Warn("workspace contacts sync failed", "email", email, "err", err)
		}
	}()
}

// SyncCalendar fetches [-7d, +90d] events from Google Calendar or Zoho Calendar into Postgres.
func (s *Syncer) SyncCalendar(ctx context.Context, email string) error {
	now := time.Now().UTC()
	from := now.AddDate(0, 0, -7)
	to := now.AddDate(0, 0, 90)
	acct := s.accountInfo(ctx, email)
	var (
		events []gsvc.Event
		err    error
	)
	if s.isZoho(acct) {
		if s.zoho == nil {
			return fmt.Errorf("zoho integration is not configured")
		}
		events, err = s.zoho.ListEventsRange(ctx, email, from, to)
	} else {
		ts, tsErr := s.tokens.Source(ctx, email)
		if tsErr != nil {
			return tsErr
		}
		events, err = gsvc.ListEventsRange(ctx, ts, from, to)
	}
	if err != nil {
		return err
	}
	rows := make([]store.CalendarEvent, len(events))
	for i, ev := range events {
		rows[i] = toStoreEvent(ev)
	}
	if err := s.store.ReplaceCalendarEvents(ctx, email, rows); err != nil {
		return err
	}
	s.hub.Publish(Event{Type: "calendar_changed", Account: email})
	return nil
}

// SyncContacts fetches contacts from Google People API or Zoho Contacts API into Postgres.
func (s *Syncer) SyncContacts(ctx context.Context, email string) error {
	acct := s.accountInfo(ctx, email)
	var (
		contacts []gsvc.Contact
		err      error
	)
	if s.isZoho(acct) {
		if s.zoho == nil {
			return fmt.Errorf("zoho integration is not configured")
		}
		contacts, err = s.zoho.ListAllContacts(ctx, email)
	} else {
		ts, tsErr := s.tokens.Source(ctx, email)
		if tsErr != nil {
			return tsErr
		}
		contacts, err = gsvc.ListAllContacts(ctx, ts)
	}
	if err != nil {
		return err
	}
	rows := make([]store.Contact, len(contacts))
	for i, c := range contacts {
		rows[i] = toStoreContact(c)
	}
	if err := s.store.ReplaceContacts(ctx, email, rows); err != nil {
		return err
	}
	s.hub.Publish(Event{Type: "contacts_changed", Account: email})
	return nil
}

// ListCalendarEvents serves cached calendar events from Postgres, hydrating on first visit.
func (s *Syncer) ListCalendarEvents(ctx context.Context, emails []string, from, to time.Time, limit int) ([]gsvc.Event, error) {
	for _, e := range emails {
		cnt, err := s.store.CountCalendarEvents(ctx, e)
		if err == nil && cnt == 0 {
			s.mu.Lock()
			neverSynced := s.lastWSSync == nil || s.lastWSSync[e].IsZero()
			s.mu.Unlock()
			if neverSynced {
				if err := s.SyncCalendar(ctx, e); err != nil {
					slog.Warn("initial calendar sync failed", "email", e, "err", err)
				}
			}
		}
	}
	rows, err := s.store.ListCalendarEvents(ctx, emails, from, to, limit)
	if err != nil {
		return nil, err
	}
	out := make([]gsvc.Event, len(rows))
	for i, r := range rows {
		out[i] = fromStoreEvent(r)
	}
	return out, nil
}

// CreateCalendarEvent creates an event in Google Calendar or Zoho Calendar and caches it immediately.
func (s *Syncer) CreateCalendarEvent(ctx context.Context, email string, in gsvc.CreateEventInput) (*gsvc.Event, error) {
	acct := s.accountInfo(ctx, email)
	var (
		ev  *gsvc.Event
		err error
	)
	if s.isZoho(acct) {
		if s.zoho == nil {
			return nil, fmt.Errorf("zoho integration is not configured")
		}
		ev, err = s.zoho.CreateEvent(ctx, email, in)
	} else {
		ts, tsErr := s.tokens.Source(ctx, email)
		if tsErr != nil {
			return nil, tsErr
		}
		ev, err = gsvc.CreateEvent(ctx, ts, in)
	}
	if err != nil {
		return nil, err
	}
	ev.Account = email
	if err := s.store.UpsertCalendarEvent(ctx, email, toStoreEvent(*ev)); err != nil {
		slog.Warn("failed to cache created event", "email", email, "err", err)
	}
	s.hub.Publish(Event{Type: "calendar_changed", Account: email})
	return ev, nil
}

// DeleteCalendarEvent deletes an event from Google Calendar or Zoho Calendar and Postgres.
func (s *Syncer) DeleteCalendarEvent(ctx context.Context, email, eventID string) error {
	acct := s.accountInfo(ctx, email)
	if s.isZoho(acct) {
		if s.zoho == nil {
			return fmt.Errorf("zoho integration is not configured")
		}
		if err := s.zoho.DeleteEvent(ctx, email, eventID); err != nil {
			return err
		}
	} else {
		ts, err := s.tokens.Source(ctx, email)
		if err != nil {
			return err
		}
		if err := gsvc.DeleteEvent(ctx, ts, eventID); err != nil {
			return err
		}
	}
	_ = s.store.DeleteCalendarEvent(ctx, email, eventID)
	s.hub.Publish(Event{Type: "calendar_changed", Account: email})
	return nil
}

// ListContacts serves cached contacts from Postgres, hydrating on first visit.
func (s *Syncer) ListContacts(ctx context.Context, emails []string, query string, limit int) ([]gsvc.Contact, error) {
	for _, e := range emails {
		cnt, err := s.store.CountContacts(ctx, e)
		if err == nil && cnt == 0 {
			s.mu.Lock()
			neverSynced := s.lastWSSync == nil || s.lastWSSync[e].IsZero()
			s.mu.Unlock()
			if neverSynced {
				if err := s.SyncContacts(ctx, e); err != nil {
					slog.Warn("initial contacts sync failed", "email", e, "err", err)
				}
			}
		}
	}
	rows, err := s.store.ListContacts(ctx, emails, query, limit)
	if err != nil {
		return nil, err
	}
	out := make([]gsvc.Contact, len(rows))
	for i, r := range rows {
		out[i] = fromStoreContact(r)
	}
	return out, nil
}

// CreateContact creates a contact in Google Contacts or Zoho Contacts and caches it immediately.
func (s *Syncer) CreateContact(ctx context.Context, email string, in gsvc.CreateContactInput) (*gsvc.Contact, error) {
	acct := s.accountInfo(ctx, email)
	var (
		c   *gsvc.Contact
		err error
	)
	if s.isZoho(acct) {
		if s.zoho == nil {
			return nil, fmt.Errorf("zoho integration is not configured")
		}
		c, err = s.zoho.CreateContact(ctx, email, in)
	} else {
		ts, tsErr := s.tokens.Source(ctx, email)
		if tsErr != nil {
			return nil, tsErr
		}
		c, err = gsvc.CreateContact(ctx, ts, in)
	}
	if err != nil {
		return nil, err
	}
	c.Account = email
	if err := s.store.UpsertContact(ctx, email, toStoreContact(*c)); err != nil {
		slog.Warn("failed to cache created contact", "email", email, "err", err)
	}
	s.hub.Publish(Event{Type: "contacts_changed", Account: email})
	return c, nil
}

// DeleteContact deletes a contact from Google Contacts or Zoho Contacts and Postgres.
func (s *Syncer) DeleteContact(ctx context.Context, email, resourceName string) error {
	acct := s.accountInfo(ctx, email)
	if s.isZoho(acct) {
		if s.zoho == nil {
			return fmt.Errorf("zoho integration is not configured")
		}
		if err := s.zoho.DeleteContact(ctx, email, resourceName); err != nil {
			return err
		}
	} else {
		ts, err := s.tokens.Source(ctx, email)
		if err != nil {
			return err
		}
		if err := gsvc.DeleteContact(ctx, ts, resourceName); err != nil {
			return err
		}
	}
	_ = s.store.DeleteContact(ctx, email, resourceName)
	s.hub.Publish(Event{Type: "contacts_changed", Account: email})
	return nil
}
