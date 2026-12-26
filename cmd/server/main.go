package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/thekiharani/Mailfold/internal/aisvc"
	"github.com/thekiharani/Mailfold/internal/config"
	"github.com/thekiharani/Mailfold/internal/gsvc"
	"github.com/thekiharani/Mailfold/internal/server"
	"github.com/thekiharani/Mailfold/internal/store"
	"github.com/thekiharani/Mailfold/internal/syncer"
	"github.com/thekiharani/Mailfold/internal/zohosvc"
	"github.com/thekiharani/Mailfold/web"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	pingCtx, pingCancel := context.WithTimeout(context.Background(), 10*time.Second)
	tokens, err := store.Open(pingCtx, cfg.DatabaseURL, cfg.EncryptionKey)
	pingCancel()
	if err != nil {
		return err
	}
	defer tokens.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	emails, err := tokens.Emails(ctx)
	if err != nil {
		return err
	}
	for _, email := range emails {
		if !config.IsEmailAllowed(cfg.AllowedEmails, email) {
			return errors.New("a connected mailbox is outside ALLOWED_EMAILS")
		}
	}
	if err := tokens.UpgradeEncryption(ctx); err != nil {
		return err
	}
	for _, email := range emails {
		if _, err := tokens.Get(ctx, email); err != nil {
			return fmt.Errorf("verify stored credentials: %w", err)
		}
	}

	var (
		zohoClient *zohosvc.Client
		zohoSecret string
	)
	if cfg.Zoho != nil {
		zohoClient = zohosvc.New(cfg.Zoho, tokens)
		zohoSecret = cfg.Zoho.WebhookSecret
		slog.Info("zoho mail enabled", "mail_url", cfg.Zoho.MailURL)
	}

	var aiService *aisvc.Service
	if cfg.AI != nil {
		aiService, err = aisvc.New(cfg.AI)
		if err != nil {
			return fmt.Errorf("init ai service: %w", err)
		}
		slog.Info("ai enabled", "provider", aiService.ProviderName(), "model", aiService.ModelName())
	}

	tokensCache := gsvc.NewTokens(cfg.OAuth, tokens)
	mailSyncer := syncer.New(tokensCache, zohoClient, tokens)
	mailSyncer.Start(ctx)

	srv, err := server.New(server.Options{
		OAuth:             cfg.OAuth,
		Zoho:              zohoClient,
		ZohoWebhookSecret: zohoSecret,
		AI:                aiService,
		Store:             tokens,
		Tokens:            tokensCache,
		Syncer:            mailSyncer,
		APIKey:            cfg.APIKey,
		CallbackPath:      cfg.CallbackPath,
		FrontendURL:       cfg.FrontendURL,
		AllowedEmails:     cfg.AllowedEmails,
		UI:                web.Dist(),
	})
	if err != nil {
		return err
	}
	httpServer := server.NewHTTPServer(cfg.ListenAddr, srv.Handler())

	errCh := make(chan error, 1)
	go func() {
		slog.Info("server listening", "addr", cfg.ListenAddr, "callback", cfg.CallbackPath)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	slog.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return httpServer.Shutdown(shutdownCtx)
}
