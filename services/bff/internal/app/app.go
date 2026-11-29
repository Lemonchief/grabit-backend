package app

import (
	"context"
	"log/slog"

	httpserver "github.com/GrabIt-org/grabit-backend/services/bff/internal/app/http"
	chatclient "github.com/GrabIt-org/grabit-backend/services/bff/internal/client/chat"
	client "github.com/GrabIt-org/grabit-backend/services/bff/internal/client/keycloak"
	notificationclient "github.com/GrabIt-org/grabit-backend/services/bff/internal/client/notification"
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

	kcClient, err := client.NewKeycloakClient(cfg.Keycloak)
	if err != nil {
		log.Error("failed to init keycloak client", "error", err)
		panic(err)
	}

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

	// Notification Service gRPC client (optional — nil-safe in NotificationHandler)
	var notificationClient *notificationclient.Client
	if cfg.NotificationService.Addr != "" {
		notificationClient, err = notificationclient.New(cfg.NotificationService.Addr)
		if err != nil {
			log.Error("failed to connect to notification service", "error", err, "addr", cfg.NotificationService.Addr)
			panic(err)
		}
		log.Info("notification service client connected", "addr", cfg.NotificationService.Addr)
	}

	// Chat Service gRPC client (optional)
	var chatClient *chatclient.Client
	if cfg.ChatService.Addr != "" {
		chatClient, err = chatclient.New(cfg.ChatService.Addr)
		if err != nil {
			log.Error("failed to connect to chat service", "error", err, "addr", cfg.ChatService.Addr)
			panic(err)
		}
		log.Info("chat service client connected", "addr", cfg.ChatService.Addr)
	}

	ssoService := service.NewSsoService(log, kcClient, repo, userClient)
	ssoMiddleware := transport.NewSSOMiddleware(log, ssoService)
	ssoHandler := transport.NewSSOHandler(log, ssoService, kcClient)

	userHandler := transport.NewUserHandler(log, userClient, ssoService, rentClient)
	rentHandler := transport.NewRentHandler(log, rentClient)
	if chatClient != nil {
		rentHandler.WithChat(chatClient)
	}
	notificationHandler := transport.NewNotificationHandler(log, notificationClient)
	chatHandler := transport.NewChatHandler(log, chatClient, rentClient, userClient)
	subscriptionHandler := transport.NewSubscriptionHandler(log, userClient)
	adminHandler := transport.NewAdminHandler(log, userClient, rentClient, kcClient, ssoService)

	appRouter := transport.NewRouter(log, cfg.HTTP.AllowedOrigins, ssoHandler, ssoMiddleware, userHandler, rentHandler, notificationHandler, chatHandler, subscriptionHandler, adminHandler)
	hTTPServer := httpserver.NewServer(log, cfg.HTTP, appRouter)

	return &App{
		HTTPSrv: hTTPServer,
	}
}
