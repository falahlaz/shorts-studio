// Command worker runs production jobs for Shorts Studio on the host, where the
// Codex and Claude CLIs and their logins live. It polls the app over loopback,
// runs one `codex exec` or `claude -p` at a time, streams its JSON events back, and reports the
// outcome. It never decides what to run: the owner queues jobs in the app.
//
//	STUDIO_URL=http://127.0.0.1:8094 STUDIO_WORKER_TOKEN=... CONTENT_ROOT=~/Contents worker
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

type claim struct {
	ID             int64  `json:"id"`
	Code           string `json:"code"`
	Kind           string `json:"kind"`
	Agent          string `json:"agent"`
	Revision       string `json:"revision"`
	EpisodeDir     string `json:"episode_dir"`
	Workdir        string `json:"workdir"`
	Prompt         string `json:"prompt"`
	ResumeSession  string `json:"resume_session"`
	OutputSchema   string `json:"output_schema"`
	TimeoutMinutes int    `json:"timeout_minutes"`
}

type event struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

type finish struct {
	Status       string `json:"status"`
	Reason       string `json:"reason"`
	Summary      string `json:"summary"`
	ExitCode     *int   `json:"exit_code"`
	CodexSession string `json:"codex_session"`
}

type worker struct {
	base, token, root, id string
	codex, claude         string
	extra, resumeExtra    []string // Codex flags
	claudeExtra           []string
	hc                    *http.Client
}

// parsed is what one line of agent output means to the job.
type parsed struct {
	events  []event
	session string
	final   []byte // the final status message, when the stream carries it
	err     string // the agent's own error message
}

// agents lists the CLIs installed on this host. Checked on every poll so a
// newly installed one is picked up without a restart.
func (w *worker) agents() []string {
	out := []string{}
	for _, a := range [][2]string{{"codex", w.codex}, {"claude", w.claude}} {
		if _, err := exec.LookPath(a[1]); err == nil {
			out = append(out, a[0])
		}
	}
	return out
}

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))
	home, _ := os.UserHomeDir()
	host, _ := os.Hostname()
	w := &worker{
		base:   strings.TrimRight(env("STUDIO_URL", "http://127.0.0.1:8094"), "/"),
		token:  os.Getenv("STUDIO_WORKER_TOKEN"),
		root:   env("CONTENT_ROOT", filepath.Join(home, "Contents")),
		codex:  env("CODEX_BIN", "codex"),
		claude: env("CLAUDE_BIN", "claude"),
		id:     "worker@" + host,
		hc:     &http.Client{Timeout: 30 * time.Second},
	}
	// New runs: --approve-for-me (implies the workspace-write sandbox, so no
	// -s) with network for TTS and asset downloads. `exec resume` accepts
	// neither --approve-for-me nor -s/--add-dir, so resumed runs set the
	// sandbox through config and never ask for approval (exec cannot answer).
	w.extra = strings.Fields(env("CODEX_EXTRA_ARGS", `--approve-for-me -c sandbox_workspace_write.network_access=true`))
	w.resumeExtra = strings.Fields(env("CODEX_RESUME_ARGS", `-c sandbox_mode="workspace-write" -c sandbox_workspace_write.network_access=true -c approval_policy="never"`))
	// Bash is allowed outright because the sandbox cannot be switched off (see
	// claudeSettings). No personal connectors (Gmail, Jira, ...) in production.
	w.claudeExtra = strings.Fields(env("CLAUDE_EXTRA_ARGS", `--strict-mcp-config --allowedTools Bash,WebSearch,WebFetch`))
	if w.token == "" {
		fmt.Fprintln(os.Stderr, "STUDIO_WORKER_TOKEN is required")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	slog.Info("worker started", "app", w.base, "content_root", w.root, "agents", w.agents())
	for ctx.Err() == nil {
		c, err := w.next(ctx)
		if err != nil {
			slog.Warn("poll failed", "err", err)
			sleep(ctx, 15*time.Second)
			continue
		}
		if c == nil {
			sleep(ctx, 5*time.Second)
			continue
		}
		w.run(ctx, c)
	}
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func (w *worker) post(ctx context.Context, path string, body any, out any) (int, error) {
	b, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, w.base+path, bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+w.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := w.hc.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 2000))
		return res.StatusCode, fmt.Errorf("%s: %d %s", path, res.StatusCode, msg)
	}
	if out != nil && res.StatusCode != http.StatusNoContent {
		return res.StatusCode, json.NewDecoder(res.Body).Decode(out)
	}
	return res.StatusCode, nil
}

func (w *worker) next(ctx context.Context) (*claim, error) {
	var c claim
	code, err := w.post(ctx, "/internal/worker/next", map[string]any{"worker_id": w.id, "agents": w.agents()}, &c)
	if err != nil || code == http.StatusNoContent {
		return nil, err
	}
	return &c, nil
}

