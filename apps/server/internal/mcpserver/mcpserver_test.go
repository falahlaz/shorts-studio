package mcpserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const token = "test-token-0123456789abcdefgh"

func TestStoreRejectsBadNames(t *testing.T) {
	s := &store{dir: t.TempDir(), uploads: map[string]uploadLink{}}
	code, err := s.create(createEpisodeIn{Title: "T", Slug: "tes"})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../x.md", "a/b.md", ".hidden.md", "x.exe", "", "x.md/"} {
		if _, err := s.write(code, name, []byte("x")); err == nil {
			t.Errorf("write(%q) succeeded, want error", name)
		}
	}
	if _, err := s.write("SPIKE999", "ok.md", []byte("x")); err == nil {
		t.Error("write to unknown episode succeeded")
	}
	if _, err := s.write(code, "ok.md", []byte("x")); err != nil {
		t.Errorf("valid write failed: %v", err)
	}
}

func TestEndToEndNewestProtocol(t *testing.T) {
	mux := http.NewServeMux()
	if err := Mount(mux, Options{Token: token, PublicURL: "http://x", PublicHost: "studio.example", SandboxDir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(mux)
	defer ts.Close()
	// httptest listens on 127.0.0.1, which allowHosts accepts.

	ctx := context.Background()
	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	s, err := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp/" + token}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "create_episode", Arguments: map[string]any{"title": "Tes", "slug": "tes"}})
	if err != nil || res.IsError {
		t.Fatalf("create_episode: %v %+v", err, res)
	}
	if got := res.Content[0].(*mcp.TextContent).Text; got != "created SPIKE001" {
		t.Fatalf("got %q", got)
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
