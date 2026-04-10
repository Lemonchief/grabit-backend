package app

import (
	"context"
	httpserver "github.com/GrabIt-org/grabit-backend/services/bff/internal/app/http"
	client "github.com/GrabIt-org/grabit-backend/services/bff/internal/client/keycloak"
	"github.com/GrabIt-org/grabit-backend/services/bff/internal/config"
	repository "github.com/GrabIt-org/grabit-backend/services/bff/internal/repository/redis"
	"github.com/GrabIt-org/grabit-backend/services/bff/internal/service"
	transport "github.com/GrabIt-org/grabit-backend/services/bff/internal/transport/http"
	"log/slog"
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

	ssoService := service.NewSsoService(log, kcClient, repo)

	// 5. Инициализация Middleware (Безопасность)
	ssoMiddleware := transport.NewSSOMiddleware(log, ssoService)

	// 6. Инициализация транспортного уровня (Handlers & Router)
	ssoHandler := transport.NewSSOHandler(log, ssoService, kcClient)

	// Передаем хендлеры и мидлвару в роутер
	appRouter := transport.NewRouter(log, ssoHandler, ssoMiddleware)

	// 7. Сборка HTTP сервера
	hTTPServer := httpserver.NewServer(log, cfg.HTTP, appRouter)

	return &App{
		HTTPSrv: hTTPServer,
	}
}
