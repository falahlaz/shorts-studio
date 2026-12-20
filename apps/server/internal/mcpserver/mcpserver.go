// Package mcpserver exposes Shorts Studio tools to ChatGPT over MCP.
//
// Phase 0/1: the tools write to a sandbox folder (SandboxDir) so connection
// tests never touch real episodes. Phase 2 replaces the store with the real
// episode service.
package mcpserver

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type Options struct {
	Token      string // shared secret: "Authorization: Bearer <token>" or /mcp/<token>
	PublicURL  string // used to build upload links
	PublicHost string // allowed Host header besides loopback
	SandboxDir string // where test episodes are written
	DebugLog   string // JSONL of MCP request/response bodies; empty disables
}

var (
	slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	codeRe = regexp.MustCompile(`^SPIKE\d{3}$`)
	fileRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}\.(md|txt|json|png|jpg|jpeg|webp|zip)$`)
)

// Mount registers /mcp, /mcp/{secret} and /upload/{id} on mux.
func Mount(mux *http.ServeMux, o Options) error {
	if len(o.Token) < 24 {
		return errors.New("mcp token missing or too short")
	}
	if err := os.MkdirAll(filepath.Join(o.SandboxDir, "episodes"), 0o755); err != nil {
		return err
	}
	st := &store{dir: o.SandboxDir, uploads: map[string]uploadLink{}}
	srv := newServer(st, o)
	// OpenAI's client speaks MCP 2026-07-28, which the SDK serves only in
	// stateless mode. The SDK's localhost DNS-rebinding guard rejects the
	// tunnel's public Host, so allowHosts replaces it with an allowlist.
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: true, DisableLocalhostProtection: true})
	h2 := allowHosts(o.PublicHost, debugLog(o.DebugLog, h))
	mux.Handle("/mcp", requireBearer(o.Token, h2))
	mux.Handle("/mcp/{secret}", requireSecretPath(o.Token, h2))
	mux.HandleFunc("PUT /upload/{id}", st.handleUpload)
	mux.HandleFunc("POST /upload/{id}", st.handleUpload)
	return nil
}

type pingIn struct {
	Note string `json:"note,omitempty" jsonschema:"optional text to echo back"`
}
type listIn struct{}
type createEpisodeIn struct {
	Title    string `json:"title" jsonschema:"episode title"`
	Slug     string `json:"slug" jsonschema:"lowercase slug, letters digits and dashes"`
	Language string `json:"language,omitempty" jsonschema:"id or en"`
}
type saveFileIn struct {
	Code     string `json:"code" jsonschema:"episode code returned by create_episode, e.g. SPIKE001"`
	Filename string `json:"filename" jsonschema:"file name such as script_locked.txt or CODEX_PROMPT.md"`
	Content  string `json:"content" jsonschema:"full text content of the file"`
}
type saveImageIn struct {
	Code     string `json:"code" jsonschema:"episode code"`
	Filename string `json:"filename" jsonschema:"image file name ending in .png, .jpg or .webp"`
	Base64   string `json:"base64" jsonschema:"image bytes encoded as base64 (no data: prefix)"`
}
type uploadLinkIn struct {
	Code     string `json:"code" jsonschema:"episode code"`
	Filename string `json:"filename" jsonschema:"file name to store, e.g. storyboard.png or thumbnail.png"`
}

func newServer(st *store, o Options) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "shorts-studio", Version: "0.1.0"}, &mcp.ServerOptions{
		Instructions: "Shorts Studio (test mode). Use create_episode then save_handoff_file to store a production handoff on the studio server.",
	})
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}

	mcp.AddTool(s, &mcp.Tool{Name: "ping", Description: "Check the connection to the Shorts Studio server.", Annotations: ro},
		func(ctx context.Context, req *mcp.CallToolRequest, in pingIn) (*mcp.CallToolResult, any, error) {
			st.event("ping", map[string]any{"note": in.Note, "client": clientName(req)})
			return text(fmt.Sprintf("pong from shorts-studio at %s; client=%s; note=%q", time.Now().Format(time.RFC3339), clientName(req), in.Note)), nil, nil
		})
	mcp.AddTool(s, &mcp.Tool{Name: "list_episodes", Description: "List test episodes stored on the server.", Annotations: ro},
		func(ctx context.Context, req *mcp.CallToolRequest, _ listIn) (*mcp.CallToolResult, any, error) {
			b, _ := json.MarshalIndent(st.list(), "", "  ")
			return text(string(b)), nil, nil
		})
	mcp.AddTool(s, &mcp.Tool{Name: "create_episode", Description: "Create a new test episode folder on the studio server and return its code."},
		func(ctx context.Context, req *mcp.CallToolRequest, in createEpisodeIn) (*mcp.CallToolResult, any, error) {
			code, err := st.create(in)
			if err != nil {
				return nil, nil, err
			}
			st.event("create_episode", map[string]any{"code": code, "title": in.Title, "client": clientName(req)})
			return text("created " + code), nil, nil
		})
	mcp.AddTool(s, &mcp.Tool{Name: "save_handoff_file", Description: "Save one text file (markdown, txt or json) into the episode handoff folder."},
		func(ctx context.Context, req *mcp.CallToolRequest, in saveFileIn) (*mcp.CallToolResult, any, error) {
			ext := strings.ToLower(filepath.Ext(in.Filename))
			if ext != ".md" && ext != ".txt" && ext != ".json" {
				return nil, nil, errors.New("save_handoff_file only accepts .md, .txt or .json; use save_image or request_upload_link for images")
			}
			if len(in.Content) > 1<<20 {
				return nil, nil, errors.New("content larger than 1 MB")
			}
			p, err := st.write(in.Code, in.Filename, []byte(in.Content))
			if err != nil {
				return nil, nil, err
			}
			st.event("save_handoff_file", map[string]any{"path": p, "bytes": len(in.Content), "client": clientName(req)})
			return text(fmt.Sprintf("saved %s (%d bytes)", p, len(in.Content))), nil, nil
		})
	mcp.AddTool(s, &mcp.Tool{Name: "save_image", Description: "Save an image (storyboard or thumbnail) sent as base64 into the episode handoff folder."},
		func(ctx context.Context, req *mcp.CallToolRequest, in saveImageIn) (*mcp.CallToolResult, any, error) {
			raw := in.Base64
			if i := strings.Index(raw, ","); strings.HasPrefix(raw, "data:") && i > 0 {
				raw = raw[i+1:]
			}
			b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
			if err != nil {
				return nil, nil, fmt.Errorf("invalid base64: %w", err)
			}
			if len(b) > 20<<20 {
				return nil, nil, errors.New("image larger than 20 MB")
			}
			p, err := st.write(in.Code, in.Filename, b)
			if err != nil {
				return nil, nil, err
			}
			st.event("save_image", map[string]any{"path": p, "bytes": len(b), "client": clientName(req)})
			return text(fmt.Sprintf("saved %s (%d bytes, type %s)", p, len(b), http.DetectContentType(b))), nil, nil
		})
	mcp.AddTool(s, &mcp.Tool{Name: "request_upload_link", Description: "Get a one-time URL (valid 30 minutes) to upload a large file such as an image or ZIP with HTTP PUT or POST."},
		func(ctx context.Context, req *mcp.CallToolRequest, in uploadLinkIn) (*mcp.CallToolResult, any, error) {
			if _, err := st.episodeDir(in.Code); err != nil {
				return nil, nil, err
			}
			if !fileRe.MatchString(in.Filename) {
				return nil, nil, errors.New("invalid filename")
			}
			id := randHex(16)
			st.mu.Lock()
			st.uploads[id] = uploadLink{code: in.Code, filename: in.Filename, expires: time.Now().Add(30 * time.Minute)}
			st.mu.Unlock()
			url := o.PublicURL + "/upload/" + id
			st.event("request_upload_link", map[string]any{"code": in.Code, "filename": in.Filename, "client": clientName(req)})
			return text(fmt.Sprintf("Upload the file body with: curl -X PUT --data-binary @%s %s", in.Filename, url)), nil, nil
		})
	return s
}

func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

func clientName(req *mcp.CallToolRequest) string {
	if req == nil || req.Session == nil {
		return "unknown"
	}
	if p := req.Session.InitializeParams(); p != nil && p.ClientInfo != nil {
		return p.ClientInfo.Name + "/" + p.ClientInfo.Version
	}
	return "unknown"
}

// ---------- sandbox store ----------

type uploadLink struct {
	code, filename string
	expires        time.Time
}

type store struct {
	dir     string
	mu      sync.Mutex
	uploads map[string]uploadLink
}

func (s *store) create(in createEpisodeIn) (string, error) {
	if strings.TrimSpace(in.Title) == "" || !slugRe.MatchString(in.Slug) {
		return "", errors.New("title required and slug must match ^[a-z0-9][a-z0-9-]{0,63}$")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, _ := os.ReadDir(filepath.Join(s.dir, "episodes"))
	code := fmt.Sprintf("SPIKE%03d", len(entries)+1)
	d := filepath.Join(s.dir, "episodes", code+"-"+in.Slug)
	if err := os.MkdirAll(filepath.Join(d, "handoff"), 0o755); err != nil {
		return "", err
	}
	meta, _ := json.MarshalIndent(map[string]any{"code": code, "title": in.Title, "slug": in.Slug, "language": in.Language, "created_at": time.Now()}, "", "  ")
	return code, os.WriteFile(filepath.Join(d, "episode.json"), meta, 0o644)
}

func (s *store) episodeDir(code string) (string, error) {
	if !codeRe.MatchString(code) {
		return "", errors.New("unknown episode code")
	}
	m, _ := filepath.Glob(filepath.Join(s.dir, "episodes", code+"-*"))
	if len(m) != 1 {
		return "", errors.New("unknown episode code")
	}
	return m[0], nil
}

func (s *store) write(code, name string, b []byte) (string, error) {
	if !fileRe.MatchString(name) {
		return "", errors.New("invalid filename")
	}
	d, err := s.episodeDir(code)
	if err != nil {
		return "", err
	}
	p := filepath.Join(d, "handoff", name)
	if filepath.Dir(p) != filepath.Join(d, "handoff") {
		return "", errors.New("invalid path")
	}
	if err := os.WriteFile(p, b, 0o644); err != nil {
		return "", err
	}
	rel, _ := filepath.Rel(s.dir, p)
	return rel, nil
}

func (s *store) list() []map[string]any {
	m, _ := filepath.Glob(filepath.Join(s.dir, "episodes", "*", "episode.json"))
	sort.Strings(m)
	out := []map[string]any{}
	for _, p := range m {
		var meta map[string]any
		b, err := os.ReadFile(p)
		if err != nil || json.Unmarshal(b, &meta) != nil {
			continue
		}
		files, _ := os.ReadDir(filepath.Join(filepath.Dir(p), "handoff"))
		names := []string{}
		for _, f := range files {
			names = append(names, f.Name())
		}
		meta["handoff_files"] = names
		out = append(out, meta)
	}
	return out
}

func (s *store) handleUpload(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	u, ok := s.uploads[id]
	if ok {
		delete(s.uploads, id)
	}
	s.mu.Unlock()
	if !ok || time.Now().After(u.expires) {
		http.Error(w, "upload link invalid or expired", http.StatusNotFound)
		return
	}
	body := io.Reader(http.MaxBytesReader(w, r.Body, 90<<20))
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		f, _, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "multipart field 'file' missing", http.StatusBadRequest)
			return
		}
		defer f.Close()
		body = f
	}
	b, err := io.ReadAll(body)
	if err != nil || len(b) == 0 {
		http.Error(w, "empty or too large body", http.StatusBadRequest)
		return
	}
	p, err := s.write(u.code, u.filename, b)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.event("upload", map[string]any{"path": p, "bytes": len(b), "ua": r.UserAgent()})
	fmt.Fprintf(w, "saved %s (%d bytes)\n", p, len(b))
}

func (s *store) event(kind string, data map[string]any) {
	data["kind"] = kind
	slog.Info("mcp event", "data", data)
	data["ts"] = time.Now().Format(time.RFC3339)
	b, _ := json.Marshal(data)
	f, err := os.OpenFile(filepath.Join(s.dir, "events.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(b, '\n'))
}

// ---------- auth, host allowlist, debug log ----------

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

func tokenOK(want, got string) bool {
	return got != "" && subtle.ConstantTimeCompare([]byte(want), []byte(got)) == 1
}

func requireBearer(token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !tokenOK(token, bearer(r)) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="shorts-studio"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func requireSecretPath(token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !tokenOK(token, r.PathValue("secret")) {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func allowHosts(public string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := r.Host
		if h != public && !strings.HasPrefix(h, "127.0.0.1:") && !strings.HasPrefix(h, "localhost:") {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// debugLog records MCP request and response bodies (auth headers excluded) so
// client compatibility problems can be diagnosed from the server side.
func debugLog(path string, next http.Handler) http.Handler {
	if path == "" {
		return next
	}
	var mu sync.Mutex
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		var reqBody []byte
		if r.Body != nil {
			reqBody, _ = io.ReadAll(io.LimitReader(r.Body, 64<<10))
			r.Body = io.NopCloser(strings.NewReader(string(reqBody)))
		}
		rec := &recorder{ResponseWriter: w, code: 200}
		next.ServeHTTP(rec, r)
		hdr := map[string]string{}
		for k, v := range r.Header {
			if k != "Authorization" && k != "Cookie" {
				hdr[k] = strings.Join(v, ",")
			}
		}
		line, _ := json.Marshal(map[string]any{"ts": start.Format(time.RFC3339Nano), "method": r.Method, "ua": r.UserAgent(),
			"req_headers": hdr, "req_body": clip(string(reqBody), 3000), "status": rec.code, "resp_body": clip(rec.body.String(), 3000)})
		mu.Lock()
		defer mu.Unlock()
		if f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
			f.Write(append(line, '\n'))
			f.Close()
		}
	})
}

type recorder struct {
	http.ResponseWriter
	code int
	body strings.Builder
}

func (s *recorder) WriteHeader(c int) { s.code = c; s.ResponseWriter.WriteHeader(c) }
func (s *recorder) Write(b []byte) (int, error) {
	if s.body.Len() < 8000 {
		s.body.Write(b)
	}
	return s.ResponseWriter.Write(b)
}
func (s *recorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}
