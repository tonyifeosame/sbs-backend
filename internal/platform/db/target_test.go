package db

import "testing"

func TestSingleHost(t *testing.T) {
	for dsn, want := range map[string]string{
		"postgres://u:p@127.0.0.1:55432/surebetslips":           "127.0.0.1",
		"postgresql://u@localhost/surebetslips?sslmode=disable": "localhost",
		"postgres://u@[::1]:5432/surebetslips":                  "::1",
		"postgres://u@db.example.com/surebetslips":              "db.example.com",
	} {
		if got, err := SingleHost(dsn); err != nil || got != want {
			t.Errorf("SingleHost(%q) = %q, %v; want %q", dsn, got, err, want)
		}
	}
	for _, bad := range []string{
		"host=db user=x", "mysql://h/db", "postgres:///db", "",
		// The URL host says localhost, but pgx would connect elsewhere.
		"postgres://u@localhost/db?host=prod.example.com",
		"postgres://u@localhost/db?hostaddr=10.0.0.5",
		"postgres://u@localhost/db?service=prod",
		"postgres://u@localhost/db?servicefile=/tmp/x",
		"postgres://u@localhost,prod.example.com/db",
	} {
		if h, err := SingleHost(bad); err == nil {
			t.Errorf("SingleHost(%q) = %q, want refusal", bad, h)
		}
	}
}

func TestIsLoopback(t *testing.T) {
	for host, want := range map[string]bool{
		"localhost": true, "127.0.0.1": true, "127.5.5.5": true, "::1": true,
		"10.0.0.1": false, "db.internal": false, "localhost.example.com": false, "": false,
	} {
		if got := IsLoopback(host); got != want {
			t.Errorf("IsLoopback(%q) = %v, want %v", host, got, want)
		}
	}
}
