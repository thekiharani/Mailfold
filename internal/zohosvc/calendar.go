package zohosvc

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/thekiharani/Mailfold/internal/gsvc"
)

type zohoCalendarListResp struct {
	Calendars []struct {
		UID       string `json:"uid"`
		Name      string `json:"name"`
		IsDefault bool   `json:"isdefault"`
		Category  string `json:"category"`
	} `json:"calendars"`
}

type zohoEventDateTime struct {
	Start    string `json:"start"`
	End      string `json:"end"`
	Timezone string `json:"timezone,omitempty"`
}

type zohoEventAttendee struct {
	Email  string `json:"email"`
	Name   string `json:"name,omitempty"`
	Status string `json:"status,omitempty"`
}

type zohoCalendarEvent struct {
	UID         string              `json:"uid"`
	Title       string              `json:"title"`
	Description string              `json:"description"`
	Location    string              `json:"location"`
	Venue       string              `json:"venue"`
	IsAllDay    bool                `json:"isallday"`
	Status      string              `json:"status"`
	ETag        flexString          `json:"etag"`
	URL         string              `json:"url"`
	DateAndTime zohoEventDateTime   `json:"dateandtime"`
	Attendees   []zohoEventAttendee `json:"attendees"`
	ZMeeting    struct {
		JoinURL string `json:"joinurl"`
	} `json:"zmeeting"`
}

type zohoEventsResp struct {
	Events []zohoCalendarEvent `json:"events"`
}

func (c *Client) primaryCalendarUID(ctx context.Context, email string) (string, error) {
	c.mu.Lock()
	if uid := c.calUIDs[email]; uid != "" {
		c.mu.Unlock()
		return uid, nil
	}
	c.mu.Unlock()

	data, _, err := c.doCalendarRequest(ctx, email, http.MethodGet, "/api/v1/calendars", nil, nil)
	if err != nil {
		return "", err
	}
	var resp zohoCalendarListResp
	if err := json.Unmarshal(data, &resp); err != nil {
		return "", fmt.Errorf("zoho calendars decode: %w", err)
	}
	if len(resp.Calendars) == 0 {
		return "", fmt.Errorf("no Zoho calendars found for %s", email)
	}

	chosen := ""
	own := ""
	first := ""
	for _, cal := range resp.Calendars {
		uid := strings.TrimSpace(cal.UID)
		if uid == "" {
			continue
		}
		if cal.IsDefault {
			chosen = uid
			break
		}
		if own == "" && strings.EqualFold(cal.Category, "own") {
			own = uid
		}
		if first == "" {
			first = uid
		}
	}
	if chosen == "" {
		if own != "" {
			chosen = own
		} else {
			chosen = first
		}
	}
	if chosen == "" {
		return "", fmt.Errorf("no Zoho calendar UID found for %s", email)
	}

	c.mu.Lock()
	c.calUIDs[email] = chosen
	c.mu.Unlock()
	return chosen, nil
}

func parseZohoCalTime(raw, tz string, allDay bool) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", allDay
	}
	if allDay || len(s) == 8 {
		if t, err := time.Parse("20060102", s); err == nil {
			return t.Format("2006-01-02"), true
		}
		if len(s) >= 10 {
			if t, err := time.Parse("2006-01-02", s[:10]); err == nil {
				return t.Format("2006-01-02"), true
			}
		}
	}
	for _, layout := range []string{
		"20060102T150405Z",
		"20060102T150405-0700",
		"20060102T150405-07:00",
		time.RFC3339,
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC().Format(time.RFC3339), false
		}
	}
	loc := time.UTC
	if tz != "" {
		if l, err := time.LoadLocation(tz); err == nil {
			loc = l
		}
	}
	if t, err := time.ParseInLocation("20060102T150405", s, loc); err == nil {
		return t.UTC().Format(time.RFC3339), false
	}
	return s, allDay
}

