package gsvc

import (
	"context"
	"fmt"
	"strings"

	"golang.org/x/oauth2"
	"google.golang.org/api/option"
	people "google.golang.org/api/people/v1"
)

type Contact struct {
	ID           string `json:"id,omitempty"`
	Account      string `json:"account,omitempty"`
	Name         string `json:"name,omitzero"`
	Email        string `json:"email,omitzero"`
	Phone        string `json:"phone,omitzero"`
	Organization string `json:"organization,omitzero"`
	PhotoURL     string `json:"photo_url,omitzero"`
}

type ContactPage struct {
	TotalItems    int64
	NextPageToken string
	Contacts      []Contact
}

type CreateContactInput struct {
	Name         string `json:"name"`
	Email        string `json:"email"`
	Phone        string `json:"phone"`
	Organization string `json:"organization"`
}

func toContact(p *people.Person) Contact {
	c := Contact{ID: p.ResourceName}
	if len(p.Names) > 0 {
		c.Name = p.Names[0].DisplayName
	}
	if len(p.EmailAddresses) > 0 {
		c.Email = p.EmailAddresses[0].Value
	}
	if len(p.PhoneNumbers) > 0 {
		c.Phone = p.PhoneNumbers[0].Value
	}
	if len(p.Organizations) > 0 {
		c.Organization = p.Organizations[0].Name
	}
	if len(p.Photos) > 0 {
		c.PhotoURL = p.Photos[0].Url
	}
	return c
}

// ListContacts lists a page of the user's connections.
func ListContacts(ctx context.Context, ts oauth2.TokenSource, limit int64, pageToken, sortOrder string) (*ContactPage, error) {
	svc, err := people.NewService(ctx, option.WithHTTPClient(httpClient(ts)))
	if err != nil {
		return nil, err
	}

	call := svc.People.Connections.List("people/me").
		PageSize(limit).
		SortOrder(sortOrder).
		PersonFields("names,emailAddresses,phoneNumbers,organizations,photos").
		Context(ctx)
	if pageToken != "" {
		call = call.PageToken(pageToken)
	}
	res, err := call.Do()
	if err != nil {
		return nil, err
	}

	contacts := make([]Contact, 0, len(res.Connections))
	for _, p := range res.Connections {
		contacts = append(contacts, toContact(p))
	}
	return &ContactPage{
		TotalItems:    res.TotalItems,
		NextPageToken: res.NextPageToken,
		Contacts:      contacts,
	}, nil
}

// ListAllContacts fetches up to 2,000 connections from Google People API.
func ListAllContacts(ctx context.Context, ts oauth2.TokenSource) ([]Contact, error) {
	svc, err := people.NewService(ctx, option.WithHTTPClient(httpClient(ts)))
	if err != nil {
		return nil, err
	}

	out := make([]Contact, 0, 128)
	pageToken := ""
	for len(out) < 2000 {
		call := svc.People.Connections.List("people/me").
			PageSize(1000).
			SortOrder("FIRST_NAME_ASCENDING").
			PersonFields("names,emailAddresses,phoneNumbers,organizations,photos").
			Context(ctx)
		if pageToken != "" {
			call = call.PageToken(pageToken)
		}
		res, err := call.Do()
		if err != nil {
			return nil, err
		}
		for _, p := range res.Connections {
			c := toContact(p)
			if c.ID == "" || (c.Name == "" && c.Email == "" && c.Phone == "") {
				continue
			}
			out = append(out, c)
			if len(out) >= 2000 {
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

// CreateContact creates a new contact in Google Contacts.
func CreateContact(ctx context.Context, ts oauth2.TokenSource, in CreateContactInput) (*Contact, error) {
	name := strings.TrimSpace(in.Name)
	email := strings.TrimSpace(in.Email)
	phone := strings.TrimSpace(in.Phone)
	org := strings.TrimSpace(in.Organization)
	if name == "" && email == "" && phone == "" {
		return nil, fmt.Errorf("name, email, or phone is required")
	}

	svc, err := people.NewService(ctx, option.WithHTTPClient(httpClient(ts)))
	if err != nil {
		return nil, err
	}

	person := &people.Person{}
	if name != "" {
		given, family, _ := strings.Cut(name, " ")
		person.Names = []*people.Name{{GivenName: given, FamilyName: strings.TrimSpace(family)}}
	}
	if email != "" {
		person.EmailAddresses = []*people.EmailAddress{{Value: email}}
	}
	if phone != "" {
		person.PhoneNumbers = []*people.PhoneNumber{{Value: phone}}
	}
	if org != "" {
		person.Organizations = []*people.Organization{{Name: org}}
	}

	created, err := svc.People.CreateContact(person).
		PersonFields("names,emailAddresses,phoneNumbers,organizations,photos").
		Context(ctx).
		Do()
	if err != nil {
		return nil, err
	}
	c := toContact(created)
	return &c, nil
}

// DeleteContact removes a contact from Google Contacts by resourceName (e.g. "people/c123").
func DeleteContact(ctx context.Context, ts oauth2.TokenSource, resourceName string) error {
	if !strings.HasPrefix(resourceName, "people/") {
		return fmt.Errorf("invalid contact resource name")
	}
	svc, err := people.NewService(ctx, option.WithHTTPClient(httpClient(ts)))
	if err != nil {
		return err
	}
	_, err = svc.People.DeleteContact(resourceName).Context(ctx).Do()
	return err
}
