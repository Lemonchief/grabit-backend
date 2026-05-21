package app

import (
	"context"
	"log/slog"

	httpserver "github.com/GrabIt-org/grabit-backend/services/bff/internal/app/http"
	client "github.com/GrabIt-org/grabit-backend/services/bff/internal/client/keycloak"
	rentclient "github.com/GrabIt-org/grabit-backend/services/bff/internal/client/rent"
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

	// Rent Service gRPC client (optional — nil-safe in RentHandler)
	var rentClient *rentclient.Client
	if cfg.RentService.Addr != "" {
		rentClient, err = rentclient.New(cfg.RentService.Addr)
		if err != nil {
			log.Error("failed to connect to rent service", "error", err, "addr", cfg.RentService.Addr)
			panic(err)
		}
		log.Info("rent service client connected", "addr", cfg.RentService.Addr)
	}

	ssoService := service.NewSsoService(log, kcClient, repo, userClient)
	ssoMiddleware := transport.NewSSOMiddleware(log, ssoService)
	ssoHandler := transport.NewSSOHandler(log, ssoService, kcClient)

	userHandler := transport.NewUserHandler(log, userClient, ssoService, rentClient)
	rentHandler := transport.NewRentHandler(log, rentClient)

	appRouter := transport.NewRouter(log, cfg.HTTP.AllowedOrigins, ssoHandler, ssoMiddleware, userHandler, rentHandler)
	hTTPServer := httpserver.NewServer(log, cfg.HTTP, appRouter)

	return &App{
		HTTPSrv: hTTPServer,
	}
}
