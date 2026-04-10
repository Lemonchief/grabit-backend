package config

import (
	"flag"
	"os"
	"time"

	"github.com/ilyakaznacheev/cleanenv"
)

type Config struct {
	ServiceName string         `yaml:"service_name" env-default:"user_service"`
	Env         string         `yaml:"env" env-default:"local"`
	GRPC        GRPCConfig     `yaml:"grpc"`
	Postgres    PostgresConfig `yaml:"postgres"`
	Minio       MinioConfig    `yaml:"minio"`
	RabbitMQ    RabbitMQConfig `yaml:"rabbitmq"`
	Keycloak    KeycloakConfig `yaml:"keycloak"`
	Cleanup     CleanupConfig  `yaml:"cleanup"`
}

type GRPCConfig struct {
	Host            string        `yaml:"host" env-default:"0.0.0.0"`
	Port            string        `yaml:"port" env-default:"50051"`
	ShutdownTimeout time.Duration `yaml:"shutdown_timeout" env-default:"10s"`
}

type PostgresConfig struct {
	DSN            string        `yaml:"dsn" env:"USER_DB_DSN" env-required:"true"`
	MaxConns       int32         `yaml:"max_conns" env-default:"10"`
	ConnectTimeout time.Duration `yaml:"connect_timeout" env-default:"5s"`
}

type MinioConfig struct {
	Endpoint  string `yaml:"endpoint" env:"MINIO_ENDPOINT" env-default:"localhost:9000"`
	AccessKey string `yaml:"access_key" env:"MINIO_ACCESS_KEY" env-required:"true"`
	SecretKey string `yaml:"secret_key" env:"MINIO_SECRET_KEY" env-required:"true"`
	Bucket    string `yaml:"bucket" env-default:"avatars"`
	UseSSL    bool   `yaml:"use_ssl" env-default:"false"`
	// Публичный URL для формирования avatar_url в ответах.
	// В dev: http://localhost:9000, в prod: https://storage.example.com
	PublicEndpoint string `yaml:"public_endpoint" env:"MINIO_PUBLIC_ENDPOINT" env-default:"http://localhost:9000"`
}

type RabbitMQConfig struct {
	URL           string        `yaml:"url" env:"RABBITMQ_URL" env-required:"true"`
	ReconnectWait time.Duration `yaml:"reconnect_wait" env-default:"5s"`
}

type KeycloakConfig struct {
	// URL к JWKS-endpoint Keycloak: https://keycloak.host/realms/grabit/protocol/openid-connect/certs
	JWKSUrl        string        `yaml:"jwks_url" env:"KEYCLOAK_JWKS_URL" env-required:"true"`
	JWKSRefreshTTL time.Duration `yaml:"jwks_refresh_ttl" env-default:"1h"`
}

type CleanupConfig struct {
	// Через сколько дней удалять незавершённые регистрации
	IncompleteDays int           `yaml:"incomplete_days" env-default:"7"`
	Interval       time.Duration `yaml:"interval" env-default:"24h"`
}

func MustLoad() *Config {
	configPath := fetchConfigPath()
	if configPath == "" {
		panic("config path is empty")
	}
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		panic("config file does not exist: " + configPath)
	}
	var cfg Config
	if err := cleanenv.ReadConfig(configPath, &cfg); err != nil {
		panic("cannot read config: " + err.Error())
	}
	return &cfg
}

func fetchConfigPath() string {
	var res string
	flag.StringVar(&res, "config", "", "path to config file")
	flag.Parse()
	if res == "" {
		res = os.Getenv("CONFIG_PATH")
	}
	return res
}
