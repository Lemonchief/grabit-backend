// @title           GrabIt BFF API
// @version         1.0
// @description     Auth gateway для платформы аренды GrabIt. Обрабатывает SSO через Keycloak и проксирует запросы к микросервисам.
// @host            grabit.localhost
// @BasePath        /api/v1
// @schemes         https

package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/GrabIt-org/grabit-backend/services/bff/docs"
	"github.com/GrabIt-org/grabit-backend/services/bff/internal/app"
	"github.com/GrabIt-org/grabit-backend/services/bff/internal/config"
	"github.com/GrabIt-org/grabit-backend/services/bff/internal/logger"
)

func main() {
	cfg := config.MustLoad()

	log, logCloser := logger.New(cfg.ServiceName)
	defer logCloser.Close()

	application := app.New(context.Background(), log, cfg)

	errCh := make(chan error, 1)
	go func() {
		if err := application.HTTPSrv.Run(); err != nil {
			errCh <- err
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)

	select {
	case err := <-errCh:
		log.Error("server failed to start", "error", err)
	case <-stop:
		log.Info("shutdown signal received")
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	if err := application.HTTPSrv.Shutdown(shutdownCtx); err != nil {
		log.Error("failed to shutdown application", "error", err)
	}

	log.Info("gracefully stopped")
}