// run executes one job and always reports a finish, even on worker errors.
func (w *worker) run(parent context.Context, c *claim) {
	log := slog.With("job", c.ID, "code", c.Code, "kind", c.Kind, "agent", c.Agent)
	log.Info("job started")
	res := w.exec(parent, c, log)
	// Report with a fresh context so shutdown still records the outcome.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for i := 0; i < 5; i++ {
		if _, err := w.post(ctx, fmt.Sprintf("/internal/jobs/%d/finish", c.ID), res, nil); err == nil {
			break
		} else {
			log.Warn("finish report failed", "err", err)
			time.Sleep(2 * time.Second)
		}
	}
	log.Info("job finished", "status", res.Status, "reason", res.Reason)
}

func (w *worker) exec(parent context.Context, c *claim, log *slog.Logger) finish {
	workdir := filepath.Join(w.root, filepath.FromSlash(c.Workdir))
	epDir := filepath.Join(w.root, filepath.FromSlash(c.EpisodeDir))
	outDir := filepath.Join(epDir, "review", c.Revision)
	if c.Kind == "final" {
		outDir = filepath.Join(epDir, "final")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return finish{Status: "failed", Reason: "buat folder output: " + err.Error()}
	}
	tmp, err := os.MkdirTemp("", "studio-job-")
	if err != nil {
		return finish{Status: "failed", Reason: err.Error()}
	}
	defer os.RemoveAll(tmp)
	schema := filepath.Join(tmp, "schema.json")
	last := filepath.Join(tmp, "last.json")
	os.WriteFile(schema, []byte(c.OutputSchema), 0o600)

	name, bin, args := "codex", w.codex, codexArgs(c, workdir, epDir, last, schema, w.extra, w.resumeExtra)
	parse := func(line []byte) parsed {
		ev, sid := translate(line)
		p := parsed{session: sid}
		if ev != nil {
			p.events = []event{*ev}
		}
		return p
	}
	if c.Agent == "claude" {
		settings := filepath.Join(tmp, "settings.json")
		if err := os.WriteFile(settings, []byte(claudeSettings), 0o600); err != nil {
			return finish{Status: "failed", Reason: err.Error()}
		}
		name, bin, args = "claude", w.claude, claudeArgs(c, epDir, settings, w.claudeExtra)
		parse = (&claudeStream{}).line
	}
	timeout := time.Duration(max(c.TimeoutMinutes, 10)) * time.Minute
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = workdir
	cmd.Env = agentEnv(os.Environ())
	cmd.Stdin = strings.NewReader(c.Prompt)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = 20 * time.Second
	stdout, _ := cmd.StdoutPipe()
	var stderr bytes.Buffer
	cmd.Stderr = &limitWriter{w: &stderr, n: 64 << 10}
	if err := cmd.Start(); err != nil {
		return finish{Status: "failed", Reason: name + " tidak bisa dijalankan: " + err.Error()}
	}

	// Batch events to the app; the reply says whether the owner cancelled.
	var mu sync.Mutex
	var batch []event
	cancelled := false
	session := c.ResumeSession
	flush := func() {
		mu.Lock()
		b := batch
		batch = nil
		mu.Unlock()
		if len(b) == 0 {
			b = []event{} // heartbeat
		}
		var r struct {
			Cancel bool `json:"cancel"`
		}
		if _, err := w.post(context.Background(), fmt.Sprintf("/internal/jobs/%d/events", c.ID), b, &r); err != nil {
			log.Warn("send events", "err", err)
			return
		}
		if r.Cancel && !cancelled {
			cancelled = true
			log.Info("cancel requested")
			cancel()
		}
	}
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				flush()
			}
		}
	}()
	// No line limit: Claude inlines the images it looks at, and a scanner that
	// gives up on a long line would leave the agent blocked on a full pipe.
	var final []byte
	agentErr := ""
	rd := bufio.NewReaderSize(stdout, 1<<20)
	for {
		line, rerr := rd.ReadBytes('\n')
		if line = bytes.TrimSpace(line); len(line) > 0 {
			p := parse(line)
			if p.session != "" {
				session = p.session
			}
			if p.final != nil {
				final = p.final
			}
			if p.err != "" {
				agentErr = p.err
			}
			mu.Lock()
			batch = append(batch, p.events...)
			mu.Unlock()
		}
		if rerr != nil {
			break
		}
	}
	err = cmd.Wait()
	close(done)
	flush()

	code := 0
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	res := finish{ExitCode: &code, CodexSession: session}
	if cancelled {
		res.Status, res.Reason = "cancelled", "dibatalkan dari web"
		return res
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		res.Status, res.Reason = "failed", fmt.Sprintf("timeout setelah %s", timeout)
		return res
	}
	if parent.Err() != nil {
		res.Status, res.Reason = "failed", "worker dimatikan saat job jalan"
		return res
	}
	msg := final
	if msg == nil {
		msg, _ = os.ReadFile(last) // Codex writes it with -o
	}
	res.Summary = strings.TrimSpace(string(msg))
	var st struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if json.Unmarshal(msg, &st) == nil && st.Status != "" {
		res.Status, res.Reason = st.Status, st.Reason
		return res
	}
	res.Status = "failed"
	switch {
	case agentErr != "":
		res.Reason = name + " berhenti: " + tail(agentErr, 600)
	case err != nil:
		res.Reason = fmt.Sprintf("%s keluar dengan error (%v): %s", name, err, tail(stderr.String(), 600))
	default:
		res.Reason = name + " selesai tanpa status akhir yang valid"
	}
	return res
}

