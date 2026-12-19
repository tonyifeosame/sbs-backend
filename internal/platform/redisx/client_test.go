package redisx

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/tonyifeosame/sbs-backend/internal/platform/config"
)

func TestOpenRejectsBadURLWithoutEchoingIt(t *testing.T) {
	_, err := Open(config.RedisConfig{URL: config.Secret("http://user:hunter2@host")})
	if err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("got %v", err)
	}
}

func TestProbeFailsWhenUnreachable(t *testing.T) {
	c, err := Open(config.RedisConfig{URL: config.Secret("redis://127.0.0.1:1/0")})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if Probe(c)(ctx) == nil {
		t.Fatal("unreachable redis must fail the probe")
	}
}

// TestProbeIntegration runs only when SBS_TEST_REDIS_URL points at a
// disposable Redis (the local compose service).
func TestProbeIntegration(t *testing.T) {
	url := os.Getenv("SBS_TEST_REDIS_URL")
	if url == "" {
		t.Skip("SBS_TEST_REDIS_URL not set")
	}
	c, err := Open(config.RedisConfig{URL: config.Secret(url)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := Probe(c)(context.Background()); err != nil {
		t.Fatal(err)
	}
}
