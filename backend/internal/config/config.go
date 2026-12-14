package config

import (
	"os"
	"time"
)

type Config struct {
	Environment string
	HTTPAddr string
	DatabaseURL string
	ShutdownTimeout time.Duration
}

func Load() Config {
	return Config{
		Environment: get("NETCORE_ENV", "development"),
		HTTPAddr: get("NETCORE_HTTP_ADDR", ":8080"),
		DatabaseURL: get("NETCORE_DATABASE_URL", "postgres://netcore:netcore_dev_password@localhost:5432/netcore?sslmode=disable"),
		ShutdownTimeout: getDuration("NETCORE_SHUTDOWN_TIMEOUT", 10*time.Second),
	}
}

func get(key, fallback string) string {
	if value := os.Getenv(key); value != "" { return value }
	return fallback
}

func getDuration(key string, fallback time.Duration) time.Duration {
	value := os.Getenv(key)
	if value == "" { return fallback }
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed <= 0 { return fallback }
	return parsed
}
