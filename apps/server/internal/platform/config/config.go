package config

import (
	"fmt"
	"os"
	"strconv"
)

type Config struct {
	AppEnv      string
	LogLevel    string
	HTTPHost    string
	HTTPPort    int
	WSPort      int
	DatabaseURL string
	RedisURL    string
	JWTSecret   string
	UploadMaxMB int
	S3Endpoint  string
	S3Bucket    string
	S3Region    string
	S3AccessKey string
	S3SecretKey string
	S3UseSSL    bool
}

func FromEnv() (Config, error) {
	cfg := Config{
		AppEnv:      getenv("APP_ENV", "development"),
		LogLevel:    getenv("LOG_LEVEL", "debug"),
		HTTPHost:    getenv("APP_HTTP_HOST", "0.0.0.0"),
		DatabaseURL: getenv("DATABASE_URL", "postgres://worldchannel:change-me-postgres@postgres:5432/worldchannel?sslmode=disable"),
		RedisURL:    getenv("REDIS_URL", "redis://redis:6379/0"),
		JWTSecret:   os.Getenv("JWT_SECRET"),
		S3Endpoint:  getenv("S3_ENDPOINT", "http://minio:9000"),
		S3Bucket:    getenv("S3_BUCKET", "worldchannel-dev"),
		S3Region:    getenv("S3_REGION", "us-east-1"),
		S3AccessKey: getenv("S3_ACCESS_KEY", "minioadmin"),
		S3SecretKey: getenv("S3_SECRET_KEY", "change-me-minio"),
	}

	if cfg.JWTSecret == "" || cfg.JWTSecret == "change-me-jwt-secret" {
		return Config{}, fmt.Errorf("JWT_SECRET must be set to a non-placeholder value")
	}

	httpPort, err := getenvInt("APP_HTTP_PORT", 8080)
	if err != nil {
		return Config{}, fmt.Errorf("parse APP_HTTP_PORT: %w", err)
	}
	cfg.HTTPPort = httpPort

	wsPort, err := getenvInt("APP_WS_PORT", cfg.HTTPPort)
	if err != nil {
		return Config{}, fmt.Errorf("parse APP_WS_PORT: %w", err)
	}
	cfg.WSPort = wsPort

	uploadMaxMB, err := getenvInt("UPLOAD_MAX_MB", 50)
	if err != nil {
		return Config{}, fmt.Errorf("parse UPLOAD_MAX_MB: %w", err)
	}
	cfg.UploadMaxMB = uploadMaxMB

	cfg.S3UseSSL = getenv("S3_USE_SSL", "false") == "true"

	return cfg, nil
}

func (c Config) HTTPAddr() string {
	return fmt.Sprintf("%s:%d", c.HTTPHost, c.HTTPPort)
}

func getenv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func getenvInt(key string, fallback int) (int, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}

	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("invalid integer %q: %w", value, err)
	}

	return parsed, nil
}
