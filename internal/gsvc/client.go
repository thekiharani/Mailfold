package gsvc

import (
	"context"
	"net/http"
	"time"

	"golang.org/x/oauth2"
	gmail "google.golang.org/api/gmail/v1"
	"google.golang.org/api/option"
)

// sharedTransport pools warm HTTP/2 connections across all Google API calls so
// individual requests avoid paying repeated TCP/TLS handshake costs.
var sharedTransport = &http.Transport{
	ForceAttemptHTTP2:   true,
	MaxIdleConns:        100,
	MaxIdleConnsPerHost: 20,
	IdleConnTimeout:     90 * time.Second,
	TLSHandshakeTimeout: 10 * time.Second,
}

func httpClient(ts oauth2.TokenSource) *http.Client {
	return &http.Client{
		Transport: &oauth2.Transport{
			Source: ts,
			Base:   sharedTransport,
		},
	}
}

func newGmail(ctx context.Context, ts oauth2.TokenSource) (*gmail.Service, error) {
	return gmail.NewService(ctx, option.WithHTTPClient(httpClient(ts)))
}
