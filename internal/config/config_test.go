package config

import "testing"

func TestLoadConfigAllowsMissingConnMaxIdleTime(t *testing.T) {
	t.Setenv("INDEX_PRIMARY.ENV", "local")
	t.Setenv("INDEX_SERVER.PORT", "8080")
	t.Setenv("INDEX_SERVER.READ_TIMEOUT", "5")
	t.Setenv("INDEX_SERVER.WRITE_TIMEOUT", "5")
	t.Setenv("INDEX_SERVER.IDLE_TIMEOUT", "60")
	t.Setenv("INDEX_SERVER.CORS_ALLOWED_ORIGINS", "http://localhost")
	t.Setenv("INDEX_DATABASE.HOST", "localhost")
	t.Setenv("INDEX_DATABASE.PORT", "5432")
	t.Setenv("INDEX_DATABASE.USER", "test")
	t.Setenv("INDEX_DATABASE.NAME", "test")
	t.Setenv("INDEX_DATABASE.SSL_MODE", "disable")
	t.Setenv("INDEX_DATABASE.MAX_OPEN_CONNS", "10")
	t.Setenv("INDEX_DATABASE.MAX_IDLE_CONNS", "5")
	t.Setenv("INDEX_DATABASE.CONN_MAX_LIFETIME", "300")
	t.Setenv("INDEX_REDIS.TLS", "true")

	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Redis.TLS {
		t.Fatal("expected Redis TLS to be enabled")
	}
}
