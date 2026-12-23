package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// runFake runs one job with a shell script standing in for the agent CLI. The
// script finds its arguments in args.txt and the prompt in prompt.txt.
func runFake(t *testing.T, c claim, script string) (finish, string, string) {
	t.Helper()
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "work"), 0o755)
	bin := filepath.Join(root, "agent")
	head := "#!/bin/sh\nprintf '%s\\n' \"$@\" > args.txt\ncat > prompt.txt\nenv > env.txt\n"
	if err := os.WriteFile(bin, []byte(head+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STUDIO_WORKER_TOKEN", "rahasia")
	var mu sync.Mutex
	var log strings.Builder
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var evs []event
		json.NewDecoder(r.Body).Decode(&evs)
		mu.Lock()
		for _, e := range evs {
			log.Write(e.Payload)
			log.WriteByte('\n')
		}
		mu.Unlock()
		w.Write([]byte(`{"cancel":false}`))
	}))
	defer srv.Close()
	w := &worker{base: srv.URL, root: root, codex: bin, claude: bin, claudeExtra: []string{"--strict-mcp-config"},
		hc: &http.Client{Timeout: 5 * time.Second}}
	c.Workdir, c.EpisodeDir, c.Revision, c.Prompt, c.OutputSchema = "work", "ep", "r0001", "Buat video", "{}"
	res := w.exec(context.Background(), &c, slog.Default())
	args, _ := os.ReadFile(filepath.Join(root, "work", "args.txt"))
	prompt, _ := os.ReadFile(filepath.Join(root, "work", "prompt.txt"))
	envs, _ := os.ReadFile(filepath.Join(root, "work", "env.txt"))
	if string(prompt) != "Buat video" {
		t.Fatalf("prompt = %q", prompt)
	}
	if strings.Contains(string(envs), "rahasia") {
		t.Fatal("worker token leaked to the agent")
	}
	mu.Lock()
	defer mu.Unlock()
	return res, string(args), log.String()
}

func TestClaudeRun(t *testing.T) {
	// The tool result is a >8 MB line, like an inlined image.
	res, args, log := runFake(t, claim{Agent: "claude", Kind: "revise", ResumeSession: "cl-0"}, `
echo '{"type":"system","subtype":"init","session_id":"cl-1"}'
echo '{"type":"assistant","session_id":"cl-1","message":{"content":[{"type":"thinking","thinking":""},{"type":"text","text":"Mulai render"},{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ffmpeg -version"}}]}}'
echo '{"type":"user","session_id":"cl-1","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"ffmpeg 7.1","is_error":false}]}}'
printf '{"type":"user","session_id":"cl-1","message":{"content":[{"type":"tool_result","tool_use_id":"t2","content":[{"type":"image","data":"'
head -c 9000000 /dev/zero | tr '\0' 'A'
echo '"}]}]}}'
echo '{"type":"result","subtype":"success","is_error":false,"session_id":"cl-1","result":"x","structured_output":{"status":"needs_approval","reason":"Kredit"}}'
`)
	if res.Status != "needs_approval" || res.Reason != "Kredit" || res.CodexSession != "cl-1" {
		t.Fatalf("finish = %+v", res)
	}
	if !strings.Contains(args, "--resume\ncl-0\n") || !strings.Contains(args, "--strict-mcp-config") {
		t.Fatalf("args:\n%s", args)
	}
	for _, want := range []string{"Mulai render", "$ ffmpeg -version\\nffmpeg 7.1"} {
		if !strings.Contains(log, want) {
			t.Fatalf("log misses %q:\n%s", want, log)
		}
	}
}

func TestClaudeUsageLimit(t *testing.T) {
	res, _, _ := runFake(t, claim{Agent: "claude", Kind: "produce"}, `
echo '{"type":"result","subtype":"success","is_error":true,"session_id":"cl-1","result":"usage limit reached"}'
exit 1
`)
	if res.Status != "failed" || !strings.Contains(res.Reason, "claude berhenti: usage limit reached") {
		t.Fatalf("finish = %+v", res)
	}
}

func TestCodexRun(t *testing.T) {
	res, args, log := runFake(t, claim{Agent: "codex", Kind: "produce"}, `
while [ "$1" != "-o" ]; do shift; done
echo '{"type":"thread.started","thread_id":"cx-1"}'
echo '{"type":"item.completed","item":{"type":"agent_message","text":"Beres"}}'
echo '{"status":"ok","reason":""}' > "$2"
`)
	if res.Status != "ok" || res.CodexSession != "cx-1" || !strings.HasPrefix(args, "exec\n--json\n") || !strings.Contains(log, "Beres") {
		t.Fatalf("finish = %+v\nargs:\n%s\nlog:\n%s", res, args, log)
	}
}

func TestAgentsInstalled(t *testing.T) {
	w := &worker{codex: "sh", claude: "no-such-agent-cli"}
	if got := w.agents(); !slices.Equal(got, []string{"codex"}) {
		t.Fatalf("agents = %v", got)
	}
}

func TestClaudeSettings(t *testing.T) {
	var v struct {
		Allowed []struct {
			URL string `json:"serverUrl"`
		} `json:"allowedMcpServers"`
		Sandbox struct {
			Enabled     bool  `json:"enabled"`
			Unsandboxed *bool `json:"allowUnsandboxedCommands"`
		} `json:"sandbox"`
	}
	if err := json.Unmarshal([]byte(claudeSettings), &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Allowed) != 1 || !strings.Contains(v.Allowed[0].URL, "elevenlabs") {
		t.Fatalf("connectors = %+v", v.Allowed)
	}
	if !v.Sandbox.Enabled || v.Sandbox.Unsandboxed == nil || *v.Sandbox.Unsandboxed {
		t.Fatal("Bash is allowed outright, so the sandbox must be on and mandatory")
	}
	if strings.Contains(claudeTools, " ") || !strings.Contains(claudeTools, ",mcp__claude_ai_Elevenlabs_MCP__creative_generate_speech,") {
		t.Fatalf("tools = %s", claudeTools)
	}
}