func toGsvcEvent(email string, ev zohoCalendarEvent, id string) gsvc.Event {
	startStr, startAllDay := parseZohoCalTime(ev.DateAndTime.Start, ev.DateAndTime.Timezone, ev.IsAllDay)
	endStr, _ := parseZohoCalTime(ev.DateAndTime.End, ev.DateAndTime.Timezone, ev.IsAllDay || startAllDay)
	loc := strings.TrimSpace(ev.Location)
	if loc == "" {
		loc = strings.TrimSpace(ev.Venue)
	}
	var attendees []gsvc.EventAttendee
	for _, a := range ev.Attendees {
		addr := strings.TrimSpace(a.Email)
		if addr == "" {
			continue
		}
		attendees = append(attendees, gsvc.EventAttendee{
			Email:          addr,
			Name:           strings.TrimSpace(a.Name),
			ResponseStatus: strings.TrimSpace(a.Status),
		})
	}
	status := strings.TrimSpace(ev.Status)
	if status == "" {
		status = "confirmed"
	}
	return gsvc.Event{
		ID:          id,
		Account:     email,
		Summary:     html.UnescapeString(strings.TrimSpace(ev.Title)),
		Description: html.UnescapeString(strings.TrimSpace(ev.Description)),
		Location:    html.UnescapeString(loc),
		Start:       startStr,
		End:         endStr,
		AllDay:      ev.IsAllDay || startAllDay,
		Status:      status,
		HTMLLink:    strings.TrimSpace(ev.URL),
		HangoutLink: strings.TrimSpace(ev.ZMeeting.JoinURL),
		Attendees:   attendees,
	}
}

// ListEventsRange fetches up to 500 expanded single events from the user's primary Zoho Calendar,
// chunking [from, to] into <=30-day windows to satisfy Zoho Calendar API v1's 31-day limit.
func (c *Client) ListEventsRange(ctx context.Context, email string, from, to time.Time) ([]gsvc.Event, error) {
	calUID, err := c.primaryCalendarUID(ctx, email)
	if err != nil {
		return nil, err
	}

	startDay := time.Date(from.UTC().Year(), from.UTC().Month(), from.UTC().Day(), 0, 0, 0, 0, time.UTC)
	endDay := time.Date(to.UTC().Year(), to.UTC().Month(), to.UTC().Day(), 0, 0, 0, 0, time.UTC)
	if endDay.Before(startDay) {
		return []gsvc.Event{}, nil
	}

	type rawEntry struct {
		ev       zohoCalendarEvent
		rawStart string
	}
	seen := make(map[string]struct{})
	uidCounts := make(map[string]int)
	entries := make([]rawEntry, 0, 64)

	for cur := startDay; !cur.After(endDay) && len(entries) < 500; {
		chunkEnd := cur.AddDate(0, 0, 29)
		if chunkEnd.After(endDay) {
			chunkEnd = endDay
		}
		rangeJSON, err := json.Marshal(map[string]string{
			"start": cur.Format("20060102"),
			"end":   chunkEnd.Format("20060102"),
		})
		if err != nil {
			return nil, err
		}
		path := fmt.Sprintf(
			"/api/v1/calendars/%s/events?range=%s&byinstance=true",
			url.PathEscape(calUID),
			url.QueryEscape(string(rangeJSON)),
		)
		data, _, err := c.doCalendarRequest(ctx, email, http.MethodGet, path, nil, nil)
		if err != nil {
			return nil, err
		}
		var resp zohoEventsResp
		if err := json.Unmarshal(data, &resp); err != nil {
			return nil, fmt.Errorf("zoho events decode: %w", err)
		}
		for _, ev := range resp.Events {
			uid := strings.TrimSpace(ev.UID)
			if uid == "" || strings.EqualFold(ev.Status, "cancelled") {
				continue
			}
			rawStart := strings.TrimSpace(ev.DateAndTime.Start)
			key := uid + "|" + rawStart
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			uidCounts[uid]++
			entries = append(entries, rawEntry{ev: ev, rawStart: rawStart})
			if len(entries) >= 500 {
				break
			}
		}
		cur = chunkEnd.AddDate(0, 0, 1)
	}

	out := make([]gsvc.Event, 0, len(entries))
	for _, entry := range entries {
		uid := strings.TrimSpace(entry.ev.UID)
		id := uid
		if uidCounts[uid] > 1 && entry.rawStart != "" {
			id = uid + "#" + entry.rawStart
		}
		out = append(out, toGsvcEvent(email, entry.ev, id))
	}
	return out, nil
}

