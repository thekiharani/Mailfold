package gsvc

import (
	"context"
	"fmt"
	"strings"
	"time"

	"golang.org/x/oauth2"
	calendar "google.golang.org/api/calendar/v3"
	"google.golang.org/api/option"
)

type EventAttendee struct {
	Email          string `json:"email"`
	Name           string `json:"name,omitempty"`
	ResponseStatus string `json:"response_status,omitempty"`
}

type Event struct {
	ID          string          `json:"id"`
	Account     string          `json:"account,omitempty"`
	Summary     string          `json:"summary,omitzero"`
	Description string          `json:"description,omitzero"`
	Location    string          `json:"location,omitzero"`
	Start       string          `json:"start,omitzero"`
	End         string          `json:"end,omitzero"`
	AllDay      bool            `json:"all_day,omitempty"`
	Status      string          `json:"status,omitzero"`
	HTMLLink    string          `json:"html_link,omitzero"`
	HangoutLink string          `json:"hangout_link,omitzero"`
	Attendees   []EventAttendee `json:"attendees,omitempty"`
}

type EventPage struct {
	NextPageToken string
	Events        []Event
}

type CreateEventInput struct {
	Summary     string   `json:"summary"`
	Description string   `json:"description"`
	Location    string   `json:"location"`
	Start       string   `json:"start"` // RFC3339 or YYYY-MM-DD (all-day)
	End         string   `json:"end"`   // RFC3339 or YYYY-MM-DD (all-day)
	AllDay      bool     `json:"all_day"`
	Attendees   []string `json:"attendees"`
}

// ListUpcomingEvents lists upcoming events from the primary calendar.
func ListUpcomingEvents(ctx context.Context, ts oauth2.TokenSource, limit int64, pageToken string) (*EventPage, error) {
	svc, err := calendar.NewService(ctx, option.WithHTTPClient(httpClient(ts)))
	if err != nil {
		return nil, err
	}

	call := svc.Events.List("primary").
		TimeMin(time.Now().UTC().Format(time.RFC3339)).
		MaxResults(limit).
		SingleEvents(true).
		OrderBy("startTime").
		Context(ctx)
	if pageToken != "" {
		call = call.PageToken(pageToken)
	}
	res, err := call.Do()
	if err != nil {
		return nil, err
	}

	events := make([]Event, 0, len(res.Items))
	for _, e := range res.Items {
		events = append(events, toEvent(e))
	}
	return &EventPage{NextPageToken: res.NextPageToken, Events: events}, nil
}

// ListEventsRange fetches up to 500 expanded single events between timeMin and timeMax.
func ListEventsRange(ctx context.Context, ts oauth2.TokenSource, timeMin, timeMax time.Time) ([]Event, error) {
	svc, err := calendar.NewService(ctx, option.WithHTTPClient(httpClient(ts)))
	if err != nil {
		return nil, err
	}

	out := make([]Event, 0, 64)
	pageToken := ""
	for len(out) < 500 {
		call := svc.Events.List("primary").
			TimeMin(timeMin.UTC().Format(time.RFC3339)).
			TimeMax(timeMax.UTC().Format(time.RFC3339)).
			MaxResults(250).
			SingleEvents(true).
			OrderBy("startTime").
			Context(ctx)
		if pageToken != "" {
			call = call.PageToken(pageToken)
		}
		res, err := call.Do()
		if err != nil {
			return nil, err
		}
		for _, e := range res.Items {
			if e.Status == "cancelled" {
				continue
			}
			out = append(out, toEvent(e))
			if len(out) >= 500 {
				break
			}
		}
		if res.NextPageToken == "" {
			break
		}
		pageToken = res.NextPageToken
	}
	return out, nil
}

// CreateEvent creates a new event on the primary Google Calendar.
func CreateEvent(ctx context.Context, ts oauth2.TokenSource, in CreateEventInput) (*Event, error) {
	if strings.TrimSpace(in.Summary) == "" {
		return nil, fmt.Errorf("event summary is required")
	}
	svc, err := calendar.NewService(ctx, option.WithHTTPClient(httpClient(ts)))
	if err != nil {
		return nil, err
	}

	ev := &calendar.Event{
		Summary:     strings.TrimSpace(in.Summary),
		Description: strings.TrimSpace(in.Description),
		Location:    strings.TrimSpace(in.Location),
	}
	if in.AllDay {
		startDate := strings.TrimSpace(in.Start)
		endDate := strings.TrimSpace(in.End)
		if len(startDate) >= 10 {
			startDate = startDate[:10]
		}
		if endDate == "" {
			if t, err := time.Parse("2006-01-02", startDate); err == nil {
				endDate = t.AddDate(0, 0, 1).Format("2006-01-02")
			} else {
				endDate = startDate
			}
		} else if len(endDate) >= 10 {
			endDate = endDate[:10]
		}
		ev.Start = &calendar.EventDateTime{Date: startDate}
		ev.End = &calendar.EventDateTime{Date: endDate}
	} else {
		st, err := time.Parse(time.RFC3339, strings.TrimSpace(in.Start))
		if err != nil {
			return nil, fmt.Errorf("invalid start time: %w", err)
		}
		et := st.Add(time.Hour)
		if strings.TrimSpace(in.End) != "" {
			parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(in.End))
			if err != nil {
				return nil, fmt.Errorf("invalid end time: %w", err)
			}
			et = parsed
		}
		ev.Start = &calendar.EventDateTime{DateTime: st.UTC().Format(time.RFC3339)}
		ev.End = &calendar.EventDateTime{DateTime: et.UTC().Format(time.RFC3339)}
	}

	for _, addr := range in.Attendees {
		if a := strings.TrimSpace(addr); a != "" {
			ev.Attendees = append(ev.Attendees, &calendar.EventAttendee{Email: a})
		}
	}

	created, err := svc.Events.Insert("primary", ev).Context(ctx).Do()
	if err != nil {
		return nil, err
	}
	res := toEvent(created)
	return &res, nil
}

// DeleteEvent deletes an event from the primary Google Calendar.
func DeleteEvent(ctx context.Context, ts oauth2.TokenSource, eventID string) error {
	svc, err := calendar.NewService(ctx, option.WithHTTPClient(httpClient(ts)))
	if err != nil {
		return err
	}
	return svc.Events.Delete("primary", eventID).Context(ctx).Do()
}

func toEvent(e *calendar.Event) Event {
	allDay := e.Start != nil && e.Start.DateTime == "" && e.Start.Date != ""
	var attendees []EventAttendee
	for _, a := range e.Attendees {
		if a == nil || a.Email == "" {
			continue
		}
		attendees = append(attendees, EventAttendee{
			Email:          a.Email,
			Name:           a.DisplayName,
			ResponseStatus: a.ResponseStatus,
		})
	}
	return Event{
		ID:          e.Id,
		Summary:     e.Summary,
		Description: e.Description,
		Location:    e.Location,
		Start:       eventTime(e.Start),
		End:         eventTime(e.End),
		AllDay:      allDay,
		Status:      e.Status,
		HTMLLink:    e.HtmlLink,
		HangoutLink: e.HangoutLink,
		Attendees:   attendees,
	}
}

func eventTime(t *calendar.EventDateTime) string {
	if t == nil {
		return ""
	}
	if t.DateTime != "" {
		return t.DateTime
	}
	return t.Date
}
