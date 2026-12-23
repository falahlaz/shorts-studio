// Package api wires HTTP routes: auth, health, MCP and the web app.
package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"path"
	"strings"
	"sync/atomic"
	"time"

	"github.com/falahlaz/shorts-studio/apps/server/internal/auth"
	"github.com/falahlaz/shorts-studio/apps/server/internal/config"
	"github.com/falahlaz/shorts-studio/apps/server/internal/episode"
	"github.com/falahlaz/shorts-studio/apps/server/internal/events"
	"github.com/falahlaz/shorts-studio/apps/server/internal/jobs"
	"github.com/falahlaz/shorts-studio/apps/server/internal/media"
	"github.com/falahlaz/shorts-studio/apps/server/internal/review"
)

type Server struct {
	Cfg     config.Config
	DB      *sql.DB
	Auth    *auth.Store
	Limiter *auth.LoginLimiter
	Web     fs.FS
	Version string

	Episodes *episode.Service
	Jobs     *jobs.Service
	Review   *review.Service
	Events   *events.Broker
	Media    *media.Service

	workerLast atomic.Int64 // unix seconds of the last worker poll
	// agents the last worker poll said it can run
	workerAgents atomic.Pointer[[]string]
}

// Routes registers the app routes on mux (MCP is mounted separately).
func (s *Server) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("POST /api/auth/login", s.login)
	mux.HandleFunc("POST /api/auth/logout", s.logout)
	mux.Handle("GET /api/me", s.Auth.Require(http.HandlerFunc(s.me)))
	mux.Handle("POST /api/me/password", s.Auth.Require(http.HandlerFunc(s.changePassword)))
	if s.Episodes != nil {
		s.episodeRoutes(mux)
		s.workerRoutes(mux)
	}
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { writeErr(w, http.StatusNotFound, "endpoint tidak ada") })
	mux.Handle("/internal/", localOnly(http.NotFoundHandler()))
	mux.Handle("/", s.spa())
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.DB.PingContext(r.Context()); err != nil {
		writeErr(w, http.StatusServiceUnavailable, "db unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": s.Version})
}

type loginReq struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if ok, wait := s.Limiter.Allowed(ip); !ok {
		w.Header().Set("Retry-After", wait.Round(time.Second).String())
		writeErr(w, http.StatusTooManyRequests, "terlalu banyak percobaan, coba lagi sebentar")
		return
	}
	var req loginReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "request tidak valid")
		return
	}
	token, u, err := s.Auth.Login(r.Context(), req.Username, req.Password, r.UserAgent())
	if errors.Is(err, auth.ErrInvalidLogin) {
		s.Limiter.Fail(ip)
		writeErr(w, http.StatusUnauthorized, err.Error())
		return
	}
	if err != nil {
		slog.Error("login", "err", err)
		writeErr(w, http.StatusInternalServerError, "gagal login")
		return
	}
	s.Limiter.Reset(ip)
	s.Auth.SetCookie(w, token, s.Cfg.CookieSecure)
	slog.Info("login", "user", u.Username, "ip", ip)
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(auth.CookieName); err == nil {
		s.Auth.Logout(r.Context(), c.Value)
	}
	auth.ClearCookie(w, s.Cfg.CookieSecure)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	writeJSON(w, http.StatusOK, u)
}

// spa serves built assets, falling back to index.html for client routes.
func (s *Server) spa() http.Handler {
	files := http.FileServer(http.FS(s.Web))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p != "" {
			if st, err := fs.Stat(s.Web, p); err == nil && !st.IsDir() {
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		index, err := fs.ReadFile(s.Web, "index.html")
		if err != nil {
			http.Error(w, "web app not built", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(index)
	})
}

// localOnly refuses requests that came through the Cloudflare tunnel.
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cf-Connecting-Ip") != "" {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Middleware adds security headers and access logging around h.
func Middleware(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		hd := w.Header()
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Referrer-Policy", "same-origin")
		hd.Set("X-Frame-Options", "DENY")
		if !strings.HasPrefix(r.URL.Path, "/mcp") {
			hd.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; media-src 'self' blob:; style-src 'self' 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'")
		}
		rec := &statusWriter{ResponseWriter: w, code: 200}
		h.ServeHTTP(rec, r)
		p := r.URL.Path
		if strings.HasPrefix(p, "/mcp/") {
			p = "/mcp/<secret>"
		}
		if strings.HasPrefix(p, "/upload/") {
			p = "/upload/<token>"
		}
		if strings.HasPrefix(p, "/assets/") || (p == "/internal/worker/next" && rec.code == http.StatusNoContent) {
			return // static files and idle worker polls would flood the log
		}
		slog.Info("http", "method", r.Method, "path", p, "status", rec.code, "ms", time.Since(start).Milliseconds(), "ip", clientIP(r), "ua", r.UserAgent())
	})
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (s *statusWriter) WriteHeader(c int) { s.code = c; s.ResponseWriter.WriteHeader(c) }
func (s *statusWriter) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func clientIP(r *http.Request) string {
	if ip := r.Header.Get("Cf-Connecting-Ip"); ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Current string `json:"current"`
		Next    string `json:"next"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "body JSON tidak valid")
		return
	}
	u, _ := auth.UserFrom(r.Context())
	c, _ := r.Cookie(auth.CookieName)
	tok := ""
	if c != nil {
		tok = c.Value
	}
	if err := s.Auth.ChangePassword(r.Context(), u.ID, in.Current, in.Next, tok); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
