// Package config parses the typed SBS configuration from environment variables
// (prefix SBS_). There are no default secrets: every secret is empty unless set,
// and values required outside local development are enforced at start-up.
//
// A .env file is read only when SBS_ENV=local, and it never overrides variables
// that are already set (see dotenv_local.go).
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Env is the deployment environment.
type Env string

// Supported environments.
const (
	EnvLocal      Env = "local"
	EnvCI         Env = "ci"
	EnvStaging    Env = "staging"
	EnvProduction Env = "production"
)

// IsDeployed reports whether the environment is a shared, deployed one where
// stricter rules apply (required secrets, TLS to the database).
func (e Env) IsDeployed() bool { return e == EnvStaging || e == EnvProduction }

// Secret holds a sensitive value. It never prints or logs its content.
type Secret string

// Reveal returns the underlying value. Call it only where the value is used.
func (s Secret) Reveal() string { return string(s) }

// IsSet reports whether a value is present.
func (s Secret) IsSet() bool { return s != "" }

// String redacts the value.
func (s Secret) String() string {
	if s == "" {
		return ""
	}
	return "[REDACTED]"
}

// GoString redacts the value in %#v output.
func (s Secret) GoString() string { return strconv.Quote(s.String()) }

// LogValue redacts the value in slog output.
func (s Secret) LogValue() slog.Value { return slog.StringValue(s.String()) }

// MarshalText redacts the value when encoded.
func (s Secret) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// Config is the complete configuration of the API, worker and migrate binaries.
type Config struct {
	Env         Env
	Log         LogConfig
	HTTP        HTTPConfig
	Worker      WorkerConfig
	DB          DBConfig
	Migrate     MigrateConfig
	Redis       RedisConfig
	ObjectStore ObjectStoreConfig
	Telemetry   TelemetryConfig
	CORS        CORSConfig
	RateLimit   RateLimitConfig
}

// LogConfig controls structured logging.
type LogConfig struct {
	Level  slog.Level
	Format string // "json" or "text"
}

// HTTPConfig controls the API server.
type HTTPConfig struct {
	Addr              string
	BodyLimitBytes    int64
	ShutdownTimeout   time.Duration
	TrustProxyHeaders bool
	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	MaxHeaderBytes    int
}

// WorkerConfig controls the background worker.
type WorkerConfig struct {
	HealthAddr        string
	MaxWorkers        int
	HeartbeatInterval time.Duration
}

// DBConfig is the runtime database connection (role sbs_app).
type DBConfig struct {
	URL          Secret
	Name         string
	Marker       string
	MaxConns     int32
	ExpectedRole string
}

// Configured reports whether a database URL is set.
func (d DBConfig) Configured() bool { return d.URL.IsSet() }

// MigrateConfig is the migration connection (role sbs_migrator).
type MigrateConfig struct {
	URL          Secret
	ExpectedRole string
}

// RedisConfig is optional; without it the rate limiter runs in-process.
type RedisConfig struct {
	URL Secret
}

// Configured reports whether Redis is configured.
func (r RedisConfig) Configured() bool { return r.URL.IsSet() }

// ObjectStoreConfig is an S3-compatible store (MinIO locally; vendor open, U-10).
type ObjectStoreConfig struct {
	Endpoint        string
	Region          string
	Bucket          string
	AccessKeyID     string
	SecretAccessKey Secret
	UsePathStyle    bool
}

// Configured reports whether a bucket is configured.
func (o ObjectStoreConfig) Configured() bool { return o.Bucket != "" }

// TelemetryConfig controls OpenTelemetry export. Empty endpoint = no export.
type TelemetryConfig struct {
	OTLPEndpoint string
	OTLPInsecure bool
}

// CORSConfig is the browser-origin allowlist. Empty means deny all cross-origin
// requests (the local SPA is same-origin through the Vite proxy).
type CORSConfig struct {
	AllowedOrigins []string
}

// RateLimitConfig controls the per-client rate limiter.
type RateLimitConfig struct {
	Enabled           bool
	RequestsPerMinute int
	Burst             int
}

