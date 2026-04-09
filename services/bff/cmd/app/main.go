package main

import (
	"context"
	"github.com/GrabIt-org/grabit-backend/services/bff/internal/app"
	"github.com/GrabIt-org/grabit-backend/services/bff/internal/config"
	"github.com/GrabIt-org/grabit-backend/services/bff/internal/logger"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	cfg := config.MustLoad()

	log := logger.New()

	ctx := context.TODO()
	//defer cancel()

	application := app.New(ctx, log, cfg)

	go application.HTTPSrv.MustRun()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)

	<-stop

	if err := application.HTTPSrv.Shutdown(ctx); err != nil {
		log.Error("failed to shutdown application", "err", err)
		panic(err)
	}

	log.Info("gracefully stopped")
}
