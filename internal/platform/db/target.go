package db

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// hostOverrideKeys are connection parameters that pgx honours in a URL's query
// string and that would send the connection somewhere other than the URL's
// host: ?host= replaces it, and a service file can name any host.
var hostOverrideKeys = []string{"host", "hostaddr", "service", "servicefile"}

// SingleHost returns the one host a postgres:// URL connects to. It refuses
// key=value DSNs, query-string host overrides and multi-host URLs, and checks
// its answer against pgx's own parsing. Safety checks that depend on the host
// (loopback-only commands, disposable test databases) must use it, so the host
// they check is the host they connect to.
func SingleHost(dsn string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Hostname() == "" {
		return "", errors.New("must be a postgres:// URL with a host")
	}
	q := u.Query()
	for _, k := range hostOverrideKeys {
		if q.Has(k) {
			return "", fmt.Errorf("must not set %q in its query string: put the single host in the URL", k)
		}
	}
	if strings.Contains(u.Host, ",") {
		return "", errors.New("must name exactly one host")
	}
	cfg, err := pgconn.ParseConfig(dsn)
	if err != nil {
		return "", errors.New("is not a valid connection URL") // never echo the DSN
	}
	host := u.Hostname()
	if cfg.Host != host {
		return "", fmt.Errorf("resolves to host %q, not the URL host %q", cfg.Host, host)
	}
	for _, fb := range cfg.Fallbacks {
		if fb.Host != host {
			return "", errors.New("resolves to more than one host")
		}
	}
	return host, nil
}

// IsLoopback reports whether host is localhost or a loopback IP address.
func IsLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
