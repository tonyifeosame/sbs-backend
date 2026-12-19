package observability

import (
	"log/slog"
	"net/url"
	"regexp"
	"strings"
)

// Redacted is the replacement text for sensitive values.
const Redacted = "[REDACTED]"

// sensitiveKey matches attribute keys whose values must never be logged.
var sensitiveKey = regexp.MustCompile(`(?i)(password|passwd|secret|token|authorization|cookie|dsn|database_url|api[_-]?key|private[_-]?key|credential)`)

// IsSensitiveKey reports whether an attribute key names a sensitive value.
func IsSensitiveKey(key string) bool { return sensitiveKey.MatchString(key) }

// dsnPassword matches the password part of a URL-style DSN embedded in text.
var dsnPassword = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://[^:/@\s]+:)([^@\s]+)(@)`)

// RedactText masks passwords in any URL-style DSN found in s.
func RedactText(s string) string {
	if !strings.Contains(s, "://") {
		return s
	}
	return dsnPassword.ReplaceAllString(s, "${1}"+Redacted+"${3}")
}

// RedactURL masks the password of a single URL.
func RedactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return RedactText(raw)
	}
	if u.User != nil {
		if _, ok := u.User.Password(); ok {
			u.User = url.UserPassword(u.User.Username(), Redacted)
		}
	}
	return u.String()
}

// redactAttr is a slog ReplaceAttr function: values under sensitive keys are
// replaced, and DSN passwords inside string values are masked.
func redactAttr(_ []string, a slog.Attr) slog.Attr {
	if IsSensitiveKey(a.Key) {
		return slog.String(a.Key, Redacted)
	}
	if a.Value.Kind() == slog.KindString {
		if v := a.Value.String(); strings.Contains(v, "://") {
			return slog.String(a.Key, RedactText(v))
		}
	}
	return a
}
