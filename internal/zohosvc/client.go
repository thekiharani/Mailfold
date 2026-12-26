// Package zohosvc implements a pooled HTTP/2 client and OAuth 2.0 manager for
// the Direct Zoho Mail REST API (.com data center by default).
package zohosvc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"github.com/thekiharani/Mailfold/internal/config"
)

const (
	zohoScopes      = "ZohoMail.accounts.READ,ZohoMail.folders.ALL,ZohoMail.messages.ALL,ZohoCalendar.calendar.ALL,ZohoCalendar.event.ALL,zohocontacts.contactapi.ALL"
	tokenExpirySkew = time.Minute
)

var sharedTransport = &http.Transport{
	ForceAttemptHTTP2:   true,
	MaxIdleConns:        100,
	MaxIdleConnsPerHost: 20,
	IdleConnTimeout:     90 * time.Second,
	TLSHandshakeTimeout: 10 * time.Second,
}

// TokenStore persists OAuth tokens per account email.
type TokenStore interface {
	Get(ctx context.Context, email string) (*oauth2.Token, error)
	UpdateToken(ctx context.Context, email string, tok *oauth2.Token) error
}

// Client handles Zoho OAuth 2.0 and Zoho Mail REST API calls.
type Client struct {
	cfg   *config.ZohoConfig
	store TokenStore
	http  *http.Client

	mu      sync.Mutex
	cache   map[string]*oauth2.Token
	locks   map[string]*sync.Mutex
	calUIDs map[string]string
}

func New(cfg *config.ZohoConfig, st TokenStore) *Client {
	return &Client{
		cfg:     cfg,
		store:   st,
		http:    &http.Client{Transport: sharedTransport},
		cache:   make(map[string]*oauth2.Token),
		locks:   make(map[string]*sync.Mutex),
		calUIDs: make(map[string]string),
	}
}

// AuthCodeURL returns the Zoho OAuth consent URL for state.
func (c *Client) AuthCodeURL(state string) string {
	v := url.Values{
		"client_id":     {c.cfg.ClientID},
		"response_type": {"code"},
		"redirect_uri":  {c.cfg.RedirectURI},
		"scope":         {zohoScopes},
		"access_type":   {"offline"},
		"prompt":        {"consent"},
		"state":         {state},
	}
	return c.cfg.AccountsURL + "/oauth/v2/auth?" + v.Encode()
}

type zohoTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	Error        string `json:"error"`
}

func (c *Client) postToken(ctx context.Context, form url.Values) (*oauth2.Token, error) {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.cfg.AccountsURL+"/oauth/v2/token",
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	var tr zohoTokenResponse
	if err := json.Unmarshal(body, &tr); err != nil {
		return nil, fmt.Errorf("zoho token decode (http %d): %w", resp.StatusCode, err)
	}
	if tr.Error != "" || tr.AccessToken == "" {
		return nil, fmt.Errorf("zoho token error (http %d): %s", resp.StatusCode, tr.Error)
	}
	tok := &oauth2.Token{
		AccessToken:  tr.AccessToken,
		RefreshToken: tr.RefreshToken,
		TokenType:    "Zoho-oauthtoken",
	}
	if tr.ExpiresIn > 0 {
		tok.Expiry = time.Now().Add(time.Duration(tr.ExpiresIn) * time.Second)
	}
	return tok, nil
}

// ExchangeCode exchanges an authorization code for Zoho access and refresh tokens.
func (c *Client) ExchangeCode(ctx context.Context, code string) (*oauth2.Token, error) {
	return c.postToken(ctx, url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {c.cfg.ClientID},
		"client_secret": {c.cfg.ClientSecret},
		"redirect_uri":  {c.cfg.RedirectURI},
		"code":          {code},
	})
}

// RevokeToken performs a best-effort Zoho OAuth refresh-token revocation.
func (c *Client) RevokeToken(ctx context.Context, tok *oauth2.Token) error {
	if tok == nil || tok.RefreshToken == "" {
		return nil
	}
	form := url.Values{"token": {tok.RefreshToken}}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.cfg.AccountsURL+"/oauth/v2/token/revoke",
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("zoho token revoke http %d", resp.StatusCode)
	}
	return nil
}

// doMultipartFile uploads a single file via multipart/form-data, retrying once on HTTP 401.
func (c *Client) doMultipartFile(ctx context.Context, email, path, fieldName, filename string, data []byte) ([]byte, int, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile(fieldName, filename)
	if err != nil {
		return nil, 0, err
	}
	if _, err := fw.Write(data); err != nil {
		return nil, 0, err
	}
	if err := mw.Close(); err != nil {
		return nil, 0, err
	}
	payload := body.Bytes()
	ctype := mw.FormDataContentType()

	for attempt := 0; attempt < 2; attempt++ {
		tok, err := c.accessToken(ctx, email, attempt > 0)
		if err != nil {
			return nil, 0, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.MailURL+path, bytes.NewReader(payload))
		if err != nil {
			return nil, 0, err
		}
		req.Header.Set("Authorization", "Zoho-oauthtoken "+tok)
		req.Header.Set("Content-Type", ctype)
		req.Header.Set("Accept", "application/json")

		resp, err := c.http.Do(req)
		if err != nil {
			return nil, 0, err
		}
		out, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, resp.StatusCode, readErr
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			c.Invalidate(email)
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return out, resp.StatusCode, fmt.Errorf("zoho mail upload %s http %d: %s", path, resp.StatusCode, strings.TrimSpace(string(out)))
		}
		return out, resp.StatusCode, nil
	}
	return nil, 0, fmt.Errorf("zoho mail upload %s failed after auth retry", path)
}

