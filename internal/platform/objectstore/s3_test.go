package objectstore

import (
	"context"
	"os"
	"testing"

	"github.com/tonyifeosame/sbs-backend/internal/platform/config"
)

func TestCheckFailsWhenUnreachable(t *testing.T) {
	s, err := Open(context.Background(), config.ObjectStoreConfig{
		Endpoint: "http://127.0.0.1:1", Region: "us-east-1", Bucket: "b",
		AccessKeyID: "k", SecretAccessKey: "s", UsePathStyle: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if s.Check(context.Background()) == nil {
		t.Fatal("unreachable store must fail the check")
	}
}

// TestCheckIntegration runs only against a disposable local MinIO:
// SBS_TEST_S3_ENDPOINT, SBS_TEST_S3_BUCKET, SBS_TEST_S3_ACCESS_KEY,
// SBS_TEST_S3_SECRET_KEY.
func TestCheckIntegration(t *testing.T) {
	endpoint := os.Getenv("SBS_TEST_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("SBS_TEST_S3_ENDPOINT not set")
	}
	s, err := Open(context.Background(), config.ObjectStoreConfig{
		Endpoint: endpoint, Region: "us-east-1", Bucket: os.Getenv("SBS_TEST_S3_BUCKET"),
		AccessKeyID: os.Getenv("SBS_TEST_S3_ACCESS_KEY"), SecretAccessKey: config.Secret(os.Getenv("SBS_TEST_S3_SECRET_KEY")),
		UsePathStyle: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
}
