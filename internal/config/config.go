package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds every environment-driven setting for the service.
type Config struct {
	Port                string
	DatabaseURL         string
	JWTSecret           string
	AccessTokenTTL      time.Duration
	LaunchTokenTTL      time.Duration
	SessionTTL          time.Duration
	GameStorageDir      string
	GamePublicURL       string // absolute base URL for game assets; defaults to /game-assets
	WebDir              string
	SDKScriptDir        string
	MaxUploadBytes      int64
	MaxExtractBytes     int64
	MaxZipEntries       int
	MaxEventsPerSession int
	PointsEngineURL     string
	PointsEngineToken   string
	PointsEnginePath    string
	PointsEngineTimeout time.Duration
	WorkerInterval      time.Duration
	MaxAwardAttempts    int
	CORSOrigins         []string
	BootstrapEmail      string
	BootstrapPassword   string
	LogLevel            string
	TrustedProxy        bool
	IframeSandbox       string
	PlatformOrigin      string
}

func Load() (*Config, error) {
	c := &Config{
		Port:                env("PORT", "8080"),
		DatabaseURL:         env("DATABASE_URL", "postgres://game_platform:game_platform@localhost:5432/game_platform?sslmode=disable"),
		JWTSecret:           env("JWT_SECRET", ""),
		AccessTokenTTL:      envDuration("ACCESS_TOKEN_TTL", 24*time.Hour),
		LaunchTokenTTL:      envDuration("LAUNCH_TOKEN_TTL", 10*time.Minute),
		SessionTTL:          envDuration("SESSION_TTL", 3*time.Hour),
		GameStorageDir:      env("GAME_STORAGE_DIR", "./data/games"),
		GamePublicURL:       strings.TrimRight(env("GAME_PUBLIC_BASE_URL", ""), "/"),
		WebDir:              env("WEB_DIR", "./web"),
		SDKScriptDir:        env("SDK_DIR", "./sdk/javascript"),
		MaxUploadBytes:      envInt64("MAX_UPLOAD_BYTES", 200<<20),
		MaxExtractBytes:     envInt64("MAX_EXTRACT_BYTES", 500<<20),
		MaxZipEntries:       envInt("MAX_ZIP_ENTRIES", 5000),
		MaxEventsPerSession: envInt("MAX_EVENTS_PER_SESSION", 500),
		PointsEngineURL:     strings.TrimRight(env("POINTS_ENGINE_URL", ""), "/"),
		PointsEngineToken:   env("POINTS_ENGINE_TOKEN", ""),
		PointsEnginePath:    env("POINTS_ENGINE_AWARD_PATH", "/internal/v1/awards"),
		PointsEngineTimeout: envDuration("POINTS_ENGINE_TIMEOUT", 10*time.Second),
		WorkerInterval:      envDuration("AWARD_WORKER_INTERVAL", 2*time.Second),
		MaxAwardAttempts:    envInt("MAX_AWARD_ATTEMPTS", 8),
		CORSOrigins:         splitCSV(env("CORS_ORIGINS", "http://localhost:8080")),
		BootstrapEmail:      env("BOOTSTRAP_ADMIN_EMAIL", ""),
		BootstrapPassword:   env("BOOTSTRAP_ADMIN_PASSWORD", ""),
		LogLevel:            env("LOG_LEVEL", "info"),
		TrustedProxy:        envBool("TRUST_PROXY", false),
		IframeSandbox:       env("GAME_IFRAME_SANDBOX", "allow-scripts allow-pointer-lock allow-downloads"),
		PlatformOrigin:      strings.TrimRight(env("PLATFORM_ORIGIN", ""), "/"),
	}

	if c.JWTSecret == "" {
		return nil, fmt.Errorf("JWT_SECRET is required")
	}
	if len(c.JWTSecret) < 16 {
		return nil, fmt.Errorf("JWT_SECRET must be at least 16 characters")
	}
	if c.LaunchTokenTTL > c.SessionTTL {
		return nil, fmt.Errorf("LAUNCH_TOKEN_TTL cannot exceed SESSION_TTL")
	}
	if c.BootstrapEmail != "" && c.BootstrapPassword == "" {
		return nil, fmt.Errorf("BOOTSTRAP_ADMIN_PASSWORD is required when BOOTSTRAP_ADMIN_EMAIL is set")
	}
	return c, nil
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) time.Duration {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		d, err := time.ParseDuration(v)
		if err == nil {
			return d
		}
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		n, err := strconv.Atoi(v)
		if err == nil {
			return n
		}
	}
	return fallback
}

func envInt64(key string, fallback int64) int64 {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err == nil {
			return n
		}
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		b, err := strconv.ParseBool(v)
		if err == nil {
			return b
		}
	}
	return fallback
}

func splitCSV(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
