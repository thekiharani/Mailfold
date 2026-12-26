// Package server wires HTTP routes, middleware and handlers.
package server

import (
	"context"
	"io/fs"
	"net/http"
	"time"

	"golang.org/x/oauth2"

	"github.com/thekiharani/Mailfold/internal/aisvc"
	"github.com/thekiharani/Mailfold/internal/gsvc"
	"github.com/thekiharani/Mailfold/internal/store"
	"github.com/thekiharani/Mailfold/internal/syncer"
	"github.com/thekiharani/Mailfold/internal/zohosvc"
)

// Store is the token persistence the server depends on.
type Store interface {
	gsvc.TokenStore
	Ping(ctx context.Context) error
	Emails(ctx context.Context) ([]string, error)
	Connect(ctx context.Context, info store.AccountInfo, tok *oauth2.Token) error
	GetAccount(ctx context.Context, email string) (store.AccountInfo, error)
	ListAccounts(ctx context.Context) ([]store.AccountInfo, error)
	DeleteAccount(ctx context.Context, email string) error
	GetAccountMetadata(ctx context.Context, email string) (map[string]any, error)
	MergeAccountMetadata(ctx context.Context, email string, patch map[string]any) error
	GetThreadAIInsights(ctx context.Context, email, threadID string) (string, error)
	SaveThreadAIInsights(ctx context.Context, email, threadID, insightsJSON string) error
	SuggestContacts(ctx context.Context, emails []string, query string, limit int) ([]store.ContactSuggestion, error)
}

// Options configures a Server.
type Options struct {
	OAuth             *oauth2.Config
	Zoho              *zohosvc.Client
	ZohoWebhookSecret string
	AI                *aisvc.Service
	Store             Store
	Tokens            *gsvc.Tokens   // optional shared token cache
	Syncer            *syncer.Syncer // optional local mail cache + live SSE sync engine
	APIKey            string
	CallbackPath      string
	FrontendURL       string
	AllowedEmails     []string
	UI                fs.FS // built web bundle; nil disables UI serving
}

type Server struct {
	oauth             *oauth2.Config
	zoho              *zohosvc.Client
	zohoWebhookSecret string
	ai                *aisvc.Service
	store             Store
	tokens            *gsvc.Tokens
	syncer            *syncer.Syncer
	states            *stateStore
	apiKey            string
	cbPath            string
	front             string
	allowedEmails     []string
	ui                fs.FS
	sessions          *sessions
	authLimiter       *rateLimiter
	webhookLimiter    *rateLimiter
	sendLimiter       *rateLimiter
	aiLimiter         *rateLimiter
	apiLimiter        *rateLimiter
}

func New(o Options) (*Server, error) {
	tokens := o.Tokens
	if tokens == nil {
		tokens = gsvc.NewTokens(o.OAuth, o.Store)
	}
	return &Server{
		oauth:             o.OAuth,
		zoho:              o.Zoho,
		zohoWebhookSecret: o.ZohoWebhookSecret,
		ai:                o.AI,
		store:             o.Store,
		tokens:            tokens,
		syncer:            o.Syncer,
		states:            newStateStore(),
		apiKey:            o.APIKey,
		cbPath:            o.CallbackPath,
		front:             o.FrontendURL,
		allowedEmails:     o.AllowedEmails,
		ui:                o.UI,
		sessions:          newSessions(),
		authLimiter:       newRateLimiter(20, 10),
		webhookLimiter:    newRateLimiter(60, 20),
		sendLimiter:       newRateLimiter(30, 10),
		aiLimiter:         newRateLimiter(60, 20),
		apiLimiter:        newRateLimiter(300, 60),
	}, nil
}

// Handler returns the fully wired root handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Operational & provider discovery
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /readyz", s.handleReady)
	mux.HandleFunc("GET /api/providers", s.handleProviders)

	// OAuth flows (browser-facing, unauthenticated by design)
	mux.Handle("GET /auth/google/login", s.authLimiter.wrapFunc(s.handleLogin))
	mux.Handle("GET "+s.cbPath, s.authLimiter.wrapFunc(s.handleCallback))
	mux.Handle("GET /auth/zoho/login", s.authLimiter.wrapFunc(s.handleZohoLogin))
	mux.Handle("GET /auth/zoho/callback", s.authLimiter.wrapFunc(s.handleZohoCallback))
	mux.Handle("POST /auth/logout", s.authLimiter.wrapFunc(s.handleLogout))

	// Provider webhooks
	mux.Handle("POST /webhooks/zoho", s.webhookLimiter.wrapFunc(s.handleZohoWebhook))

	// Data API (API key or session cookie)
	api := http.NewServeMux()
	api.HandleFunc("GET /api/accounts", s.handleAccounts)
	api.HandleFunc("DELETE /api/accounts", s.handleDisconnectAccount)
	api.HandleFunc("GET /api/accounts/settings", s.handleGetAccountSettings)
	api.HandleFunc("PUT /api/accounts/settings", s.handleUpdateAccountSettings)
	api.HandleFunc("GET /api/contacts/suggest", s.handleSuggestContacts)
	api.Handle("POST /api/ai/summarize", s.aiLimiter.wrapFunc(s.handleAISummarize))
	api.Handle("POST /api/ai/replies", s.aiLimiter.wrapFunc(s.handleAIReplies))
	api.Handle("POST /api/ai/draft", s.aiLimiter.wrapFunc(s.handleAIDraft))
	api.HandleFunc("GET /api/gmail", s.handleGmail)
	api.HandleFunc("GET /api/gmail/profile", s.handleProfile)
	api.HandleFunc("GET /api/gmail/labels", s.handleLabels)
	api.HandleFunc("GET /api/gmail/events", s.handleEvents)
	api.HandleFunc("POST /api/gmail/sync", s.handleSync)
	api.HandleFunc("GET /api/gmail/threads", s.handleListThreads)
	api.HandleFunc("GET /api/gmail/threads/{id}", s.handleGetThread)
	api.HandleFunc("POST /api/gmail/threads/{id}/modify", s.handleModifyThread)
	api.HandleFunc("POST /api/gmail/threads/{id}/trash", s.handleTrashThread)
	api.HandleFunc("GET /api/gmail/messages/{id}", s.handleGetMessage)
	api.HandleFunc("GET /api/gmail/messages/{id}/attachments/{att}", s.handleAttachment)
	api.HandleFunc("POST /api/gmail/messages/modify", s.handleModify)
	api.HandleFunc("POST /api/gmail/messages/{id}/trash", s.handleTrash)
	api.Handle("POST /api/gmail/send", s.sendLimiter.wrapFunc(s.handleSend))
	api.HandleFunc("GET /api/calendar", s.handleCalendar)
	api.HandleFunc("POST /api/calendar", s.handleCreateCalendarEvent)
	api.HandleFunc("DELETE /api/calendar/{id}", s.handleDeleteCalendarEvent)
	api.HandleFunc("POST /api/calendar/sync", s.handleSyncCalendar)
	api.HandleFunc("GET /api/contacts", s.handleContacts)
	api.HandleFunc("POST /api/contacts", s.handleCreateContact)
	api.HandleFunc("DELETE /api/contacts", s.handleDeleteContact)
	api.HandleFunc("POST /api/contacts/sync", s.handleSyncContacts)
	mux.Handle("/api/", s.apiLimiter.wrap(s.authenticate(api)))

	if s.ui != nil {
		mux.Handle("/", spaHandler(s.ui))
	}

	return chain(mux, recoverer, requestLogger)
}

// NewHTTPServer builds an http.Server with safe timeouts.
func NewHTTPServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
}
