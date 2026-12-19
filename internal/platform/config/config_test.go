package config

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func lookupFrom(m map[string]string) Lookup {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

const testDSN = "postgres://sbs_app:s3cret-value@127.0.0.1:55432/surebetslips?sslmode=disable"

func TestDefaultsForLocal(t *testing.T) {
	c, err := Load(lookupFrom(map[string]string{"SBS_ENV": "local"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTP.Addr != "127.0.0.1:8081" || c.Worker.HealthAddr != "127.0.0.1:8082" {
		t.Errorf("default addresses must be loopback: %q %q", c.HTTP.Addr, c.Worker.HealthAddr)
	}
	if c.HTTP.BodyLimitBytes != 1<<20 || c.HTTP.ShutdownTimeout != 20*time.Second {
		t.Errorf("unexpected HTTP defaults: %+v", c.HTTP)
	}
	if c.DB.Configured() || c.Redis.Configured() || c.ObjectStore.Configured() {
		t.Error("nothing must be configured by default")
	}
	if c.DB.URL != "" || c.Migrate.URL != "" || c.ObjectStore.SecretAccessKey != "" {
		t.Error("there must be no default secrets")
	}
	if c.Log.Format != "text" || c.DB.Name != "surebetslips" || c.DB.ExpectedRole != "sbs_app" {
		t.Errorf("unexpected defaults: %+v %+v", c.Log, c.DB)
	}
	if len(c.CORS.AllowedOrigins) != 0 {
		t.Error("CORS must deny by default")
	}
}

func TestRequiredValues(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		wantErr string
	}{
		{"missing SBS_ENV", map[string]string{}, "SBS_ENV is required"},
		{"unknown SBS_ENV", map[string]string{"SBS_ENV": "prod"}, "is not one of"},
		{"production needs a database", map[string]string{"SBS_ENV": "production"}, "SBS_DATABASE_URL is required"},
		{"staging needs a database", map[string]string{"SBS_ENV": "staging"}, "SBS_DATABASE_URL is required"},
		{"database needs a marker", map[string]string{"SBS_ENV": "local", "SBS_DATABASE_URL": testDSN}, "SBS_DATABASE_MARKER is required"},
		{"production needs TLS to the database", map[string]string{
			"SBS_ENV": "production", "SBS_DATABASE_URL": testDSN, "SBS_DATABASE_MARKER": "m",
		}, "sslmode=verify-full"},
		{"production needs TLS to redis", map[string]string{
			"SBS_ENV": "production", "SBS_DATABASE_URL": "postgres://u:p@db:5432/surebetslips?sslmode=verify-full",
			"SBS_DATABASE_MARKER": "m", "SBS_REDIS_URL": "redis://cache:6379",
		}, "rediss://"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(lookupFrom(tt.env))
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("want error containing %q, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestValidProductionConfig(t *testing.T) {
	_, err := Load(lookupFrom(map[string]string{
		"SBS_ENV":             "production",
		"SBS_DATABASE_URL":    "postgres://u:p@db:5432/surebetslips?sslmode=verify-full",
		"SBS_DATABASE_MARKER": "0b6c2d2e-0000-4000-8000-000000000000",
		"SBS_HTTP_ADDR":       "0.0.0.0:8081",
	}))
	if err != nil {
		t.Fatal(err)
	}
}

func TestInvalidValuesRejected(t *testing.T) {
	tests := map[string]string{
		"SBS_HTTP_ADDR":                   "8081",
		"SBS_HTTP_BODY_LIMIT_BYTES":       "lots",
		"SBS_HTTP_SHUTDOWN_TIMEOUT":       "-5s",
		"SBS_WORKER_MAX_WORKERS":          "0",
		"SBS_LOG_LEVEL":                   "verbose",
		"SBS_LOG_FORMAT":                  "xml",
		"SBS_RATE_LIMIT_ENABLED":          "maybe",
		"SBS_CORS_ALLOWED_ORIGINS":        "*",
		"SBS_DATABASE_URL":                "mysql://x",
		"SBS_REDIS_URL":                   "http://cache",
		"SBS_OBJECTSTORE_ENDPOINT":        "minio:9000",
		"SBS_OTEL_EXPORTER_OTLP_ENDPOINT": "http://collector",
	}
	for key, value := range tests {
		t.Run(key, func(t *testing.T) {
			_, err := Load(lookupFrom(map[string]string{"SBS_ENV": "local", key: value}))
			if err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("%s=%q: want an error naming the key, got %v", key, value, err)
			}
		})
	}
}

func TestCORSOriginsNormalised(t *testing.T) {
	c, err := Load(lookupFrom(map[string]string{
		"SBS_ENV": "local", "SBS_CORS_ALLOWED_ORIGINS": "https://app.example/, http://127.0.0.1:5173",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"https://app.example", "http://127.0.0.1:5173"}
	if fmt.Sprint(c.CORS.AllowedOrigins) != fmt.Sprint(want) {
		t.Fatalf("got %v want %v", c.CORS.AllowedOrigins, want)
	}
}

func TestObjectStoreRequiresCompleteSettings(t *testing.T) {
	_, err := Load(lookupFrom(map[string]string{
		"SBS_ENV": "local", "SBS_OBJECTSTORE_BUCKET": "media", "SBS_OBJECTSTORE_ACCESS_KEY_ID": "key",
	}))
	if err == nil || !strings.Contains(err.Error(), "must be set together") || !strings.Contains(err.Error(), "REGION") {
		t.Fatalf("want region and key-pair errors, got %v", err)
	}
}

func TestSecretsNeverPrinted(t *testing.T) {
	c, err := Load(lookupFrom(map[string]string{
		"SBS_ENV": "local", "SBS_DATABASE_URL": testDSN, "SBS_DATABASE_MARKER": "m",
		"SBS_MIGRATE_DATABASE_URL": "postgres://sbs_migrator:migr8-secret@127.0.0.1:55432/surebetslips",
		"SBS_REDIS_URL":            "redis://:redis-secret@127.0.0.1:56379/0",
		"SBS_OBJECTSTORE_BUCKET":   "b", "SBS_OBJECTSTORE_REGION": "us-east-1",
		"SBS_OBJECTSTORE_ACCESS_KEY_ID": "minio", "SBS_OBJECTSTORE_SECRET_ACCESS_KEY": "store-secret",
	}))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	logger.Info("config", "config", c, "db_url", c.DB.URL, "secret", c.ObjectStore.SecretAccessKey)
	outputs := []string{
		buf.String(),
		fmt.Sprintf("%v", c), fmt.Sprintf("%+v", c), fmt.Sprintf("%#v", c),
		fmt.Sprint(c.DB.URL), fmt.Sprint(c.Redis.URL),
	}
	for _, out := range outputs {
		for _, secret := range []string{"s3cret-value", "migr8-secret", "redis-secret", "store-secret"} {
			if strings.Contains(out, secret) {
				t.Fatalf("secret %q leaked in output: %s", secret, out)
			}
		}
	}
	if !strings.Contains(buf.String(), "REDACTED") {
		t.Fatalf("expected a redacted database target in the log: %s", buf.String())
	}
}

func TestRedactURL(t *testing.T) {
	got := RedactURL("postgres://u:pw@h:5432/db?sslmode=disable&password=x")
	if strings.Contains(got, "pw@") || strings.Contains(got, "password=x") {
		t.Fatalf("password not redacted: %s", got)
	}
	if RedactURL("") != "" {
		t.Fatal("empty stays empty")
	}
}

func TestDotEnvOnlyInLocal(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("# comment\nSBS_HTTP_ADDR=127.0.0.1:9999\nSBS_LOG_LEVEL='debug'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	t.Setenv("SBS_ENV", "ci")
	c, err := LoadFromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTP.Addr != "127.0.0.1:8081" {
		t.Fatalf(".env must be ignored outside local, got %s", c.HTTP.Addr)
	}

	t.Setenv("SBS_ENV", "local")
	c, err = LoadFromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTP.Addr != "127.0.0.1:9999" || c.Log.Level != slog.LevelDebug {
		t.Fatalf(".env must be read in local, got %s %v", c.HTTP.Addr, c.Log.Level)
	}

	t.Setenv("SBS_HTTP_ADDR", "127.0.0.1:7777")
	c, err = LoadFromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTP.Addr != "127.0.0.1:7777" {
		t.Fatalf(".env must never override real environment variables, got %s", c.HTTP.Addr)
	}
}

func TestDotEnvSyntaxError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte("NOT A VALID LINE\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadDotEnv(path); err == nil {
		t.Fatal("want a syntax error")
	}
}
