package app

import (
	"context"
	"log/slog"

	httpserver "github.com/GrabIt-org/grabit-backend/services/bff/internal/app/http"
	client "github.com/GrabIt-org/grabit-backend/services/bff/internal/client/keycloak"
	userclient "github.com/GrabIt-org/grabit-backend/services/bff/internal/client/user"
	"github.com/GrabIt-org/grabit-backend/services/bff/internal/config"
	repository "github.com/GrabIt-org/grabit-backend/services/bff/internal/repository/redis"
	"github.com/GrabIt-org/grabit-backend/services/bff/internal/service"
	transport "github.com/GrabIt-org/grabit-backend/services/bff/internal/transport/http"
)

type App struct {
	HTTPSrv *httpserver.Server
}

func New(ctx context.Context, log *slog.Logger, cfg *config.Config) *App {
	repo, err := repository.NewRedisClient(ctx, log, cfg.Redis)
	if err != nil {
		log.Error("failed to init redis", "error", err)
		panic(err)
	}

	kcClient := client.NewKeycloakClient(cfg.Keycloak)

	// User Service gRPC client (optional — nil-safe in SSOService)
	var userClient *userclient.Client
	if cfg.UserService.Addr != "" {
		userClient, err = userclient.New(cfg.UserService.Addr)
		if err != nil {
			log.Error("failed to connect to user service", "error", err, "addr", cfg.UserService.Addr)
			panic(err)
		}
		log.Info("user service client connected", "addr", cfg.UserService.Addr)
	}

	ssoService := service.NewSsoService(log, kcClient, repo, userClient)
	ssoMiddleware := transport.NewSSOMiddleware(log, ssoService)
	ssoHandler := transport.NewSSOHandler(log, ssoService, kcClient)

	userHandler := transport.NewUserHandler(log, userClient, ssoService)

	appRouter := transport.NewRouter(log, ssoHandler, ssoMiddleware, userHandler)
	hTTPServer := httpserver.NewServer(log, cfg.HTTP, appRouter)

	return &App{
		HTTPSrv: hTTPServer,
	}
}
