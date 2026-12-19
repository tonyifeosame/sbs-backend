package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/tonyifeosame/sbs-backend/internal/platform/config"
)

func TestValidateCommand(t *testing.T) {
	var out bytes.Buffer
	if err := run(context.Background(), []string{"validate"}, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "migrations valid: latest version 00001") {
		t.Fatalf("unexpected output %q", out.String())
	}
}

func TestUnknownCommand(t *testing.T) {
	if err := run(context.Background(), []string{"drop-everything"}, &bytes.Buffer{}); err == nil {
		t.Fatal("unknown commands must fail")
	}
	if err := run(context.Background(), nil, &bytes.Buffer{}); err == nil {
		t.Fatal("missing command must fail")
	}
}

func TestCheckSafety(t *testing.T) {
	tests := []struct {
		cmd, host, confirm string
		env                config.Env
		ok                 bool
	}{
		{"up", "127.0.0.1", "", config.EnvLocal, true},
		{"up", "localhost", "", config.EnvCI, true},
		{"up", "db.internal", "", config.EnvStaging, false},
		{"up", "db.internal", "other", config.EnvStaging, false},
		{"up", "db.internal", "db.internal", config.EnvStaging, true},
		{"down-one", "127.0.0.1", "", config.EnvLocal, true},
		{"down-one", "127.0.0.1", "", config.EnvCI, true},
		{"down-one", "::1", "", config.EnvCI, true},
		{"down-one", "db.internal", "db.internal", config.EnvCI, false},
		{"down-one", "127.0.0.1", "", config.EnvStaging, false},
		{"down-one", "db.internal", "db.internal", config.EnvLocal, false},
		{"down-one", "127.0.0.1", "", config.EnvProduction, false},
		{"status", "db.internal", "", config.EnvProduction, true},
	}
	for _, tt := range tests {
		err := checkSafety(tt.cmd, tt.env, tt.host, tt.confirm)
		if (err == nil) != tt.ok {
			t.Errorf("%s env=%s host=%s confirm=%q: err=%v", tt.cmd, tt.env, tt.host, tt.confirm, err)
		}
	}
}

func TestDSNHost(t *testing.T) {
	if h, err := dsnHost("postgres://u:p@127.0.0.1:55432/surebetslips"); err != nil || h != "127.0.0.1" {
		t.Fatalf("%q %v", h, err)
	}
	for _, bad := range []string{
		"host=db user=x", "mysql://h/db", "postgres:///db",
		// The URL says localhost but pgx would connect elsewhere.
		"postgres://u@localhost/db?host=prod.example.com",
		"postgres://u@localhost/db?hostaddr=10.0.0.5",
		"postgres://u@localhost/db?service=prod",
		"postgres://u@localhost/db?servicefile=/tmp/x",
		"postgres://u@localhost,prod.example.com/db",
	} {
		if _, err := dsnHost(bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}