// LogValue returns a redacted summary suitable for start-up logs.
func (c *Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("env", string(c.Env)),
		slog.String("http_addr", c.HTTP.Addr),
		slog.String("worker_health_addr", c.Worker.HealthAddr),
		slog.Bool("database_configured", c.DB.Configured()),
		slog.String("database_target", RedactURL(c.DB.URL.Reveal())),
		slog.Bool("redis_configured", c.Redis.Configured()),
		slog.Bool("objectstore_configured", c.ObjectStore.Configured()),
		slog.Bool("otlp_export", c.Telemetry.OTLPEndpoint != ""),
		slog.Int("cors_origins", len(c.CORS.AllowedOrigins)),
		slog.Bool("rate_limit", c.RateLimit.Enabled),
	)
}

// Lookup returns the value of an environment variable and whether it is set.
type Lookup func(key string) (string, bool)

// Load parses and validates the configuration using lookup. All problems are
// reported together.
func Load(lookup Lookup) (*Config, error) {
	p := parser{lookup: lookup}
	c := &Config{}

	envRaw := p.str("SBS_ENV", "")
	switch Env(envRaw) {
	case EnvLocal, EnvCI, EnvStaging, EnvProduction:
		c.Env = Env(envRaw)
	case "":
		p.fail("SBS_ENV is required (local, ci, staging or production)")
	default:
		p.fail(fmt.Sprintf("SBS_ENV=%q is not one of local, ci, staging, production", envRaw))
	}

	defaultFormat := "json"
	if c.Env == EnvLocal {
		defaultFormat = "text"
	}
	c.Log.Level = p.level("SBS_LOG_LEVEL", slog.LevelInfo)
	c.Log.Format = p.oneOf("SBS_LOG_FORMAT", defaultFormat, "json", "text")

	c.HTTP = HTTPConfig{
		Addr:              p.addr("SBS_HTTP_ADDR", "127.0.0.1:8081"),
		BodyLimitBytes:    p.int64("SBS_HTTP_BODY_LIMIT_BYTES", 1<<20, 1024, 64<<20),
		ShutdownTimeout:   p.duration("SBS_HTTP_SHUTDOWN_TIMEOUT", 20*time.Second),
		TrustProxyHeaders: p.bool("SBS_HTTP_TRUST_PROXY_HEADERS", false),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
	c.Worker = WorkerConfig{
		HealthAddr:        p.addr("SBS_WORKER_HEALTH_ADDR", "127.0.0.1:8082"),
		MaxWorkers:        int(p.int64("SBS_WORKER_MAX_WORKERS", 10, 1, 1000)),
		HeartbeatInterval: p.duration("SBS_WORKER_HEARTBEAT_INTERVAL", time.Minute),
	}
	c.DB = DBConfig{
		URL:          Secret(p.str("SBS_DATABASE_URL", "")),
		Name:         p.str("SBS_DATABASE_NAME", "surebetslips"),
		Marker:       p.str("SBS_DATABASE_MARKER", ""),
		MaxConns:     int32(p.int64("SBS_DB_MAX_CONNS", 10, 1, 200)), //nolint:gosec // bounded to [1, 200] by the parser
		ExpectedRole: p.str("SBS_DATABASE_ROLE", "sbs_app"),
	}
	c.Migrate = MigrateConfig{
		URL:          Secret(p.str("SBS_MIGRATE_DATABASE_URL", "")),
		ExpectedRole: p.str("SBS_MIGRATE_DATABASE_ROLE", "sbs_migrator"),
	}
	c.Redis = RedisConfig{URL: Secret(p.str("SBS_REDIS_URL", ""))}
	c.ObjectStore = ObjectStoreConfig{
		Endpoint:        p.str("SBS_OBJECTSTORE_ENDPOINT", ""),
		Region:          p.str("SBS_OBJECTSTORE_REGION", ""),
		Bucket:          p.str("SBS_OBJECTSTORE_BUCKET", ""),
		AccessKeyID:     p.str("SBS_OBJECTSTORE_ACCESS_KEY_ID", ""),
		SecretAccessKey: Secret(p.str("SBS_OBJECTSTORE_SECRET_ACCESS_KEY", "")),
		UsePathStyle:    p.bool("SBS_OBJECTSTORE_USE_PATH_STYLE", false),
	}
	c.Telemetry = TelemetryConfig{
		OTLPEndpoint: p.str("SBS_OTEL_EXPORTER_OTLP_ENDPOINT", ""),
		OTLPInsecure: p.bool("SBS_OTEL_EXPORTER_OTLP_INSECURE", false),
	}
	c.CORS = CORSConfig{AllowedOrigins: p.origins("SBS_CORS_ALLOWED_ORIGINS")}
	c.RateLimit = RateLimitConfig{
		Enabled:           p.bool("SBS_RATE_LIMIT_ENABLED", true),
		RequestsPerMinute: int(p.int64("SBS_RATE_LIMIT_RPM", 120, 1, 100000)),
		Burst:             int(p.int64("SBS_RATE_LIMIT_BURST", 30, 1, 100000)),
	}

	p.validate(c)
	if len(p.errs) > 0 {
		return nil, fmt.Errorf("invalid configuration:\n  - %w", errors.Join(p.errs...))
	}
	return c, nil
}

func (p *parser) validate(c *Config) {
	if c.DB.Configured() {
		p.dsn("SBS_DATABASE_URL", c.DB.URL.Reveal(), c.Env)
		if c.DB.Marker == "" {
			p.fail("SBS_DATABASE_MARKER is required when SBS_DATABASE_URL is set (wrong-database guard)")
		}
		if c.DB.Name == "" {
			p.fail("SBS_DATABASE_NAME must not be empty")
		}
	}
	if c.Migrate.URL.IsSet() {
		p.dsn("SBS_MIGRATE_DATABASE_URL", c.Migrate.URL.Reveal(), c.Env)
	}
	if c.Env.IsDeployed() {
		if !c.DB.Configured() {
			p.fail(fmt.Sprintf("SBS_DATABASE_URL is required when SBS_ENV=%s", c.Env))
		}
	}
	if c.Redis.Configured() {
		u, err := url.Parse(c.Redis.URL.Reveal())
		if err != nil || (u.Scheme != "redis" && u.Scheme != "rediss") || u.Host == "" {
			p.fail("SBS_REDIS_URL must be a redis:// or rediss:// URL")
		} else if c.Env.IsDeployed() && u.Scheme != "rediss" {
			p.fail(fmt.Sprintf("SBS_REDIS_URL must use rediss:// (TLS) when SBS_ENV=%s", c.Env))
		}
	}
	o := c.ObjectStore
	if o.Configured() || o.Endpoint != "" || o.AccessKeyID != "" || o.SecretAccessKey.IsSet() {
		if o.Bucket == "" {
			p.fail("SBS_OBJECTSTORE_BUCKET is required when any object-store setting is set")
		}
		if o.Region == "" {
			p.fail("SBS_OBJECTSTORE_REGION is required when the object store is configured")
		}
		if (o.AccessKeyID == "") != !o.SecretAccessKey.IsSet() {
			p.fail("SBS_OBJECTSTORE_ACCESS_KEY_ID and SBS_OBJECTSTORE_SECRET_ACCESS_KEY must be set together")
		}
		if o.Endpoint != "" {
			if u, err := url.Parse(o.Endpoint); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				p.fail("SBS_OBJECTSTORE_ENDPOINT must be an http(s) URL")
			} else if c.Env.IsDeployed() && u.Scheme != "https" {
				p.fail(fmt.Sprintf("SBS_OBJECTSTORE_ENDPOINT must use https when SBS_ENV=%s", c.Env))
			}
		}
	}
	if c.Telemetry.OTLPEndpoint != "" {
		_, port, err := net.SplitHostPort(c.Telemetry.OTLPEndpoint)
		if n, convErr := strconv.Atoi(port); err != nil || convErr != nil || n < 1 || n > 65535 {
			p.fail("SBS_OTEL_EXPORTER_OTLP_ENDPOINT must be host:port (OTLP gRPC)")
		}
	}
}

