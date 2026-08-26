package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"pharma-cold-chain-custody/internal/httpapi"
	"pharma-cold-chain-custody/internal/service"
	"pharma-cold-chain-custody/internal/store"
)

func main() {
	if err := run(); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	configuration, err := loadConfig()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	database, err := store.OpenSQLite(ctx, configuration.DatabasePath)
	if err != nil {
		return err
	}
	defer database.Close()
	if err := database.Migrate(ctx); err != nil {
		return err
	}
	app := service.NewApplication(database.Repository(), service.SystemClock{})
	app.SetSigningKeys(configuration.ReviewKey, configuration.DispositionKey)
	if err := store.NewReplayer(database, map[string]store.EventHandler{}).VerifyAndReplay(ctx); err != nil {
		slog.Error("audit verification or recovery failed; serving unready", "error", err)
	} else {
		app.SetReady(true)
	}
	server := &http.Server{
		Addr: configuration.Address, Handler: httpapi.NewRouter(app),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: configuration.ReadTimeout,
		WriteTimeout: configuration.WriteTimeout, IdleTimeout: 60 * time.Second,
	}
	serveErrors := make(chan error, 1)
	go func() { serveErrors <- server.ListenAndServe() }()
	select {
	case <-ctx.Done():
		app.SetReady(false)
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	case err := <-serveErrors:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
