package config

import (
	"reflect"
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	for _, k := range []string{
		"PORT", "GCP_PROJECT_ID", "PUBSUB_TOPIC_ID", "OTEL_EXPORTER_OTLP_ENDPOINT",
		"OTEL_EXPORTER_OTLP_INSECURE", "OTEL_SERVICE_NAME", "SERVICE_VERSION",
		"RATE_LIMIT_PER_MINUTE", "RATE_LIMIT_BURST", "MAX_BODY_BYTES",
		"PUBLISH_TIMEOUT_MS", "SHUTDOWN_DRAIN_DELAY_MS", "TRUSTED_PROXY_HOPS",
		"SESSION_SALT_SECRET", "ALLOWED_ORIGINS",
	} {
		t.Setenv(k, "")
	}

	cfg := Load()
	if cfg.Port != "8080" {
		t.Errorf("expected default port 8080, got %q", cfg.Port)
	}
	if cfg.TrustedProxyHops != 2 {
		t.Errorf("expected default TrustedProxyHops=2, got %d", cfg.TrustedProxyHops)
	}
	if cfg.ShutdownDrainDelay != 5*time.Second {
		t.Errorf("expected default ShutdownDrainDelay=5s, got %v", cfg.ShutdownDrainDelay)
	}
	if cfg.RateLimitPerMinute != 30 || cfg.RateLimitBurst != 10 {
		t.Errorf("unexpected rate limit defaults: %d / %d", cfg.RateLimitPerMinute, cfg.RateLimitBurst)
	}
}

func TestLoadOverridesIncludingZeroValues(t *testing.T) {
	t.Setenv("PORT", "9090")
	t.Setenv("TRUSTED_PROXY_HOPS", "0")
	t.Setenv("SHUTDOWN_DRAIN_DELAY_MS", "0")
	t.Setenv("RATE_LIMIT_PER_MINUTE", "-5") // invalid positive int -> fallback 30
	t.Setenv("ALLOWED_ORIGINS", " https://BikramSarkar.space/ , http://localhost:8080/ ")
	t.Setenv("SESSION_SALT_SECRET", "top-secret")

	cfg := Load()
	if cfg.Port != "9090" {
		t.Errorf("expected port 9090, got %q", cfg.Port)
	}
	if cfg.TrustedProxyHops != 0 {
		t.Errorf("expected TrustedProxyHops=0 to be honored, got %d", cfg.TrustedProxyHops)
	}
	if cfg.ShutdownDrainDelay != 0 {
		t.Errorf("expected ShutdownDrainDelay=0 to be honored, got %v", cfg.ShutdownDrainDelay)
	}
	if cfg.RateLimitPerMinute != 30 {
		t.Errorf("expected negative rate limit to fall back to 30, got %d", cfg.RateLimitPerMinute)
	}
	wantOrigins := []string{"https://bikramsarkar.space", "http://localhost:8080"}
	if !reflect.DeepEqual(cfg.AllowedOrigins, wantOrigins) {
		t.Errorf("AllowedOrigins = %v, want %v", cfg.AllowedOrigins, wantOrigins)
	}
	if cfg.SessionSaltSecret != "top-secret" {
		t.Errorf("expected SessionSaltSecret to be populated")
	}
}
