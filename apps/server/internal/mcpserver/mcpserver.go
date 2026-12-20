// Package mcpserver exposes Shorts Studio tools to ChatGPT over MCP.
//
// Tools can create episodes and write into an episode's handoff/ and publish/
// folders, read review material and propose revision prompts. They can never
// start Codex: only the owner can, from the web app.
package mcpserver

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/falahlaz/shorts-studio/apps/server/internal/episode"
	"github.com/falahlaz/shorts-studio/apps/server/internal/review"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type Options struct {
	Token      string // shared secret: "Authorization: Bearer <token>" or /mcp/<token>
	PublicURL  string // used to build upload and file links
	PublicHost string // allowed Host header besides loopback
	DebugLog   string // JSONL of MCP request/response bodies; empty disables
	Episodes   *episode.Service
	Review     *review.Service
	FileHosts  []string // download hosts for save_file; default ChatGPT's
	AllowHTTP  bool     // tests only: allow http and loopback downloads
}

// Mount registers /mcp and /mcp/{secret} on mux.
func Mount(mux *http.ServeMux, o Options) error {
	if len(o.Token) < 24 {
		return errors.New("mcp token missing or too short")
	}
	srv := newServer(o)
	// OpenAI's client speaks MCP 2026-07-28, which the SDK serves only in
	// stateless mode. The SDK's localhost DNS-rebinding guard rejects the
	// tunnel's public Host, so allowHosts replaces it with an allowlist.
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: true, DisableLocalhostProtection: true})
	h2 := allowHosts(o.PublicHost, debugLog(o.DebugLog, h))
	mux.Handle("/mcp", requireBearer(o.Token, h2))
	mux.Handle("/mcp/{secret}", requireSecretPath(o.Token, h2))
	return nil
}

const instructions = `Shorts Studio stores YouTube Shorts productions on the studio server.
Creative flow: create_episode → save_handoff_file for each text file (CODEX_PROMPT.md, script_locked.txt, script_tts.txt, shot_directions.md, narration_direction.md, acceptance_criteria.md, audio_subtitles.md, voice_config.json) → save_file for images from the conversation (storyboard.png goes to handoff/, thumbnail.png to publish/) → save_publish_package for youtube, tiktok and facebook → mark_handoff_ready.
If save_file is not possible, use request_upload_link and ask the owner to download the image from the chat and upload it at that link; you cannot upload to it yourself.
Revision flow: get_review shows the owner's timestamped notes and Codex's reports for the latest preview; write a precise Codex revision prompt and store it with submit_revision_prompt. The owner starts Codex from the web app.`

type ref struct {
	Code    string `json:"code" jsonschema:"episode code, e.g. EP020"`
	Channel string `json:"channel,omitempty" jsonschema:"channel slug; default randomly-logical"`
}

type pingIn struct {
	Note string `json:"note,omitempty" jsonschema:"optional text to echo back"`
}
type listIn struct {
	Channel string `json:"channel,omitempty" jsonschema:"channel slug; default all channels"`
	Stage   string `json:"stage,omitempty" jsonschema:"handoff, production, review, final_render, final, distribution or published"`
	Query   string `json:"query,omitempty" jsonschema:"case-insensitive text matched against title, slug and topic keys"`
}
type createIn struct {
	Channel   string   `json:"channel,omitempty" jsonschema:"channel slug; default randomly-logical"`
	Code      string   `json:"code,omitempty" jsonschema:"optional explicit code like EP020; omit to get the next free code"`
	Title     string   `json:"title" jsonschema:"episode title"`
	Slug      string   `json:"slug" jsonschema:"lowercase slug with dashes, e.g. gue-buka-kulkas-tengah-malam"`
	Language  string   `json:"language,omitempty" jsonschema:"id or en"`
	TopicKeys []string `json:"topic_keys,omitempty" jsonschema:"short keys used to detect duplicate topics"`
}
type saveTextIn struct {
	ref
	Filename string `json:"filename" jsonschema:"file name such as script_locked.txt or CODEX_PROMPT.md (.md, .txt, .json)"`
	Content  string `json:"content" jsonschema:"full text content of the file"`
}
type saveImageIn struct {
	ref
	Filename string `json:"filename" jsonschema:"storyboard.png, thumbnail.png or another .png/.jpg/.webp name; thumbnail.* goes to publish/"`
	Base64   string `json:"base64" jsonschema:"image bytes encoded as base64 (a data: URL prefix is accepted)"`
}
type saveFileIn struct {
	ref
	Filename string  `json:"filename" jsonschema:"name to store it as, e.g. storyboard.png, thumbnail.png or rig.zip; thumbnail.* goes to publish/, everything else to handoff/"`
	File     fileRef `json:"file" jsonschema:"the image or file from this conversation"`
}
type uploadLinkIn struct {
	ref
	Filename string `json:"filename" jsonschema:"file name to store, e.g. storyboard.png, thumbnail.png or rig.zip"`
}
type publishIn struct {
	ref
	Platform    string `json:"platform" jsonschema:"youtube, tiktok or facebook"`
	Title       string `json:"title" jsonschema:"post title (for TikTok/Facebook the first line of the caption)"`
	Description string `json:"description" jsonschema:"description or caption body"`
	Hashtags    string `json:"hashtags,omitempty" jsonschema:"space-separated hashtags"`
}
type reviewIn struct {
	ref
	Revision string `json:"revision,omitempty" jsonschema:"revision label like r0001; default the latest"`
}
type revisionPromptIn struct {
	ref
	Prompt string `json:"prompt" jsonschema:"the complete Codex revision prompt"`
}

