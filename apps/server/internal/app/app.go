package app

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"worldchannel/apps/server/internal/domain/auth"
	conversationdomain "worldchannel/apps/server/internal/domain/conversation"
	filedomain "worldchannel/apps/server/internal/domain/file"
	"worldchannel/apps/server/internal/domain/contact"
	"worldchannel/apps/server/internal/domain/group"
	messagedomain "worldchannel/apps/server/internal/domain/message"
	"worldchannel/apps/server/internal/domain/notification"
	"worldchannel/apps/server/internal/domain/settings"
	"worldchannel/apps/server/internal/domain/user"
	"worldchannel/apps/server/internal/platform/config"
	"worldchannel/apps/server/internal/platform/id"
	"worldchannel/apps/server/internal/platform/store/memory"
	"worldchannel/apps/server/internal/transport/httpapi"
	"worldchannel/apps/server/internal/transport/wsapi"
)

type App struct {
	config     config.Config
	httpServer *http.Server
}

func New(cfg config.Config) (*App, error) {
	store := memory.NewStore()
	ids := id.NewGenerator()
	hub := wsapi.NewHub(ids, store)

	authService := auth.NewService(store, ids, cfg.JWTSecret, hub)
	userService := user.NewService(store)
	conversationService := conversationdomain.NewService(store, ids)
	messageService := messagedomain.NewService(store, ids, hub)
	contactService := contact.NewService(store, ids)
	groupService := group.NewService(store, ids)
	fileService := filedomain.NewService(ids, cfg.UploadMaxMB, cfg.S3Endpoint, cfg.S3Bucket)
	notificationService := notification.NewService(store)
	settingsService := settings.NewService(store)

	handler := httpapi.NewHandler(httpapi.Dependencies{
		Auth:          authService,
		User:          userService,
		Conversation:  conversationService,
		Message:       messageService,
		Contact:       contactService,
		Group:         groupService,
		File:          fileService,
		Notification:  notificationService,
		Settings:      settingsService,
		Hub:           hub,
		HTTPAddress:   cfg.HTTPAddr(),
		BuildTime:     time.Now().UTC(),
		RuntimeConfig: cfg,
	})

	server := &http.Server{
		Addr:              cfg.HTTPAddr(),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	return &App{config: cfg, httpServer: server}, nil
}

func (a *App) Run(ctx context.Context) error {
	errCh := make(chan error, 1)
	go func() {
		log.Printf("worldchannel server listening on %s", a.config.HTTPAddr())
		if err := a.httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- fmt.Errorf("listen and serve: %w", err)
		}
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := a.httpServer.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown http server: %w", err)
		}
		return nil
	case err := <-errCh:
		return err
	}
}