func (c *Client) Invalidate(email string) {
	lock := c.emailLock(email)
	lock.Lock()
	defer lock.Unlock()
	c.mu.Lock()
	delete(c.cache, email)
	delete(c.calUIDs, email)
	c.mu.Unlock()
}

func (c *Client) emailLock(email string) *sync.Mutex {
	c.mu.Lock()
	defer c.mu.Unlock()
	l, ok := c.locks[email]
	if !ok {
		l = &sync.Mutex{}
		c.locks[email] = l
	}
	return l
}

func tokenFresh(tok *oauth2.Token) bool {
	if tok == nil || tok.AccessToken == "" {
		return false
	}
	return tok.Expiry.IsZero() || time.Until(tok.Expiry) > tokenExpirySkew
}

func (c *Client) accessToken(ctx context.Context, email string, forceRefresh bool) (string, error) {
	if !forceRefresh {
		c.mu.Lock()
		cached := c.cache[email]
		c.mu.Unlock()
		if tokenFresh(cached) {
			return cached.AccessToken, nil
		}
	}

	lock := c.emailLock(email)
	lock.Lock()
	defer lock.Unlock()

	if !forceRefresh {
		c.mu.Lock()
		cached := c.cache[email]
		c.mu.Unlock()
		if tokenFresh(cached) {
			return cached.AccessToken, nil
		}
	}

	stored, err := c.store.Get(ctx, email)
	if err != nil {
		return "", err
	}
	fresh := stored
	if forceRefresh || !tokenFresh(stored) {
		if stored.RefreshToken == "" {
			return "", fmt.Errorf("zoho token expired for %s and no refresh token is stored", email)
		}
		refreshed, err := c.postToken(ctx, url.Values{
			"grant_type":    {"refresh_token"},
			"client_id":     {c.cfg.ClientID},
			"client_secret": {c.cfg.ClientSecret},
			"refresh_token": {stored.RefreshToken},
		})
		if err != nil {
			return "", err
		}
		if refreshed.RefreshToken == "" {
			refreshed.RefreshToken = stored.RefreshToken
		}
		fresh = refreshed
		if err := c.store.UpdateToken(ctx, email, fresh); err != nil {
			return "", err
		}
	}

	c.mu.Lock()
	c.cache[email] = fresh
	c.mu.Unlock()
	return fresh.AccessToken, nil
}

// IsScopeError reports whether err indicates a missing or insufficient Zoho OAuth scope.
func IsScopeError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToUpper(err.Error())
	return strings.Contains(msg, "INVALID_OAUTHSCOPE") || strings.Contains(msg, "OAUTH_SCOPE")
}

// doRequest performs an authenticated Zoho Mail API call, retrying once on HTTP 401 after refresh.
func (c *Client) doRequest(ctx context.Context, email, method, path string, payload any, accept string) ([]byte, int, error) {
	return c.doURLRequest(ctx, email, method, c.cfg.MailURL+path, payload, accept, nil)
}

func (c *Client) doCalendarRequest(ctx context.Context, email, method, path string, payload any, extraHeaders map[string]string) ([]byte, int, error) {
	return c.doURLRequest(ctx, email, method, c.cfg.CalendarURL+path, payload, "application/json", extraHeaders)
}

func (c *Client) doContactsRequest(ctx context.Context, email, method, path string, payload any) ([]byte, int, error) {
	return c.doURLRequest(ctx, email, method, c.cfg.ContactsURL+path, payload, "application/json", nil)
}

// doURLRequest performs an authenticated Zoho API call against fullURL, retrying once on HTTP 401 after refresh.
func (c *Client) doURLRequest(ctx context.Context, email, method, fullURL string, payload any, accept string, extraHeaders map[string]string) ([]byte, int, error) {
	var bodyBytes []byte
	if payload != nil {
		var err error
		bodyBytes, err = json.Marshal(payload)
		if err != nil {
			return nil, 0, err
		}
	}

	for attempt := 0; attempt < 2; attempt++ {
		tok, err := c.accessToken(ctx, email, attempt > 0)
		if err != nil {
			return nil, 0, err
		}
		var reader io.Reader
		if bodyBytes != nil {
			reader = bytes.NewReader(bodyBytes)
		}
		req, err := http.NewRequestWithContext(ctx, method, fullURL, reader)
		if err != nil {
			return nil, 0, err
		}
		req.Header.Set("Authorization", "Zoho-oauthtoken "+tok)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		for k, v := range extraHeaders {
			if v != "" {
				req.Header.Set(k, v)
			}
		}

		resp, err := c.http.Do(req)
		if err != nil {
			return nil, 0, err
		}
		data, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, resp.StatusCode, readErr
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			c.Invalidate(email)
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return data, resp.StatusCode, fmt.Errorf("zoho %s %s http %d: %s", method, fullURL, resp.StatusCode, strings.TrimSpace(string(data)))
		}
		return data, resp.StatusCode, nil
	}
	return nil, 0, fmt.Errorf("zoho %s %s failed after auth retry", method, fullURL)
}