type parser struct {
	lookup Lookup
	errs   []error
}

func (p *parser) fail(msg string) { p.errs = append(p.errs, errors.New(msg)) }

func (p *parser) str(key, def string) string {
	if v, ok := p.lookup(key); ok {
		return strings.TrimSpace(v)
	}
	return def
}

func (p *parser) bool(key string, def bool) bool {
	raw := p.str(key, "")
	if raw == "" {
		return def
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		p.fail(fmt.Sprintf("%s=%q is not a boolean", key, raw))
		return def
	}
	return v
}

func (p *parser) int64(key string, def, minV, maxV int64) int64 {
	raw := p.str(key, "")
	if raw == "" {
		return def
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v < minV || v > maxV {
		p.fail(fmt.Sprintf("%s=%q must be an integer between %d and %d", key, raw, minV, maxV))
		return def
	}
	return v
}

func (p *parser) duration(key string, def time.Duration) time.Duration {
	raw := p.str(key, "")
	if raw == "" {
		return def
	}
	v, err := time.ParseDuration(raw)
	if err != nil || v <= 0 {
		p.fail(fmt.Sprintf("%s=%q is not a positive duration (e.g. 30s)", key, raw))
		return def
	}
	return v
}

func (p *parser) addr(key, def string) string {
	v := p.str(key, def)
	host, port, err := net.SplitHostPort(v)
	if err != nil {
		p.fail(fmt.Sprintf("%s=%q must be host:port", key, v))
		return def
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		p.fail(fmt.Sprintf("%s=%q has an invalid port", key, v))
	}
	_ = host
	return v
}

func (p *parser) level(key string, def slog.Level) slog.Level {
	raw := p.str(key, "")
	if raw == "" {
		return def
	}
	var l slog.Level
	if err := l.UnmarshalText([]byte(raw)); err != nil {
		p.fail(fmt.Sprintf("%s=%q is not a log level (debug, info, warn, error)", key, raw))
		return def
	}
	return l
}

func (p *parser) oneOf(key, def string, allowed ...string) string {
	v := p.str(key, def)
	for _, a := range allowed {
		if v == a {
			return v
		}
	}
	p.fail(fmt.Sprintf("%s=%q must be one of %s", key, v, strings.Join(allowed, ", ")))
	return def
}

func (p *parser) origins(key string) []string {
	raw := p.str(key, "")
	if raw == "" {
		return nil
	}
	var out []string
	for _, o := range strings.Split(raw, ",") {
		o = strings.TrimSpace(o)
		if o == "" {
			continue
		}
		u, err := url.Parse(o)
		if o == "*" || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
			(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.User != nil {
			p.fail(fmt.Sprintf("%s contains %q; each entry must be an exact origin such as https://app.example (no wildcard, path or credentials)", key, o))
			continue
		}
		out = append(out, u.Scheme+"://"+u.Host)
	}
	return out
}

func (p *parser) dsn(key, raw string, env Env) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Host == "" {
		p.fail(fmt.Sprintf("%s must be a postgres:// URL", key))
		return
	}
	if strings.TrimPrefix(u.Path, "/") == "" {
		p.fail(fmt.Sprintf("%s must name a database", key))
	}
	if env.IsDeployed() && u.Query().Get("sslmode") != "verify-full" {
		p.fail(fmt.Sprintf("%s must use sslmode=verify-full when SBS_ENV=%s", key, env))
	}
}

// RedactURL removes the password from a URL for logging. It returns "" for an
// empty input and "[unparseable]" if the input is not a URL.
func RedactURL(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "[unparseable]"
	}
	if u.User != nil {
		if _, has := u.User.Password(); has {
			u.User = url.UserPassword(u.User.Username(), "REDACTED")
		}
	}
	q := u.Query()
	for k := range q {
		if strings.Contains(strings.ToLower(k), "password") {
			q.Set(k, "REDACTED")
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}
