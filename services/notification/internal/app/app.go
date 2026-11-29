package app

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	pb "github.com/GrabIt-org/grabit-backend/gen/notification"
	grpcserver "github.com/GrabIt-org/grabit-backend/services/notification/internal/app/grpc"
	"github.com/GrabIt-org/grabit-backend/services/notification/internal/client/email"
	fcmclient "github.com/GrabIt-org/grabit-backend/services/notification/internal/client/fcm"
	notifrabbitmq "github.com/GrabIt-org/grabit-backend/services/notification/internal/client/rabbitmq"
	userclient "github.com/GrabIt-org/grabit-backend/services/notification/internal/client/user"
	webpushclient "github.com/GrabIt-org/grabit-backend/services/notification/internal/client/webpush"
	"github.com/GrabIt-org/grabit-backend/services/notification/internal/config"
	"github.com/GrabIt-org/grabit-backend/services/notification/internal/repository/postgres"
	"github.com/GrabIt-org/grabit-backend/services/notification/internal/service"
	transport "github.com/GrabIt-org/grabit-backend/services/notification/internal/transport/grpc"
	"github.com/GrabIt-org/grabit-backend/services/notification/migrations"
	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"
	googlegrpc "google.golang.org/grpc"
)

type App struct {
	GRPCSrv    *grpcserver.Server
	userClient *userclient.Client
	cancel     context.CancelFunc
	log        *slog.Logger
}

// vapidKeys implements transport.VAPIDKeyProvider.
type vapidKeys struct{ publicKey string }

func (v *vapidKeys) PublicKey() string { return v.publicKey }

// userContactAdapter adapts userclient.Client to service.ContactGetter.
type userContactAdapter struct{ client *userclient.Client }

func (a *userContactAdapter) GetContactByUserID(ctx context.Context, userID string) (service.Contact, error) {
	resp, err := a.client.GetContactByUserID(ctx, userID)
	if err != nil {
		return service.Contact{}, err
	}
	return service.Contact{
		UserID:    resp.UserId,
		Email:     resp.Email,
		FirstName: resp.FirstName,
		LastName:  resp.LastName,
	}, nil
}

func New(ctx context.Context, log *slog.Logger, cfg *config.Config) *App {
	// ── 1. Postgres ──────────────────────────────────────────────────────────
	pool, err := pgxpool.New(ctx, cfg.Postgres.DSN)
	if err != nil {
		log.Error("failed to connect to postgres", "error", err)
		panic(err)
	}
	if err = pool.Ping(ctx); err != nil {
		log.Error("postgres ping failed", "error", err)
		panic(err)
	}

	// ── 2. Migrations ────────────────────────────────────────────────────────
	if err = runMigrations(cfg.Postgres.DSN, log); err != nil {
		log.Error("migrations failed", "error", err)
		panic(err)
	}

	// ── 3. User Service gRPC client ──────────────────────────────────────────
	userClient, err := userclient.New(cfg.UserService.Addr)
	if err != nil {
		log.Error("failed to connect to user service", "error", err)
		panic(err)
	}

	// ── 4. JWKS (Keycloak) ───────────────────────────────────────────────────
	jwks, err := keyfunc.NewDefaultCtx(ctx, []string{cfg.Keycloak.JWKSUrl})
	if err != nil {
		log.Error("failed to init JWKS client", "error", err)
		panic(err)
	}

	// ── 5. Delivery clients ──────────────────────────────────────────────────
	emailClient := email.NewClient(cfg.SMTP.Host, cfg.SMTP.Port, cfg.SMTP.From, cfg.SMTP.User, cfg.SMTP.Password)
	webpushClient := webpushclient.NewClient(cfg.VAPID.PublicKey, cfg.VAPID.PrivateKey, cfg.VAPID.Subject)

	var fcmSender service.FCMSender
	if cfg.Firebase.CredentialsJSON != "" {
		fcmSender, err = fcmclient.NewClient(ctx, cfg.Firebase.CredentialsJSON)
		if err != nil {
			log.Error("failed to init FCM client", "error", err)
			panic(err)
		}
	} else {
		log.Warn("FIREBASE_CREDENTIALS_JSON not set, FCM push disabled")
	}

	// ── 6. Repository & Service ──────────────────────────────────────────────
	repo := postgres.New(pool)
	svc := service.New(log, repo, &userContactAdapter{client: userClient}, emailClient, webpushClient, fcmSender)

	// ── 7. gRPC handler + server ─────────────────────────────────────────────
	handler := transport.NewHandler(log, svc, &vapidKeys{publicKey: cfg.VAPID.PublicKey})

	grpcSrv := grpcserver.NewServer(log, cfg.GRPC.Port,
		googlegrpc.ChainUnaryInterceptor(
			transport.AuthInterceptor(jwks),
		),
	)
	pb.RegisterNotificationServiceServer(grpcSrv.GRPCServer(), handler)

	// ── 8. RabbitMQ consumer ─────────────────────────────────────────────────
	consumerCtx, cancel := context.WithCancel(ctx)
	consumer := notifrabbitmq.NewConsumer(cfg.RabbitMQ.URL, cfg.RabbitMQ.ReconnectWait, log, svc)
	go consumer.Run(consumerCtx)

	return &App{GRPCSrv: grpcSrv, userClient: userClient, cancel: cancel, log: log}
}

func (a *App) Shutdown() {
	a.cancel()
	if err := a.userClient.Close(); err != nil {
		a.log.Error("failed to close user service client", "error", err)
	}
}

func runMigrations(dsn string, log *slog.Logger) error {
	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("iofs.New: %w", err)
	}

	migrDSN := "pgx5://" + strings.TrimPrefix(strings.TrimPrefix(dsn, "postgresql://"), "postgres://")

	m, err := migrate.NewWithSourceInstance("iofs", src, migrDSN)
	if err != nil {
		return fmt.Errorf("migrate.New: %w", err)
	}
	defer func() {
		srcErr, dbErr := m.Close()
		if srcErr != nil {
			log.Warn("migrate source close error", "error", srcErr)
		}
		if dbErr != nil {
			log.Warn("migrate db close error", "error", dbErr)
		}
	}()

	if err = m.Up(); err != nil && err != migrate.ErrNoChange {
		return fmt.Errorf("m.Up: %w", err)
	}

	log.Info("migrations applied")
	return nil
}
