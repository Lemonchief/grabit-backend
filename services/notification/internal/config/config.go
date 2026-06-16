package config

import (
	"flag"
	"os"
	"time"

	"github.com/ilyakaznacheev/cleanenv"
)

type Config struct {
	ServiceName string            `yaml:"service_name" env-default:"notification_service"`
	Env         string            `yaml:"env" env-default:"local"`
	GRPC        GRPCConfig        `yaml:"grpc"`
	Postgres    PostgresConfig    `yaml:"postgres"`
	RabbitMQ    RabbitMQConfig    `yaml:"rabbitmq"`
	Keycloak    KeycloakConfig    `yaml:"keycloak"`
	UserService UserServiceConfig `yaml:"user_service"`
	SMTP        SMTPConfig        `yaml:"smtp"`
	VAPID       VAPIDConfig       `yaml:"vapid"`
	Firebase    FirebaseConfig    `yaml:"firebase"`
}

type GRPCConfig struct {
	Host            string        `yaml:"host" env-default:"0.0.0.0"`
	Port            string        `yaml:"port" env-default:"50053"`
	ShutdownTimeout time.Duration `yaml:"shutdown_timeout" env-default:"10s"`
}

type PostgresConfig struct {
	DSN      string `yaml:"dsn" env:"NOTIFICATION_DB_DSN" env-required:"true"`
	MaxConns int32  `yaml:"max_conns" env-default:"10"`
}

type RabbitMQConfig struct {
	URL           string        `yaml:"url" env:"RABBITMQ_URL" env-required:"true"`
	ReconnectWait time.Duration `yaml:"reconnect_wait" env-default:"5s"`
}

type KeycloakConfig struct {
	JWKSUrl        string        `yaml:"jwks_url" env:"KEYCLOAK_JWKS_URL" env-required:"true"`
	JWKSRefreshTTL time.Duration `yaml:"jwks_refresh_ttl" env-default:"1h"`
}

type UserServiceConfig struct {
	Addr string `yaml:"addr" env:"USER_SERVICE_ADDR" env-default:"user:50051"`
}

type SMTPConfig struct {
	Host     string `yaml:"host" env:"SMTP_HOST" env-default:"mailhog"`
	Port     int    `yaml:"port" env:"SMTP_PORT" env-default:"1025"`
	From     string `yaml:"from" env:"SMTP_FROM" env-default:"noreply@grabit.test"`
	User     string `yaml:"user" env:"SMTP_USER"`
	Password string `yaml:"password" env:"SMTP_PASSWORD"`
}

type VAPIDConfig struct {
	PublicKey  string `yaml:"public_key" env:"VAPID_PUBLIC_KEY" env-required:"true"`
	PrivateKey string `yaml:"private_key" env:"VAPID_PRIVATE_KEY" env-required:"true"`
	Subject    string `yaml:"subject" env:"VAPID_SUBJECT" env-default:"mailto:noreply@grabit.test"`
}

type FirebaseConfig struct {
	CredentialsJSON string `yaml:"credentials_json" env:"FIREBASE_CREDENTIALS_JSON"`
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