// agentEnv drops the app's own secrets, which the unit loads from .env.
func agentEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if !strings.HasPrefix(kv, "STUDIO_") {
			out = append(out, kv)
		}
	}
	return out
}

// translate turns one `codex exec --json` line into a compact job event and
// returns the session id when the line announces it.
func translate(line []byte) (*event, string) {
	var v map[string]any
	if json.Unmarshal(line, &v) != nil {
		return mk("log", "raw", string(line)), ""
	}
	typ, _ := v["type"].(string)
	sid := ""
	for _, k := range []string{"thread_id", "session_id"} {
		if s, ok := v[k].(string); ok {
			sid = s
		}
	}
	item, _ := v["item"].(map[string]any)
	itype, _ := item["type"].(string)
	switch {
	case typ == "thread.started" || typ == "session.created":
		return mk("status", "session", sid), sid
	case typ == "turn.started":
		return mk("progress", "turn", "Codex mulai bekerja"), sid
	case typ == "turn.completed":
		return mk("status", "turn", "Putaran selesai"), sid
	case typ == "turn.failed" || typ == "error":
		msg, _ := v["message"].(string)
		if e, ok := v["error"].(map[string]any); ok {
			msg, _ = e["message"].(string)
		}
		return mk("status", "error", msg), sid
	case strings.HasPrefix(typ, "item.") && item != nil:
		if typ == "item.updated" {
			return nil, sid
		}
		switch itype {
		case "agent_message":
			t, _ := item["text"].(string)
			return mk("log", "message", t), sid
		case "reasoning":
			t, _ := item["text"].(string)
			return mk("progress", "thinking", t), sid
		case "command_execution":
			cmd, _ := item["command"].(string)
			if typ == "item.started" {
				return mk("progress", "command", "$ "+cmd), sid
			}
			out, _ := item["aggregated_output"].(string)
			ec := ""
			if x, ok := item["exit_code"].(float64); ok {
				ec = fmt.Sprintf(" (exit %d)", int(x))
			}
			return mk("log", "command", "$ "+cmd+ec+"\n"+tail(out, 1500)), sid
		case "file_change":
			b, _ := json.Marshal(item["changes"])
			return mk("log", "files", "Ubah file: "+tail(string(b), 1000)), sid
		case "todo_list":
			b, _ := json.Marshal(item["items"])
			return mk("progress", "plan", tail(string(b), 1500)), sid
		case "web_search", "mcp_tool_call":
			b, _ := json.Marshal(item)
			return mk("log", itype, tail(string(b), 800)), sid
		}
		if typ == "item.completed" {
			return mk("log", itype, ""), sid
		}
	}
	return nil, sid
}

func mk(typ, kind, text string) *event {
	b, _ := json.Marshal(map[string]string{"kind": kind, "text": tail(text, 4000)})
	return &event{Type: typ, Payload: b}
}

func tail(s string, n int) string {
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}

type limitWriter struct {
	w io.Writer
	n int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if l.n <= 0 {
		return len(p), nil
	}
	q := p
	if len(q) > l.n {
		q = q[:l.n]
	}
	l.n -= len(q)
	l.w.Write(q)
	return len(p), nil
}

// codexArgs builds the command line; prompt comes from stdin ("-").
func codexArgs(c *claim, workdir, epDir, last, schema string, extra, resumeExtra []string) []string {
	if c.ResumeSession != "" {
		args := []string{"exec", "resume", "--json", "--skip-git-repo-check", "-o", last, "--output-schema", schema,
			"-c", fmt.Sprintf(`sandbox_workspace_write.writable_roots=[%q]`, epDir)}
		args = append(args, resumeExtra...)
		return append(args, c.ResumeSession, "-")
	}
	args := []string{"exec", "--json", "--skip-git-repo-check", "-C", workdir, "--add-dir", epDir, "-o", last, "--output-schema", schema}
	args = append(args, extra...)
	return append(args, "-")
}
