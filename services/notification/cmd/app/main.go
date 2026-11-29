package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/GrabIt-org/grabit-backend/services/notification/internal/app"
	"github.com/GrabIt-org/grabit-backend/services/notification/internal/config"
	"github.com/GrabIt-org/grabit-backend/services/notification/internal/logger"
)

func main() {
	cfg := config.MustLoad()

	log, logCloser := logger.New(cfg.ServiceName)
	defer logCloser.Close()

	application := app.New(context.Background(), log, cfg)

	errCh := make(chan error, 1)
	go func() {
		if err := application.GRPCSrv.Run(); err != nil {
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

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), cfg.GRPC.ShutdownTimeout)
	defer shutdownCancel()

	application.GRPCSrv.Stop(shutdownCtx)
	application.Shutdown()
	log.Info("gracefully stopped")
}
