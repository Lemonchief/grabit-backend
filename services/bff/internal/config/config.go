package config

import (
	"flag"
	"github.com/ilyakaznacheev/cleanenv"
	"os"
	"time"
)

type Config struct {
	ServiceName         string                    `yaml:"service_name" env:"SERVICE_NAME" env-default:"auth_service"`
	Env                 string                    `yaml:"env" env-default:"local"`
	HTTP                HTTPConfig                `yaml:"http"`
	Redis               RedisConfig               `yaml:"redis"`
	Keycloak            KeycloakConfig            `yaml:"keycloak"`
	UserService         UserServiceConfig         `yaml:"user_service"`
	RentService         RentServiceConfig         `yaml:"rent_service"`
	NotificationService NotificationServiceConfig `yaml:"notification_service"`
	ChatService         ChatServiceConfig         `yaml:"chat_service"`
}

type HTTPConfig struct {
	Host           string        `yaml:"host"`
	Port           string        `yaml:"port"`
	ReadTimeout    time.Duration `yaml:"read_timeout"`
	WriteTimeout   time.Duration `yaml:"write_timeout"`
	IdleTimeout    time.Duration `yaml:"idle_timeout"`
	AllowedOrigins []string      `yaml:"allowed_origins"`
}

type RedisConfig struct {
	Host         string        `yaml:"host" env-default:"localhost"`
	Port         string        `yaml:"port" env-default:"6379"`
	Password     string        `yaml:"password" env:"REDIS_PASSWORD"`
	User         string        `yaml:"user" env:"REDIS_USER"`
	DB           int           `yaml:"db" env-default:"0"`
	MaxRetries   int           `yaml:"max_retries" env-default:"3"`
	DialTimeout  time.Duration `yaml:"dial_timeout" env-default:"5s"`
	ReadTimeout  time.Duration `yaml:"read_timeout" env-default:"3s"`
	WriteTimeout time.Duration `yaml:"write_timeout" env-default:"3s"`
	PoolSize     int           `yaml:"pool_size" env-default:"10"`
}

type KeycloakConfig struct {
	BaseURL     string              `yaml:"base_url"`
	InternalURL string              `yaml:"internal_url"`
	Web         WebClientConfig     `yaml:"web"`
	Mobile      MobileClientConfig  `yaml:"mobile"`
	Admin       KeycloakAdminConfig `yaml:"admin"`
}

type KeycloakAdminConfig struct {
	Username string `yaml:"username" env:"KEYCLOAK_ADMIN_USERNAME" env-default:"admin"`
	Password string `yaml:"password" env:"KEYCLOAK_ADMIN_PASSWORD" env-required:"true"`
}

type WebClientConfig struct {
	ClientID     string `yaml:"client_id"`
	ClientSecret string `yaml:"client_secret" env:"KEYCLOAK_WEB_SECRET" env-required:"true"`
	RedirectURL  string `yaml:"redirect_url"`
}

type MobileClientConfig struct {
	ClientID     string `yaml:"client_id"`
	ClientSecret string `yaml:"client_secret" env:"KEYCLOAK_MOBILE_SECRET" env-required:"true"`
	RedirectURL  string `yaml:"redirect_url"`
}

type UserServiceConfig struct {
	Addr string `yaml:"addr" env:"USER_SERVICE_ADDR" env-default:"localhost:50051"`
}

type RentServiceConfig struct {
	Addr string `yaml:"addr" env:"RENT_SERVICE_ADDR" env-default:"localhost:50052"`
}

type NotificationServiceConfig struct {
	Addr string `yaml:"addr" env:"NOTIFICATION_SERVICE_ADDR" env-default:"localhost:50053"`
}

type ChatServiceConfig struct {
	Addr string `yaml:"addr" env:"CHAT_SERVICE_ADDR" env-default:"localhost:50054"`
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

// fetchConfigPath fetches config path from command line flag or environment variable.
// Priority: flag > env > default.
// Default value is empty string.
func fetchConfigPath() string {
	var res string

	flag.StringVar(&res, "config", "", "path to config file")
	flag.Parse()

	if res == "" {
		res = os.Getenv("CONFIG_PATH")
	}

	return res
}