func newServer(o Options) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "shorts-studio", Version: "1.0.0"}, &mcp.ServerOptions{Instructions: instructions})
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	eps := o.Episodes

	find := func(ctx context.Context, r ref) (episode.Episode, error) { return eps.Find(ctx, r.Channel, r.Code) }

	mcp.AddTool(s, &mcp.Tool{Name: "ping", Description: "Check the connection to the Shorts Studio server.", Annotations: ro},
		func(ctx context.Context, req *mcp.CallToolRequest, in pingIn) (*mcp.CallToolResult, any, error) {
			return text(fmt.Sprintf("pong from shorts-studio at %s; note=%q", time.Now().Format(time.RFC3339), in.Note)), nil, nil
		})

	mcp.AddTool(s, &mcp.Tool{Name: "list_episodes", Description: "List episodes with code, title, stage, topic keys and missing handoff files. Use it to pick the next code and to avoid duplicate topics.", Annotations: ro},
		func(ctx context.Context, req *mcp.CallToolRequest, in listIn) (*mcp.CallToolResult, any, error) {
			list, err := eps.List(ctx, episode.ListFilter{Channel: in.Channel, Stage: in.Stage})
			if err != nil {
				return nil, nil, err
			}
			q := strings.ToLower(strings.TrimSpace(in.Query))
			type row struct {
				Code, Channel, Title, Slug, Stage string
				TopicKeys, MissingHandoff         []string
			}
			out := []row{}
			for _, e := range list {
				hay := strings.ToLower(e.Title + " " + e.Slug + " " + strings.Join(e.TopicKeys, " "))
				if q != "" && !strings.Contains(hay, q) {
					continue
				}
				out = append(out, row{e.Code, e.Channel, e.Title, e.Slug, e.Stage, e.TopicKeys, e.MissingHandoff})
			}
			return jsonText(out), nil, nil
		})

	mcp.AddTool(s, &mcp.Tool{Name: "get_episode", Description: "Get one episode: stage, files, revisions and publish packages.", Annotations: ro},
		func(ctx context.Context, req *mcp.CallToolRequest, in ref) (*mcp.CallToolResult, any, error) {
			e, err := find(ctx, in)
			if err != nil {
				return nil, nil, err
			}
			d, err := eps.Detail(ctx, e.ID)
			if err != nil {
				return nil, nil, err
			}
			d.Activity = nil
			return jsonText(d), nil, nil
		})

	mcp.AddTool(s, &mcp.Tool{Name: "create_episode", Description: "Create a new episode folder on the studio server. Returns its code (next free EPnnn unless code is given)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in createIn) (*mcp.CallToolResult, any, error) {
			e, err := eps.Create(ctx, episode.CreateInput{Channel: in.Channel, Code: in.Code, Title: in.Title, Slug: in.Slug, Language: in.Language, TopicKeys: in.TopicKeys}, "chatgpt")
			if err != nil {
				return nil, nil, err
			}
			return text(fmt.Sprintf("Created %s (%s) in %s. Next: save the handoff files, images and publish packages, then mark_handoff_ready.", e.Code, e.Title, e.ChannelName)), nil, nil
		})

	mcp.AddTool(s, &mcp.Tool{Name: "save_handoff_file", Description: "Save one text file (.md, .txt or .json) into the episode's handoff folder. Overwrites a file with the same name."},
		func(ctx context.Context, req *mcp.CallToolRequest, in saveTextIn) (*mcp.CallToolResult, any, error) {
			if len(in.Content) > 1<<20 {
				return nil, nil, errors.New("content larger than 1 MB")
			}
			e, err := find(ctx, in.ref)
			if err != nil {
				return nil, nil, err
			}
			rel, err := eps.WriteFile(ctx, e, "handoff", in.Filename, []byte(in.Content), episode.TextExts, "chatgpt")
			if err != nil {
				return nil, nil, err
			}
			return text(fmt.Sprintf("Saved %s/%s (%d bytes).%s", e.Code, rel, len(in.Content), missingNote(ctx, eps, e.ID))), nil, nil
		})

	fetch := newFetcher(o.FileHosts, o.AllowHTTP)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "save_file",
		Description: "Save an image or file from this conversation (for example the generated storyboard or thumbnail) into the episode. Pass the file itself in the file parameter; no base64 needed. storyboard.* goes to handoff/, thumbnail.* to publish/.",
		Meta:        mcp.Meta{"openai/fileParams": []string{"file"}},
	}, func(ctx context.Context, req *mcp.CallToolRequest, in saveFileIn) (*mcp.CallToolResult, any, error) {
		if in.File.DownloadURL == "" {
			return nil, nil, fmt.Errorf("file.download_url is empty (file_id %q); attach the file from the conversation", in.File.FileID)
		}
		e, err := find(ctx, in.ref)
		if err != nil {
			return nil, nil, err
		}
		if err := episode.ValidFileName(in.Filename, episode.AssetExts); err != nil {
			return nil, nil, err
		}
		b, ctype, err := fetch.get(ctx, in.File.DownloadURL)
		if err != nil {
			return nil, nil, err
		}
		if episode.ImageExts[strings.ToLower(filepath.Ext(in.Filename))] {
			if sniff := http.DetectContentType(b); !strings.HasPrefix(sniff, "image/") {
				return nil, nil, fmt.Errorf("downloaded data is %s (server said %q), not an image", sniff, ctype)
			}
		}
		rel, err := eps.WriteFile(ctx, e, episode.AreaFor(in.Filename), in.Filename, b, episode.AssetExts, "chatgpt")
		if err != nil {
			return nil, nil, err
		}
		return text(fmt.Sprintf("Saved %s/%s (%d bytes).", e.Code, rel, len(b))), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{Name: "save_image", Description: "Save a SMALL image sent as base64 (under ~100 KB). For images from the conversation use save_file instead."},
		func(ctx context.Context, req *mcp.CallToolRequest, in saveImageIn) (*mcp.CallToolResult, any, error) {
			raw := strings.TrimSpace(in.Base64)
			if i := strings.Index(raw, ","); strings.HasPrefix(raw, "data:") && i > 0 {
				raw = raw[i+1:]
			}
			b, err := base64.StdEncoding.DecodeString(raw)
			if err != nil {
				return nil, nil, fmt.Errorf("invalid base64: %w", err)
			}
			if len(b) > 20<<20 {
				return nil, nil, errors.New("image larger than 20 MB; use request_upload_link")
			}
			if ct := http.DetectContentType(b); !strings.HasPrefix(ct, "image/") {
				return nil, nil, fmt.Errorf("data is %s, not an image", ct)
			}
			e, err := find(ctx, in.ref)
			if err != nil {
				return nil, nil, err
			}
			rel, err := eps.WriteFile(ctx, e, episode.AreaFor(in.Filename), in.Filename, b, episode.ImageExts, "chatgpt")
			if err != nil {
				return nil, nil, err
			}
			return text(fmt.Sprintf("Saved %s/%s (%d bytes).", e.Code, rel, len(b))), nil, nil
		})

	mcp.AddTool(s, &mcp.Tool{Name: "request_upload_link", Description: "Fallback when save_file fails: get a one-time URL (valid 24 hours) where the OWNER uploads a file in the browser. You cannot upload to it yourself; give the link to the owner and tell them to download the file from this chat first and pick it on that page."},
		func(ctx context.Context, req *mcp.CallToolRequest, in uploadLinkIn) (*mcp.CallToolResult, any, error) {
			e, err := find(ctx, in.ref)
			if err != nil {
				return nil, nil, err
			}
			token, err := eps.CreateUploadLink(ctx, e, in.Filename, 24*time.Hour)
			if err != nil {
				return nil, nil, err
			}
			url := o.PublicURL + "/upload/" + token
			return text(fmt.Sprintf("Give this to the owner: download %s from this chat, open %s (one use, valid 24 hours) and pick the file. Tools with network access can also PUT the raw bytes to that URL.", in.Filename, url)), nil, nil
		})

	mcp.AddTool(s, &mcp.Tool{Name: "save_publish_package", Description: "Save the title, description/caption and hashtags for one platform (youtube, tiktok or facebook)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in publishIn) (*mcp.CallToolResult, any, error) {
			e, err := find(ctx, in.ref)
			if err != nil {
				return nil, nil, err
			}
			if err := eps.SavePublish(ctx, e, episode.PublishPackage{Platform: in.Platform, Title: in.Title, Description: in.Description, Hashtags: in.Hashtags}, "chatgpt"); err != nil {
				return nil, nil, err
			}
			return text(fmt.Sprintf("Saved %s publish package for %s.", in.Platform, e.Code)), nil, nil
		})

	mcp.AddTool(s, &mcp.Tool{Name: "mark_handoff_ready", Description: "Tell the owner the creative handoff is complete. Returns required files that are still missing."},
		func(ctx context.Context, req *mcp.CallToolRequest, in ref) (*mcp.CallToolResult, any, error) {
			e, err := find(ctx, in)
			if err != nil {
				return nil, nil, err
			}
			missing, err := eps.MarkHandoffReady(ctx, e, "chatgpt")
			if err != nil {
				return nil, nil, err
			}
			if len(missing) > 0 {
				return text(fmt.Sprintf("%s is flagged for the owner, but these required files are missing: %s", e.Code, strings.Join(missing, ", "))), nil, nil
			}
			return text(fmt.Sprintf("%s handoff is complete. The owner can start production from the web app.", e.Code)), nil, nil
		})

	if o.Review != nil {
		mcp.AddTool(s, &mcp.Tool{Name: "get_review", Description: "Get the owner's timestamped review notes and Codex's reports for a preview revision, plus links to the contact sheet and preview.", Annotations: ro},
			func(ctx context.Context, req *mcp.CallToolRequest, in reviewIn) (*mcp.CallToolResult, any, error) {
				e, err := find(ctx, in.ref)
				if err != nil {
					return nil, nil, err
				}
				pkg, err := o.Review.Package(ctx, e, in.Revision, o.PublicURL)
				if err != nil {
					return nil, nil, err
				}
				return jsonText(pkg), nil, nil
			})
		mcp.AddTool(s, &mcp.Tool{Name: "submit_revision_prompt", Description: "Store a Codex revision prompt for the latest preview. It appears in the web app; the owner reviews it and starts Codex."},
			func(ctx context.Context, req *mcp.CallToolRequest, in revisionPromptIn) (*mcp.CallToolResult, any, error) {
				e, err := find(ctx, in.ref)
				if err != nil {
					return nil, nil, err
				}
				id, err := o.Review.SubmitPrompt(ctx, e, in.Prompt, "chatgpt")
				if err != nil {
					return nil, nil, err
				}
				return text(fmt.Sprintf("Stored revision prompt #%d for %s. The owner will see it on the review page.", id, e.Code)), nil, nil
			})
	}
	return s
}

func missingNote(ctx context.Context, eps *episode.Service, id int64) string {
	e, err := eps.GetByID(ctx, id)
	if err != nil || len(e.MissingHandoff) == 0 {
		return " All required handoff files are present."
	}
	return " Still missing: " + strings.Join(e.MissingHandoff, ", ")
}

func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

func jsonText(v any) *mcp.CallToolResult {
	b, _ := json.MarshalIndent(v, "", "  ")
	return text(string(b))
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
		os.MkdirAll(filepath.Dir(path), 0o755)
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
