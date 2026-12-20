// Package config reads the server configuration from the environment.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr         string        // listen address, e.g. 0.0.0.0:8080
	DataDir      string        // holds studio.db, logs/, cache/, backups/
	ContentRoot  string        // bind mount of ~/Contents
	PublicURL    string        // https://studio.arunoir.space
	CookieSecure bool          // Secure flag on the session cookie
	SessionTTL   time.Duration // lifetime of a login session
	MCPToken     string        // shared secret for /mcp (bearer or secret path)
	WorkerToken  string        // bearer token the host Codex worker uses on /internal/
}

func Load() (Config, error) {
	c := Config{
		Addr:         env("STUDIO_ADDR", "0.0.0.0:8080"),
		DataDir:      env("STUDIO_DATA_DIR", "/data"),
		ContentRoot:  env("STUDIO_CONTENT_ROOT", "/content"),
		PublicURL:    strings.TrimRight(env("STUDIO_PUBLIC_URL", "http://127.0.0.1:8080"), "/"),
		CookieSecure: envBool("STUDIO_COOKIE_SECURE", true),
		SessionTTL:   time.Duration(envInt("STUDIO_SESSION_DAYS", 30)) * 24 * time.Hour,
		MCPToken:     os.Getenv("STUDIO_MCP_TOKEN"),
		WorkerToken:  os.Getenv("STUDIO_WORKER_TOKEN"),
	}
	if c.WorkerToken != "" && len(c.WorkerToken) < 24 {
		return c, fmt.Errorf("STUDIO_WORKER_TOKEN must be at least 24 characters")
	}
	if c.MCPToken != "" && len(c.MCPToken) < 24 {
		return c, fmt.Errorf("STUDIO_MCP_TOKEN must be at least 24 characters")
	}
	return c, nil
}

func (c Config) DBPath() string   { return filepath.Join(c.DataDir, "studio.db") }
func (c Config) LogDir() string   { return filepath.Join(c.DataDir, "logs") }
func (c Config) CacheDir() string { return filepath.Join(c.DataDir, "cache") }

// PublicHost is the host part of PublicURL, used to allowlist Host headers.
func (c Config) PublicHost() string {
	u := strings.TrimPrefix(strings.TrimPrefix(c.PublicURL, "https://"), "http://")
	return strings.SplitN(u, "/", 2)[0]
}

func env(k, d string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return d
}

func envBool(k string, d bool) bool {
	v, err := strconv.ParseBool(os.Getenv(k))
	if err != nil {
		return d
	}
	return v
}

func envInt(k string, d int) int {
	v, err := strconv.Atoi(os.Getenv(k))
	if err != nil || v <= 0 {
		return d
	}
	return v
}
