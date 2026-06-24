package config

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// Config holds all application configuration loaded from environment variables.
type Config struct {
	DatabaseURL         string
	SessionSecret       string
	PhotosDir           string
	WorkerScanInterval  time.Duration
	ServerPort          string
	SeedAdminUsername   string
	SeedAdminPassword   string
	CORSAllowedOrigin   string
	LogLevel            string
	SessionCookieSecure bool
	WorkerToken         string
}

// Load reads configuration from .env (if present) and environment variables.
func Load() (*Config, error) {
	_ = godotenv.Load()

	interval, err := parseDuration("WORKER_SCAN_INTERVAL", 30*time.Second)
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		DatabaseURL:         require("DATABASE_URL"),
		SessionSecret:       require("SESSION_SECRET"),
		PhotosDir:           getDefault("PHOTOS_DIR", "./data/photos"),
		WorkerScanInterval:  interval,
		ServerPort:          getDefault("SERVER_PORT", "8080"),
		SeedAdminUsername:   getDefault("SEED_ADMIN_USERNAME", "admin"),
		SeedAdminPassword:   require("SEED_ADMIN_PASSWORD"),
		CORSAllowedOrigin:   os.Getenv("CORS_ALLOWED_ORIGIN"),
		LogLevel:            getDefault("LOG_LEVEL", "info"),
		SessionCookieSecure: parseBool("SESSION_COOKIE_SECURE", false),
		WorkerToken:         require("WORKER_TOKEN"),
	}

	if err := cfg.validate(); err != nil {
		return nil, err
	}

	return cfg, nil
}

func (c *Config) validate() error {
	if c.DatabaseURL == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}
	if c.SessionSecret == "" {
		return fmt.Errorf("SESSION_SECRET is required")
	}
	if c.SeedAdminPassword == "" {
		return fmt.Errorf("SEED_ADMIN_PASSWORD is required")
	}
	return nil
}

func require(key string) string {
	return os.Getenv(key)
}

func getDefault(key, defaultValue string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultValue
}

func parseDuration(key string, defaultValue time.Duration) (time.Duration, error) {
	v := os.Getenv(key)
	if v == "" {
		return defaultValue, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %w", key, err)
	}
	return d, nil
}

func parseBool(key string, defaultValue bool) bool {
	v := strings.ToLower(os.Getenv(key))
	if v == "" {
		return defaultValue
	}
	return v == "true" || v == "1" || v == "yes"
}
