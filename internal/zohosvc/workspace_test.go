package zohosvc

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/thekiharani/Mailfold/internal/config"
	"github.com/thekiharani/Mailfold/internal/gsvc"
)

func TestZohoCalendarClient(t *testing.T) {
	rangeCalls := 0
	var createdEventData map[string]any
	var deletedETag string
	var deletedPath string
	var calListCalls int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/calendars":
			calListCalls++
			_ = json.NewEncoder(w).Encode(map[string]any{
				"calendars": []map[string]any{
					{"uid": "cal-group", "name": "Group", "isdefault": false, "category": "group"},
					{"uid": "cal-primary", "name": "Personal", "isdefault": true, "category": "own"},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/calendars/cal-primary/events":
			rangeCalls++
			if r.URL.Query().Get("byinstance") != "true" {
				t.Errorf("expected byinstance=true, got %q", r.URL.Query().Get("byinstance"))
			}
			var rng map[string]string
			if err := json.Unmarshal([]byte(r.URL.Query().Get("range")), &rng); err != nil {
				t.Fatalf("invalid range json: %v", err)
			}
			st, _ := time.Parse("20060102", rng["start"])
			et, _ := time.Parse("20060102", rng["end"])
			if et.Sub(st) > 30*24*time.Hour {
				t.Errorf("range chunk exceeded 31 days: %s -> %s", rng["start"], rng["end"])
			}
			switch rangeCalls {
			case 1:
				_ = json.NewEncoder(w).Encode(map[string]any{
					"events": []map[string]any{
						{
							"uid":         "ev-allday",
							"title":       "Company &amp; Offsite",
							"isallday":    true,
							"venue":       "Nairobi",
							"dateandtime": map[string]string{"start": "20261226", "end": "20261226"},
						},
						{
							"uid":      "ev-rec",
							"title":    "Standup",
							"isallday": false,
							"dateandtime": map[string]string{
								"start":    "20261227T090000Z",
								"end":      "20261227T093000Z",
								"timezone": "UTC",
							},
							"attendees": []map[string]string{
								{"email": "bob@noria.co.ke", "name": "Bob", "status": "accepted"},
							},
						},
					},
				})
			case 2:
				_ = json.NewEncoder(w).Encode(map[string]any{
					"events": []map[string]any{
						{
							"uid":      "ev-rec",
							"title":    "Standup",
							"isallday": false,
							"dateandtime": map[string]string{
								"start":    "20270125T120000",
								"end":      "20270125T123000",
								"timezone": "Africa/Nairobi",
							},
						},
						{
							"uid":      "ev-offset",
							"title":    "Sync",
							"isallday": false,
							"dateandtime": map[string]string{
								"start": "20270126T100000+0300",
								"end":   "20270126T110000+0300",
							},
						},
					},
				})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"events": []any{}})
			}
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/calendars/cal-primary/events":
			raw := r.URL.Query().Get("eventdata")
			if err := json.Unmarshal([]byte(raw), &createdEventData); err != nil {
				t.Fatalf("invalid eventdata query param: %v", err)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"events": []map[string]any{
					{
						"uid":   "ev-new",
						"title": createdEventData["title"],
						"dateandtime": map[string]any{
							"start":    createdEventData["dateandtime"].(map[string]any)["start"],
							"end":      createdEventData["dateandtime"].(map[string]any)["end"],
							"timezone": "UTC",
						},
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/calendars/cal-primary/events/ev-rec":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"events": []map[string]any{{"uid": "ev-rec", "etag": "998877"}},
			})
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/v1/calendars/cal-primary/events/"):
			deletedPath = r.URL.Path
			deletedETag = r.Header.Get("etag")
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	store := &memTokenStore{tok: &oauth2.Token{
		AccessToken: "z_tok",
		Expiry:      time.Now().Add(time.Hour),
	}}
	client := New(&config.ZohoConfig{
		AccountsURL: srv.URL,
		MailURL:     srv.URL,
		CalendarURL: srv.URL,
		ContactsURL: srv.URL,
	}, store)

	ctx := context.Background()
	from := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 97) // 4 chunks (30+30+30+8)
	events, err := client.ListEventsRange(ctx, "joseph@noria.co.ke", from, to)
	if err != nil {
		t.Fatalf("ListEventsRange: %v", err)
	}
	if calListCalls != 1 {
		t.Errorf("expected 1 calendar list call (cached), got %d", calListCalls)
	}
	if rangeCalls != 4 {
		t.Errorf("expected 4 chunked range calls, got %d", rangeCalls)
	}
	if len(events) != 4 {
		t.Fatalf("expected 4 events, got %d: %+v", len(events), events)
	}
	if !events[0].AllDay || events[0].Start != "2026-12-26" || events[0].Summary != "Company & Offsite" || events[0].Location != "Nairobi" {
		t.Errorf("unexpected all-day event: %+v", events[0])
	}
	if events[1].ID != "ev-rec#20261227T090000Z" || len(events[1].Attendees) != 1 || events[1].Attendees[0].Email != "bob@noria.co.ke" {
		t.Errorf("unexpected first recurring event: %+v", events[1])
	}
	if events[2].ID != "ev-rec#20270125T120000" || events[2].Start != "2027-01-25T09:00:00Z" {
		t.Errorf("unexpected Nairobi tz recurring event: %+v", events[2])
	}
	if events[3].Start != "2027-01-26T07:00:00Z" || events[3].End != "2027-01-26T08:00:00Z" {
		t.Errorf("unexpected offset event: %+v", events[3])
	}

	// Timed CreateEvent
	created, err := client.CreateEvent(ctx, "joseph@noria.co.ke", gsvc.CreateEventInput{
		Summary: "Demo",
		Start:   "2026-12-28T10:00:00Z",
		End:     "2026-12-28T11:30:00Z",
	})
	if err != nil {
		t.Fatalf("CreateEvent timed: %v", err)
	}
	if created.ID != "ev-new" || created.Start != "2026-12-28T10:00:00Z" || created.End != "2026-12-28T11:30:00Z" {
		t.Errorf("unexpected created timed event: %+v", created)
	}

	// All-day CreateEvent
	_, err = client.CreateEvent(ctx, "joseph@noria.co.ke", gsvc.CreateEventInput{
		Summary: "Holiday",
		Start:   "2027-01-01",
		AllDay:  true,
	})
	if err != nil {
		t.Fatalf("CreateEvent all-day: %v", err)
	}
	if dt := createdEventData["dateandtime"].(map[string]any); dt["start"] != "20270101" || dt["end"] != "20270101" {
		t.Errorf("unexpected all-day eventdata dateandtime: %+v", dt)
	}

	// DeleteEvent strips recurrence suffix and forwards etag header
	if err := client.DeleteEvent(ctx, "joseph@noria.co.ke", "ev-rec#20261227T090000Z"); err != nil {
		t.Fatalf("DeleteEvent: %v", err)
	}
	if deletedPath != "/api/v1/calendars/cal-primary/events/ev-rec" || deletedETag != "998877" {
		t.Errorf("unexpected delete: path=%q etag=%q", deletedPath, deletedETag)
	}
}

func TestZohoContactsClientAndScopeError(t *testing.T) {
	postCount := 0
	var deletedPath string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/accounts/self/contacts":
			page := r.URL.Query().Get("page")
			if page == "1" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"has_more": true,
					"contacts": []map[string]any{
						{
							"contact_id": 10001,
							"first_name": "Jane",
							"last_name":  "Doe",
							"company":    "Noria",
							"emails": []map[string]any{
								{"email_id": "alt@noria.co.ke", "is_primary": false},
								{"email_id": "jane@noria.co.ke", "is_primary": true},
							},
							"phones": []map[string]any{{"number": "+254700000001"}},
						},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"has_more": false,
				"contacts": []map[string]any{
					{
						"contact_id":   "10002",
						"display_name": "Bob Smith",
						"emails":       []map[string]any{{"email_id": "bob@noria.co.ke"}},
					},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/accounts/self/contacts":
			postCount++
			if postCount == 1 {
				// Object shape
				_ = json.NewEncoder(w).Encode(map[string]any{
					"contacts": map[string]any{"contact_id": "20001"},
				})
				return
			}
			// Array shape
			_ = json.NewEncoder(w).Encode(map[string]any{
				"contacts": []map[string]any{{"contact_id": 20002}},
			})
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/v1/accounts/self/contacts/"):
			deletedPath = r.URL.Path
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	store := &memTokenStore{tok: &oauth2.Token{
		AccessToken: "z_tok",
		Expiry:      time.Now().Add(time.Hour),
	}}
	client := New(&config.ZohoConfig{
		AccountsURL: srv.URL,
		MailURL:     srv.URL,
		CalendarURL: srv.URL,
		ContactsURL: srv.URL,
	}, store)

	ctx := context.Background()
	contacts, err := client.ListAllContacts(ctx, "joseph@noria.co.ke")
	if err != nil {
		t.Fatalf("ListAllContacts: %v", err)
	}
	if len(contacts) != 2 {
		t.Fatalf("expected 2 contacts, got %d: %+v", len(contacts), contacts)
	}
	if contacts[0].ID != "10001" || contacts[0].Name != "Jane Doe" || contacts[0].Email != "jane@noria.co.ke" || contacts[0].Organization != "Noria" {
		t.Errorf("unexpected contact[0]: %+v", contacts[0])
	}
	if contacts[1].ID != "10002" || contacts[1].Name != "Bob Smith" {
		t.Errorf("unexpected contact[1]: %+v", contacts[1])
	}

	c1, err := client.CreateContact(ctx, "joseph@noria.co.ke", gsvc.CreateContactInput{Name: "Alice Lee", Email: "alice@noria.co.ke"})
	if err != nil || c1.ID != "20001" {
		t.Fatalf("CreateContact object shape: %+v err=%v", c1, err)
	}
	c2, err := client.CreateContact(ctx, "joseph@noria.co.ke", gsvc.CreateContactInput{Name: "Dan Kim", Email: "dan@noria.co.ke"})
	if err != nil || c2.ID != "20002" {
		t.Fatalf("CreateContact array shape: %+v err=%v", c2, err)
	}

	if err := client.DeleteContact(ctx, "joseph@noria.co.ke", "20001"); err != nil {
		t.Fatalf("DeleteContact: %v", err)
	}
	if deletedPath != "/api/v1/accounts/self/contacts/20001" {
		t.Errorf("unexpected delete path: %q", deletedPath)
	}

	if !IsScopeError(errors.New(`zoho GET http 401: {"error":"INVALID_OAUTHSCOPE"}`)) {
		t.Errorf("expected IsScopeError true for INVALID_OAUTHSCOPE")
	}
	if !IsScopeError(errors.New(`missing oauth_scope`)) {
		t.Errorf("expected IsScopeError true for oauth_scope")
	}
	if IsScopeError(errors.New("network timeout")) {
		t.Errorf("expected IsScopeError false for network timeout")
	}
}
