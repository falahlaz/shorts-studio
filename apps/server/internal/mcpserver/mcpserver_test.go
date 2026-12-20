package mcpserver

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/falahlaz/shorts-studio/apps/server/internal/db"
	"github.com/falahlaz/shorts-studio/apps/server/internal/episode"
	"github.com/falahlaz/shorts-studio/apps/server/internal/review"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const token = "test-token-0123456789abcdefgh"

// 1x1 PNG
var png1 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII="

func TestEndToEndNewestProtocol(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	eps := &episode.Service{DB: d, ContentRoot: root}
	mux := http.NewServeMux()
	pngBytes, _ := base64.StdEncoding.DecodeString(png1)
	files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/story.png" {
			w.Write(pngBytes)
			return
		}
		w.Write([]byte("not an image"))
	}))
	defer files.Close()
	if err := Mount(mux, Options{Token: token, PublicURL: "http://x", PublicHost: "studio.example", Episodes: eps, Review: &review.Service{DB: d, Episodes: eps},
		FileHosts: []string{"127.0.0.1"}, AllowHTTP: true}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(mux)
	defer ts.Close()

	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	s, err := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp/" + token}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	call := func(name string, args map[string]any) (string, bool) {
		t.Helper()
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return res.Content[0].(*mcp.TextContent).Text, res.IsError
	}
	if txt, isErr := call("create_episode", map[string]any{"title": "Kulkas", "slug": "kulkas", "topic_keys": []string{"kulkas"}}); isErr || !strings.Contains(txt, "EP001") {
		t.Fatalf("create: %s", txt)
	}
	ep := map[string]any{"code": "EP001"}
	with := func(kv ...any) map[string]any {
		m := map[string]any{"code": "EP001"}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	}
	if _, isErr := call("save_handoff_file", with("filename", "../evil.md", "content", "x")); !isErr {
		t.Fatal("path traversal accepted")
	}
	for _, f := range episode.RequiredHandoff {
		if txt, isErr := call("save_handoff_file", with("filename", f, "content", "isi "+f)); isErr {
			t.Fatalf("save %s: %s", f, txt)
		}
	}
	if txt, isErr := call("save_image", with("filename", "thumbnail.png", "base64", "data:image/png;base64,"+png1)); isErr {
		t.Fatalf("save_image: %s", txt)
	}
	if _, isErr := call("save_image", with("filename", "x.png", "base64", base64.StdEncoding.EncodeToString([]byte("not an image")))); !isErr {
		t.Fatal("non-image accepted")
	}
	tools, err := s.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range tools.Tools {
		if tl.Name == "save_file" && fmt.Sprint(tl.Meta["openai/fileParams"]) != "[file]" {
			t.Fatalf("save_file meta = %v", tl.Meta)
		}
	}
	fileArg := func(u string) map[string]any { return map[string]any{"download_url": u, "file_id": "file-1"} }
	if txt, isErr := call("save_file", with("filename", "storyboard.png", "file", fileArg(files.URL+"/story.png"))); isErr || !strings.Contains(txt, "handoff/storyboard.png") {
		t.Fatalf("save_file: %s", txt)
	}
	if _, isErr := call("save_file", with("filename", "thumbnail.png", "file", fileArg(files.URL+"/text"))); !isErr {
		t.Fatal("non-image saved as png")
	}
	if txt, isErr := call("save_file", with("filename", "thumbnail.png", "file", fileArg("https://evil.example/x.png"))); !isErr || !strings.Contains(txt, "not a ChatGPT file host") {
		t.Fatalf("foreign host: %s", txt)
	}
	if txt, isErr := call("save_publish_package", with("platform", "tiktok", "title", "Judul", "description", "Caption", "hashtags", "#a #b")); isErr {
		t.Fatalf("publish: %s", txt)
	}
	if txt, _ := call("mark_handoff_ready", ep); !strings.Contains(txt, "complete") {
		t.Fatalf("ready: %s", txt)
	}
	if txt, _ := call("list_episodes", map[string]any{"query": "kulkas"}); !strings.Contains(txt, "EP001") {
		t.Fatalf("list: %s", txt)
	}
	if txt, _ := call("request_upload_link", with("filename", "storyboard.png")); !strings.Contains(txt, "http://x/upload/") {
		t.Fatalf("link: %s", txt)
	}
	if _, isErr := call("get_review", ep); !isErr {
		t.Fatal("get_review without a preview should fail")
	}
	dir := filepath.Join(root, "Randomly Logical", "episodes", "EP001-kulkas")
	if _, err := os.Stat(filepath.Join(dir, "publish", "thumbnail.png")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "publish", "captions.json")); err != nil {
		t.Fatal(err)
	}

	if r, _ := http.Post(ts.URL+"/mcp", "application/json", strings.NewReader("{}")); r.StatusCode != 401 {
		t.Fatalf("no token = %d, want 401", r.StatusCode)
	}
	if r, _ := http.Post(ts.URL+"/mcp/wrong-token-wrong-token-xx", "application/json", strings.NewReader("{}")); r.StatusCode != 404 {
		t.Fatalf("wrong secret = %d, want 404", r.StatusCode)
	}
	req, _ := http.NewRequest("POST", ts.URL+"/mcp/"+token, strings.NewReader("{}"))
	req.Host = "evil.example"
	if r, _ := http.DefaultClient.Do(req); r.StatusCode != 403 {
		t.Fatalf("foreign host = %d, want 403", r.StatusCode)
	}
}
