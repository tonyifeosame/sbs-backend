package config

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// LoadFromEnvironment reads the process environment. Only when SBS_ENV=local is
// a .env file in the working directory also read, and its values never
// override variables that are already set.
func LoadFromEnvironment() (*Config, error) {
	lookup := Lookup(os.LookupEnv)
	if os.Getenv("SBS_ENV") == string(EnvLocal) {
		values, err := ReadDotEnv(".env")
		if err != nil {
			return nil, err
		}
		lookup = withFallback(os.LookupEnv, values)
	}
	return Load(lookup)
}

func withFallback(primary Lookup, fallback map[string]string) Lookup {
	return func(key string) (string, bool) {
		if v, ok := primary(key); ok {
			return v, true
		}
		v, ok := fallback[key]
		return v, ok
	}
}

// ReadDotEnv parses a minimal .env file: KEY=VALUE lines, # comments, optional
// single or double quotes around the value. A missing file is not an error.
func ReadDotEnv(path string) (map[string]string, error) {
	f, err := os.Open(path) //nolint:gosec // fixed local-only path (.env), read only when SBS_ENV=local
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	defer f.Close()
	return parseDotEnv(bufio.NewScanner(f), path)
}

func parseDotEnv(sc *bufio.Scanner, name string) (map[string]string, error) {
	out := map[string]string{}
	line := 0
	for sc.Scan() {
		line++
		text := strings.TrimSpace(sc.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		text = strings.TrimPrefix(text, "export ")
		key, value, ok := strings.Cut(text, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" || strings.ContainsAny(key, " \t") {
			return nil, fmt.Errorf("%s:%d: expected KEY=VALUE", name, line)
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		}
		out[key] = value
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	return out, nil
}
