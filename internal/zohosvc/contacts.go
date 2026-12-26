package zohosvc

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/thekiharani/Mailfold/internal/gsvc"
)

type zohoContactEmail struct {
	EmailID   string `json:"email_id"`
	IsPrimary bool   `json:"is_primary"`
}

type zohoContactPhone struct {
	Number string `json:"number"`
	Type   string `json:"type,omitempty"`
}

type zohoContactRow struct {
	ContactID   flexString         `json:"contact_id"`
	DisplayName string             `json:"display_name"`
	FirstName   string             `json:"first_name"`
	MiddleName  string             `json:"middle_name"`
	LastName    string             `json:"last_name"`
	Company     string             `json:"company"`
	PhotoURL    string             `json:"photo_url"`
	Emails      []zohoContactEmail `json:"emails"`
	Phones      []zohoContactPhone `json:"phones"`
}

type zohoContactsListResp struct {
	Contacts []zohoContactRow `json:"contacts"`
	HasMore  *bool            `json:"has_more"`
}

func (r zohoContactRow) toGsvcContact(email string) gsvc.Contact {
	name := strings.TrimSpace(r.DisplayName)
	if name == "" {
		parts := make([]string, 0, 3)
		for _, p := range []string{r.FirstName, r.MiddleName, r.LastName} {
			if s := strings.TrimSpace(p); s != "" {
				parts = append(parts, s)
			}
		}
		name = strings.Join(parts, " ")
	}
	addr := ""
	firstAddr := ""
	for _, e := range r.Emails {
		id := strings.TrimSpace(e.EmailID)
		if id == "" {
			continue
		}
		if e.IsPrimary {
			addr = id
			break
		}
		if firstAddr == "" {
			firstAddr = id
		}
	}
	if addr == "" {
		addr = firstAddr
	}
	phone := ""
	for _, p := range r.Phones {
		if n := strings.TrimSpace(p.Number); n != "" {
			phone = n
			break
		}
	}
	return gsvc.Contact{
		ID:           strings.TrimSpace(string(r.ContactID)),
		Account:      email,
		Name:         name,
		Email:        addr,
		Phone:        phone,
		Organization: strings.TrimSpace(r.Company),
		PhotoURL:     strings.TrimSpace(r.PhotoURL),
	}
}

// ListAllContacts fetches up to 2,000 contacts from Zoho Contacts API v1.
func (c *Client) ListAllContacts(ctx context.Context, email string) ([]gsvc.Contact, error) {
	const perPage = 100
	const maxPages = 20

	out := make([]gsvc.Contact, 0, 128)
	for page := 1; page <= maxPages && len(out) < 2000; page++ {
		path := fmt.Sprintf("/api/v1/accounts/self/contacts?page=%d&per_page=%d&include=emails,phones", page, perPage)
		data, _, err := c.doContactsRequest(ctx, email, http.MethodGet, path, nil)
		if err != nil {
			return nil, err
		}
		var resp zohoContactsListResp
		if err := json.Unmarshal(data, &resp); err != nil {
			return nil, fmt.Errorf("zoho contacts decode: %w", err)
		}
		if len(resp.Contacts) == 0 {
			break
		}
		for _, row := range resp.Contacts {
			contact := row.toGsvcContact(email)
			if contact.ID == "" || (contact.Name == "" && contact.Email == "" && contact.Phone == "") {
				continue
			}
			out = append(out, contact)
			if len(out) >= 2000 {
				break
			}
		}
		if resp.HasMore != nil && !*resp.HasMore {
			break
		}
		if resp.HasMore == nil && len(resp.Contacts) < perPage {
			break
		}
	}
	return out, nil
}

// CreateContact creates a new contact via Zoho Contacts API v1.
func (c *Client) CreateContact(ctx context.Context, email string, in gsvc.CreateContactInput) (*gsvc.Contact, error) {
	name := strings.TrimSpace(in.Name)
	addr := strings.TrimSpace(in.Email)
	phone := strings.TrimSpace(in.Phone)
	org := strings.TrimSpace(in.Organization)
	if name == "" && addr == "" && phone == "" {
		return nil, fmt.Errorf("name, email, or phone is required")
	}

	first, last, _ := strings.Cut(name, " ")
	entry := struct {
		FirstName string             `json:"first_name,omitempty"`
		LastName  string             `json:"last_name,omitempty"`
		Company   string             `json:"company,omitempty"`
		Emails    []zohoContactEmail `json:"emails,omitempty"`
		Phones    []zohoContactPhone `json:"phones,omitempty"`
	}{
		FirstName: strings.TrimSpace(first),
		LastName:  strings.TrimSpace(last),
		Company:   org,
	}
	if addr != "" {
		entry.Emails = []zohoContactEmail{{EmailID: addr, IsPrimary: true}}
	}
	if phone != "" {
		entry.Phones = []zohoContactPhone{{Number: phone, Type: "mobile"}}
	}

	payload := map[string]any{"contacts": []any{entry}}
	data, _, err := c.doContactsRequest(ctx, email, http.MethodPost, "/api/v1/accounts/self/contacts?source=MailClient", payload)
	if err != nil {
		return nil, err
	}

	var resp struct {
		Contacts json.RawMessage `json:"contacts"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("zoho create contact decode: %w", err)
	}

	id := ""
	raw := strings.TrimSpace(string(resp.Contacts))
	if strings.HasPrefix(raw, "{") {
		var obj struct {
			ContactID flexString `json:"contact_id"`
		}
		if err := json.Unmarshal(resp.Contacts, &obj); err == nil {
			id = strings.TrimSpace(string(obj.ContactID))
		}
	} else if strings.HasPrefix(raw, "[") {
		var arr []struct {
			ContactID flexString `json:"contact_id"`
		}
		if err := json.Unmarshal(resp.Contacts, &arr); err == nil && len(arr) > 0 {
			id = strings.TrimSpace(string(arr[0].ContactID))
		}
	}

	return &gsvc.Contact{
		ID:           id,
		Account:      email,
		Name:         name,
		Email:        addr,
		Phone:        phone,
		Organization: org,
	}, nil
}

// DeleteContact removes a contact from Zoho Contacts API v1 by contact ID.
func (c *Client) DeleteContact(ctx context.Context, email, contactID string) error {
	id := strings.TrimSpace(contactID)
	if id == "" {
		return fmt.Errorf("contact id is required")
	}
	path := fmt.Sprintf("/api/v1/accounts/self/contacts/%s", url.PathEscape(id))
	_, _, err := c.doContactsRequest(ctx, email, http.MethodDelete, path, nil)
	return err
}
