package config

import (
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// Config holds all configuration parameters for the application.
type Config struct {
	Server   ServerConfig
	Database DatabaseConfig
	Redis    RedisConfig
	Auth     AuthConfig
}

// ServerConfig contains HTTP server configuration.
type ServerConfig struct {
	Port     string
	Env      string
	Timezone string // IANA name used for business days (reports, date filters)
	// CORSAllowedOrigins lists browser origins allowed to call the API.
	// "*" allows any origin (development only).
	CORSAllowedOrigins []string
	ReadTimeout        time.Duration
	WriteTimeout       time.Duration
	IdleTimeout        time.Duration
}

// DatabaseConfig contains PostgreSQL connection settings.
type DatabaseConfig struct {
	Host            string
	Port            string
	User            string
	Password        string
	Name            string
	SSLMode         string
	MaxConns        int32
	MinConns        int32
	MaxConnLifetime time.Duration
	MaxConnIdleTime time.Duration
}

// DSN builds the PostgreSQL connection string.
func (d DatabaseConfig) DSN() string {
	return fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=%s",
		d.User, d.Password, d.Host, d.Port, d.Name, d.SSLMode)
}

// RedisConfig contains Redis connection settings.
type RedisConfig struct {
	Addr     string
	Password string
	DB       int
}

// AuthConfig contains authentication and JWT settings.
type AuthConfig struct {
	JWTSecret     string
	AdminPhone    string
	AdminPassword string
}

// Load reads configuration from environment variables (and optional .env file).
func Load() (*Config, error) {
	// Attempt to load .env file; ignore if missing
	_ = godotenv.Load()

	cfg := &Config{
		Server: ServerConfig{
			Port:               getEnv("SERVER_PORT", "8080"),
			Env:                getEnv("SERVER_ENV", "development"),
			Timezone:           getEnv("APP_TIMEZONE", "Asia/Dushanbe"),
			CORSAllowedOrigins: splitList(getEnv("CORS_ALLOWED_ORIGINS", "*")),
			ReadTimeout:        10 * time.Second,
			WriteTimeout:       15 * time.Second,
			IdleTimeout:        60 * time.Second,
		},
		Database: DatabaseConfig{
			Host:            getEnv("DB_HOST", "localhost"),
			Port:            getEnv("DB_PORT", "5433"),
			User:            getEnv("DB_USER", "postgres"),
			Password:        getEnv("DB_PASSWORD", "postgrespassword"),
			Name:            getEnv("DB_NAME", "crm_db"),
			SSLMode:         getEnv("DB_SSLMODE", "disable"),
			MaxConns:        getEnvAsInt32("DB_MAX_CONNS", 25),
			MinConns:        getEnvAsInt32("DB_MIN_CONNS", 5),
			MaxConnLifetime: 1 * time.Hour,
			MaxConnIdleTime: 30 * time.Minute,
		},
		Redis: RedisConfig{
			Addr:     getEnv("REDIS_ADDR", "localhost:6380"),
			Password: getEnv("REDIS_PASSWORD", ""),
			DB:       getEnvAsInt("REDIS_DB", 0),
		},
		Auth: AuthConfig{
			JWTSecret:     getEnv("JWT_SECRET", defaultJWTSecret),
			AdminPhone:    getEnv("ADMIN_PHONE", "+992900000000"),
			AdminPassword: getEnv("ADMIN_PASSWORD", defaultAdminPassword),
		},
	}

	if cfg.Server.Env == "production" {
		if err := cfg.validateProductionSecrets(); err != nil {
			return nil, err
		}
	}

	return cfg, nil
}

const (
	defaultJWTSecret     = "default_crm_secret_key_change_in_production"
	defaultAdminPassword = "AdminPass123!"
	minJWTSecretLength   = 32
)

// validateProductionSecrets refuses to start a production server with
// well-known or weak secrets, since anyone could then forge tokens or log in as owner.
func (c *Config) validateProductionSecrets() error {
	if c.Auth.JWTSecret == defaultJWTSecret || len(c.Auth.JWTSecret) < minJWTSecretLength {
		return fmt.Errorf("JWT_SECRET must be set to a random string of at least %d characters in production", minJWTSecretLength)
	}
	if c.Auth.AdminPassword == defaultAdminPassword {
		// Only used to seed the first owner, so a running store is not blocked.
		log.Println("WARNING: ADMIN_PASSWORD uses the well-known default value; set your own before the first start")
	}
	return nil
}

// splitList parses a comma-separated value, dropping empty entries.
func splitList(val string) []string {
	var out []string
	for _, part := range strings.Split(val, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func getEnv(key, defaultVal string) string {
	if val, ok := os.LookupEnv(key); ok && val != "" {
		return val
	}
	return defaultVal
}

func getEnvAsInt(key string, defaultVal int) int {
	valStr := getEnv(key, "")
	if val, err := strconv.Atoi(valStr); err == nil {
		return val
	}
	return defaultVal
}

func getEnvAsInt32(key string, defaultVal int32) int32 {
	valStr := getEnv(key, "")
	if val, err := strconv.ParseInt(valStr, 10, 32); err == nil {
		return int32(val)
	}
	return defaultVal
}
