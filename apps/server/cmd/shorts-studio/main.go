// Command shorts-studio is the Shorts Studio server and CLI.
//
//	shorts-studio serve
//	shorts-studio user create --username evira --name Evira --role publisher   (password from stdin)
//	shorts-studio version
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/falahlaz/shorts-studio/apps/server/internal/api"
	"github.com/falahlaz/shorts-studio/apps/server/internal/auth"
	"github.com/falahlaz/shorts-studio/apps/server/internal/config"
	"github.com/falahlaz/shorts-studio/apps/server/internal/db"
	"github.com/falahlaz/shorts-studio/apps/server/internal/mcpserver"
	"github.com/falahlaz/shorts-studio/apps/server/internal/web"
)

// version is set at build time with -ldflags "-X main.version=<sha>".
var version = "dev"

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "serve":
		err = serve()
	case "user":
		err = userCmd(os.Args[2:])
	case "version":
		fmt.Println(version)
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: shorts-studio serve | user create --username U --name N --role owner|publisher | version")
	os.Exit(2)
}

func serve() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	for _, d := range []string{cfg.DataDir, cfg.LogDir(), cfg.CacheDir()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	database, err := db.Open(ctx, cfg.DBPath())
	if err != nil {
		return fmt.Errorf("open db: %w", err)
	}
	defer database.Close()

	store := &auth.Store{DB: database, TTL: cfg.SessionTTL}
	srv := &api.Server{Cfg: cfg, DB: database, Auth: store, Limiter: auth.NewLoginLimiter(8, 15*time.Minute), Web: web.FS(), Version: version}
	mux := http.NewServeMux()
	srv.Routes(mux)
	if cfg.MCPToken != "" {
		if err := mcpserver.Mount(mux, mcpserver.Options{
			Token: cfg.MCPToken, PublicURL: cfg.PublicURL, PublicHost: cfg.PublicHost(),
			SandboxDir: filepath.Join(cfg.DataDir, "mcp-sandbox"), DebugLog: filepath.Join(cfg.LogDir(), "mcp-debug.log"),
		}); err != nil {
			return err
		}
	} else {
		slog.Warn("STUDIO_MCP_TOKEN not set; /mcp disabled")
	}

	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				store.PurgeExpired(ctx)
			}
		}
	}()

	hs := &http.Server{Addr: cfg.Addr, Handler: api.Middleware(mux), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- hs.ListenAndServe() }()
	slog.Info("listening", "addr", cfg.Addr, "version", version, "public", cfg.PublicURL)
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		shut, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return hs.Shutdown(shut)
	}
	return nil
}

func userCmd(args []string) error {
	if len(args) == 0 || args[0] != "create" {
		return errors.New("usage: user create --username U --name N --role owner|publisher (password read from stdin)")
	}
	fs := flag.NewFlagSet("user create", flag.ContinueOnError)
	username := fs.String("username", "", "login name")
	name := fs.String("name", "", "display name")
	role := fs.String("role", "publisher", "owner or publisher")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	fmt.Fprint(os.Stderr, "password: ")
	pw, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && pw == "" {
		return errors.New("no password on stdin")
	}
	ctx := context.Background()
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		return err
	}
	database, err := db.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer database.Close()
	id, err := (&auth.Store{DB: database, TTL: cfg.SessionTTL}).CreateUser(ctx, *username, *name, strings.TrimRight(pw, "\r\n"), auth.Role(*role))
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "\nuser %s saved (id %d, role %s)\n", *username, id, *role)
	return nil
}