// CreateEvent creates a new event on the user's primary Zoho Calendar.
func (c *Client) CreateEvent(ctx context.Context, email string, in gsvc.CreateEventInput) (*gsvc.Event, error) {
	summary := strings.TrimSpace(in.Summary)
	if summary == "" {
		return nil, fmt.Errorf("event summary is required")
	}
	calUID, err := c.primaryCalendarUID(ctx, email)
	if err != nil {
		return nil, err
	}

	var dt zohoEventDateTime
	if in.AllDay {
		startStr := strings.TrimSpace(in.Start)
		if len(startStr) >= 10 {
			startStr = startStr[:10]
		}
		st, err := time.Parse("2006-01-02", startStr)
		if err != nil {
			return nil, fmt.Errorf("invalid all-day start date: %w", err)
		}
		et := st
		if endStr := strings.TrimSpace(in.End); endStr != "" {
			if len(endStr) >= 10 {
				endStr = endStr[:10]
			}
			parsed, err := time.Parse("2006-01-02", endStr)
			if err != nil {
				return nil, fmt.Errorf("invalid all-day end date: %w", err)
			}
			et = parsed
		}
		dt = zohoEventDateTime{
			Start:    st.Format("20060102"),
			End:      et.Format("20060102"),
			Timezone: "UTC",
		}
	} else {
		st, err := time.Parse(time.RFC3339, strings.TrimSpace(in.Start))
		if err != nil {
			return nil, fmt.Errorf("invalid start time: %w", err)
		}
		et := st.Add(time.Hour)
		if endStr := strings.TrimSpace(in.End); endStr != "" {
			parsed, err := time.Parse(time.RFC3339, endStr)
			if err != nil {
				return nil, fmt.Errorf("invalid end time: %w", err)
			}
			et = parsed
		}
		dt = zohoEventDateTime{
			Start:    st.UTC().Format("20060102T150405Z"),
			End:      et.UTC().Format("20060102T150405Z"),
			Timezone: "UTC",
		}
	}

	eventData := struct {
		Title       string              `json:"title"`
		Description string              `json:"description,omitempty"`
		Location    string              `json:"location,omitempty"`
		IsAllDay    bool                `json:"isallday"`
		DateAndTime zohoEventDateTime   `json:"dateandtime"`
		Attendees   []zohoEventAttendee `json:"attendees,omitempty"`
	}{
		Title:       summary,
		Description: strings.TrimSpace(in.Description),
		Location:    strings.TrimSpace(in.Location),
		IsAllDay:    in.AllDay,
		DateAndTime: dt,
	}
	for _, addr := range in.Attendees {
		if a := strings.TrimSpace(addr); a != "" {
			eventData.Attendees = append(eventData.Attendees, zohoEventAttendee{Email: a})
		}
	}

	raw, err := json.Marshal(eventData)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/api/v1/calendars/%s/events?eventdata=%s", url.PathEscape(calUID), url.QueryEscape(string(raw)))
	data, _, err := c.doCalendarRequest(ctx, email, http.MethodPost, path, nil, nil)
	if err != nil {
		return nil, err
	}

	var listResp zohoEventsResp
	if err := json.Unmarshal(data, &listResp); err == nil && len(listResp.Events) > 0 {
		ev := toGsvcEvent(email, listResp.Events[0], strings.TrimSpace(listResp.Events[0].UID))
		if ev.Summary == "" {
			ev.Summary = summary
		}
		return &ev, nil
	}
	var single zohoCalendarEvent
	if err := json.Unmarshal(data, &single); err == nil && strings.TrimSpace(single.UID) != "" {
		ev := toGsvcEvent(email, single, strings.TrimSpace(single.UID))
		if ev.Summary == "" {
			ev.Summary = summary
		}
		return &ev, nil
	}
	return nil, fmt.Errorf("zoho create event decode: unexpected response %s", strings.TrimSpace(string(data)))
}

// DeleteEvent removes an event from the user's primary Zoho Calendar.
func (c *Client) DeleteEvent(ctx context.Context, email, eventID string) error {
	baseUID, _, _ := strings.Cut(strings.TrimSpace(eventID), "#")
	if baseUID == "" {
		return fmt.Errorf("event id is required")
	}
	calUID, err := c.primaryCalendarUID(ctx, email)
	if err != nil {
		return err
	}

	eventPath := fmt.Sprintf("/api/v1/calendars/%s/events/%s", url.PathEscape(calUID), url.PathEscape(baseUID))
	var headers map[string]string
	if data, _, err := c.doCalendarRequest(ctx, email, http.MethodGet, eventPath, nil, nil); err == nil {
		var etag string
		var listResp zohoEventsResp
		if err := json.Unmarshal(data, &listResp); err == nil && len(listResp.Events) > 0 {
			etag = strings.TrimSpace(string(listResp.Events[0].ETag))
		}
		if etag == "" {
			var single zohoCalendarEvent
			if err := json.Unmarshal(data, &single); err == nil {
				etag = strings.TrimSpace(string(single.ETag))
			}
		}
		if etag != "" {
			headers = map[string]string{"etag": etag}
		}
	}

	_, _, err = c.doCalendarRequest(ctx, email, http.MethodDelete, eventPath, nil, headers)
	return err
}
