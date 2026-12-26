package config

import (
	"os"
	"testing"
)

func TestConfigLoadDefaults(t *testing.T) {
	// Clear any existing env vars for deterministic testing
	_ = os.Unsetenv("SERVER_PORT")
	_ = os.Unsetenv("DB_PORT")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("expected no error loading config, got %v", err)
	}

	if cfg.Server.Port != "8080" {
		t.Errorf("expected default server port 8080, got %s", cfg.Server.Port)
	}

	if cfg.Database.Port != "5433" {
		t.Errorf("expected default DB port 5433, got %s", cfg.Database.Port)
	}

	expectedDSN := "postgres://postgres:postgrespassword@localhost:5433/crm_db?sslmode=disable"
	if cfg.Database.DSN() != expectedDSN {
		t.Errorf("expected DSN %q, got %q", expectedDSN, cfg.Database.DSN())
	}
}

func TestConfigLoadCustomEnv(t *testing.T) {
	t.Setenv("SERVER_PORT", "9090")
	t.Setenv("DB_PORT", "5432")
	t.Setenv("DB_NAME", "custom_crm")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("expected no error loading config, got %v", err)
	}

	if cfg.Server.Port != "9090" {
		t.Errorf("expected custom server port 9090, got %s", cfg.Server.Port)
	}

	if cfg.Database.Port != "5432" {
		t.Errorf("expected custom DB port 5432, got %s", cfg.Database.Port)
	}

	if cfg.Database.Name != "custom_crm" {
		t.Errorf("expected custom DB name custom_crm, got %s", cfg.Database.Name)
	}
}

func TestConfigRejectsWeakJWTSecretInProduction(t *testing.T) {
	t.Setenv("SERVER_ENV", "production")

	for _, secret := range []string{defaultJWTSecret, "too-short-secret"} {
		t.Setenv("JWT_SECRET", secret)
		if _, err := Load(); err == nil {
			t.Errorf("expected production config with JWT_SECRET %q to be rejected", secret)
		}
	}

	t.Setenv("JWT_SECRET", "0123456789abcdef0123456789abcdef0123456789abcdef")
	if _, err := Load(); err != nil {
		t.Errorf("expected strong JWT_SECRET to be accepted, got %v", err)
	}
}

func TestConfigAllowsDefaultSecretInDevelopment(t *testing.T) {
	t.Setenv("SERVER_ENV", "development")
	t.Setenv("JWT_SECRET", defaultJWTSecret)
	if _, err := Load(); err != nil {
		t.Errorf("expected development config to load, got %v", err)
	}
}

func TestConfigParsesCORSOrigins(t *testing.T) {
	t.Setenv("CORS_ALLOWED_ORIGINS", " https://pos.example.tj , https://admin.example.tj ,")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	want := []string{"https://pos.example.tj", "https://admin.example.tj"}
	if len(cfg.Server.CORSAllowedOrigins) != len(want) {
		t.Fatalf("got %v, want %v", cfg.Server.CORSAllowedOrigins, want)
	}
	for i := range want {
		if cfg.Server.CORSAllowedOrigins[i] != want[i] {
			t.Errorf("origin %d: got %q, want %q", i, cfg.Server.CORSAllowedOrigins[i], want[i])
		}
	}
}
