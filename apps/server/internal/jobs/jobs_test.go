package jobs_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/falahlaz/shorts-studio/apps/server/internal/db"
	"github.com/falahlaz/shorts-studio/apps/server/internal/episode"
	"github.com/falahlaz/shorts-studio/apps/server/internal/jobs"
	"github.com/falahlaz/shorts-studio/apps/server/internal/review"
)

func TestLifecycle(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	eps := &episode.Service{DB: d, ContentRoot: root}
	js := &jobs.Service{DB: d, Episodes: eps}
	rv := &review.Service{DB: d, Episodes: eps}

	e, err := eps.Create(ctx, episode.CreateInput{Title: "Kulkas", Slug: "kulkas"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := js.Enqueue(ctx, e, "produce", "", nil, "t"); err == nil {
		t.Fatal("produce without handoff accepted")
	}
	for _, f := range episode.RequiredHandoff {
		eps.WriteFile(ctx, e, "handoff", f, []byte("Buat video kulkas."), episode.TextExts, "t")
	}
	e, _ = eps.GetByID(ctx, e.ID)
	j, err := js.Enqueue(ctx, e, "produce", "", nil, "user:falah")
	if err != nil {
		t.Fatal(err)
	}
	if j.Revision != "r0001" {
		t.Fatalf("revision = %s", j.Revision)
	}
	if _, err := js.Enqueue(ctx, e, "produce", "", nil, "t"); err == nil {
		t.Fatal("second job accepted while one is queued")
	}
	c, err := js.Next(ctx, "w1", nil)
	if err != nil || c == nil {
		t.Fatalf("next: %v %v", c, err)
	}
	if c.Workdir != "Randomly Logical/shorts-studio" {
		t.Fatalf("workdir = %s", c.Workdir)
	}
	if !strings.Contains(c.Prompt, "Buat video kulkas.") || !strings.Contains(c.Prompt, "../episodes/EP001-kulkas/review/r0001/") {
		t.Fatalf("prompt:\n%s", c.Prompt)
	}
	if c2, _ := js.Next(ctx, "w2", nil); c2 != nil {
		t.Fatal("claimed a second job while one runs")
	}
	cancel, err := js.AppendEvents(ctx, j.ID, []jobs.Event{{Type: "log", Payload: json.RawMessage(`{"text":"halo"}`)}})
	if err != nil || cancel {
		t.Fatalf("append: %v %v", cancel, err)
	}
	if got, _ := js.Get(ctx, j.ID); got.LastLine != "halo" {
		t.Fatalf("last line = %q", got.LastLine)
	}

	// Codex wrote the preview.
	dir := filepath.Join(root, "Randomly Logical", "episodes", "EP001-kulkas", "review", "r0001")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "EP001-preview.mp4"), []byte("v"), 0o644)
	summary := `{"status":"ok","reason":"","checks":{"fact_check":"pass","technical":"pass","licensing":"fail"},"duration_seconds":42,"notes":"x"}`
	if err := js.Finish(ctx, j.ID, jobs.FinishInput{Status: "ok", Summary: summary, CodexSession: "sess-1"}); err != nil {
		t.Fatal(err)
	}
	e, _ = eps.GetByID(ctx, e.ID)
	if e.Stage != "review" || !e.NeedsAttention {
		t.Fatalf("after produce: stage=%s attention=%v", e.Stage, e.NeedsAttention)
	}
	det, _ := eps.Detail(ctx, e.ID)
	if det.Revisions[0].Licensing != "fail" || det.Revisions[0].FactCheck != "pass" {
		t.Fatalf("checks = %+v", det.Revisions[0])
	}

	// Review note → prompt → revise resumes the session into r0002.
	tc := int64(3200)
	if _, err := rv.AddNote(ctx, e, "", &tc, "Teks kepotong di detik 3", 0, "t"); err != nil {
		t.Fatal(err)
	}
	pkg, err := rv.Package(ctx, e, "", "https://studio")
	if err != nil || len(pkg.Notes) != 1 || pkg.Revision != "r0001" {
		t.Fatalf("package: %+v %v", pkg, err)
	}
	pid, err := rv.SubmitPrompt(ctx, e, "Perbaiki teks yang kepotong di detik 3 dan geser ke atas.", "chatgpt")
	if err != nil {
		t.Fatal(err)
	}
	e, _ = eps.GetByID(ctx, e.ID)
	j2, err := js.Enqueue(ctx, e, "revise", "", &pid, "t")
	if err != nil {
		t.Fatal(err)
	}
	c, _ = js.Next(ctx, "w1", nil)
	if c.Revision != "r0002" || c.ResumeSession != "sess-1" || !strings.Contains(c.Prompt, "geser ke atas") {
		t.Fatalf("revise claim: rev=%s resume=%s", c.Revision, c.ResumeSession)
	}
	// Owner cancels while running.
	if err := js.Cancel(ctx, j2.ID, "t"); err != nil {
		t.Fatal(err)
	}
	if cancel, _ := js.AppendEvents(ctx, j2.ID, nil); !cancel {
		t.Fatal("worker not told to cancel")
	}
	js.Finish(ctx, j2.ID, jobs.FinishInput{Status: "cancelled"})
	e, _ = eps.GetByID(ctx, e.ID)
	if e.Stage != "review" {
		t.Fatalf("after cancel stage = %s", e.Stage)
	}

	// Codex blocked → needs attention with reason; retry re-queues.
	j3, _ := js.Enqueue(ctx, e, "revise", "", &pid, "t")
	js.Next(ctx, "w1", nil)
	js.Finish(ctx, j3.ID, jobs.FinishInput{Status: "needs_approval", Reason: "Butuh 2000 kredit ElevenLabs", CodexSession: "sess-3"})
	e, _ = eps.GetByID(ctx, e.ID)
	if !e.NeedsAttention || !strings.Contains(e.AttentionReason, "ElevenLabs") {
		t.Fatalf("attention = %v %q", e.NeedsAttention, e.AttentionReason)
	}
	// Owner approves: same session resumes with the answer, same revision.
	if _, err := js.Continue(ctx, j3.ID, "  ", "t"); err == nil {
		t.Fatal("empty answer accepted")
	}
	if _, err := js.Continue(ctx, j3.ID, "Disetujui, maks 2000 kredit.", "t"); err != nil {
		t.Fatal(err)
	}
	if _, err := js.Continue(ctx, j3.ID, "lagi", "t"); err == nil {
		t.Fatal("continued twice")
	}
	c, _ = js.Next(ctx, "w1", nil)
	if c.ResumeSession != "sess-3" || c.Revision != j3.Revision || !strings.Contains(c.Prompt, "maks 2000 kredit") || !strings.Contains(c.Prompt, "ElevenLabs") {
		t.Fatalf("continue claim: resume=%s rev=%s\n%s", c.ResumeSession, c.Revision, c.Prompt)
	}
	ap, err := os.ReadFile(filepath.Join(root, "Randomly Logical", "episodes", "EP001-kulkas", "handoff", "APPROVALS.md"))
	if err != nil || !strings.Contains(string(ap), "maks 2000 kredit") {
		t.Fatalf("APPROVALS.md: %v %s", err, ap)
	}
	os.MkdirAll(filepath.Join(filepath.Dir(dir), "r0002"), 0o755)
	os.WriteFile(filepath.Join(filepath.Dir(dir), "r0002", "p.mp4"), []byte("v"), 0o644)
	js.Finish(ctx, c.ID, jobs.FinishInput{Status: "ok", Summary: summary})

	// Final render.
	e, _ = eps.GetByID(ctx, e.ID)
	jf, err := js.Enqueue(ctx, e, "final", "", nil, "t")
	if err != nil {
		t.Fatal(err)
	}
	c, _ = js.Next(ctx, "w1", nil)
	if !strings.Contains(c.Prompt, "/final/") || !strings.Contains(c.Prompt, "r0002") {
		t.Fatalf("final prompt:\n%s", c.Prompt)
	}
	os.WriteFile(filepath.Join(root, "Randomly Logical", "episodes", "EP001-kulkas", "final", "EP001-master.mp4"), []byte("v"), 0o644)
	js.Finish(ctx, jf.ID, jobs.FinishInput{Status: "ok", Summary: summary})
	e, _ = eps.GetByID(ctx, e.ID)
	if e.Stage != "final" || e.NeedsAttention {
		t.Fatalf("after final: %s %v %q", e.Stage, e.NeedsAttention, e.AttentionReason)
	}
}

func TestAgentChoice(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	eps := &episode.Service{DB: d, ContentRoot: root}
	js := &jobs.Service{DB: d, Episodes: eps}
	rv := &review.Service{DB: d, Episodes: eps}
	both := []string{"codex", "claude"}
	e, err := eps.Create(ctx, episode.CreateInput{Title: "Kulkas", Slug: "kulkas"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range episode.RequiredHandoff {
		eps.WriteFile(ctx, e, "handoff", f, []byte("Buat video kulkas."), episode.TextExts, "t")
	}
	reload := func() { e, _ = eps.GetByID(ctx, e.ID) }
	preview := func(rev string) {
		dir := filepath.Join(root, "Randomly Logical", "episodes", "EP001-kulkas", "review", rev)
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "p.mp4"), []byte("v"), 0o644)
	}
	const ok = `{"status":"ok"}`

	reload()
	if _, err := js.Enqueue(ctx, e, "produce", "gemini", nil, "t"); err == nil {
		t.Fatal("unknown agent accepted")
	}
	j, err := js.Enqueue(ctx, e, "produce", "claude", nil, "t")
	if err != nil || j.Agent != "claude" {
		t.Fatalf("enqueue claude: %+v %v", j, err)
	}
	// A worker without the Claude CLI (or an old one) must not pick it up.
	if c, err := js.Next(ctx, "old", nil); c != nil || err != nil {
		t.Fatalf("codex-only worker claimed a claude job: %v %v", c, err)
	}
	c, err := js.Next(ctx, "w", both)
	if err != nil || c == nil || c.Agent != "claude" || !strings.Contains(c.Prompt, ".agents/skills") {
		t.Fatalf("claim: %+v %v", c, err)
	}

	// Approval continues with the same agent.
	js.Finish(ctx, j.ID, jobs.FinishInput{Status: "needs_approval", Reason: "Kredit?", CodexSession: "cl-1"})
	if reload(); !strings.HasPrefix(e.AttentionReason, "Claude butuh lo") {
		t.Fatalf("attention = %q", e.AttentionReason)
	}
	cj, err := js.Continue(ctx, j.ID, "Boleh", "t")
	if err != nil || cj.Agent != "claude" {
		t.Fatalf("continue: %+v %v", cj, err)
	}
	if c, _ = js.Next(ctx, "w", both); c.ResumeSession != "cl-1" {
		t.Fatalf("continue resume = %q", c.ResumeSession)
	}
	// Retry keeps the agent unless another is named.
	js.Finish(ctx, c.ID, jobs.FinishInput{Status: "failed", Reason: "limit"})
	r1, err := js.Retry(ctx, c.ID, "", "t")
	if err != nil || r1.Agent != "claude" {
		t.Fatalf("retry: %+v %v", r1, err)
	}
	js.Next(ctx, "w", both)
	js.Finish(ctx, r1.ID, jobs.FinishInput{Status: "failed", Reason: "limit"})
	r2, err := js.Retry(ctx, r1.ID, "codex", "t")
	if err != nil || r2.Agent != "codex" {
		t.Fatalf("retry with codex: %+v %v", r2, err)
	}
	js.Next(ctx, "w", both)
	preview("r0001")
	js.Finish(ctx, r2.ID, jobs.FinishInput{Status: "ok", Summary: ok, CodexSession: "cx-1"})

	// Another agent never gets a foreign session; it gets a handover note.
	revise := func(agent string) *jobs.Claim {
		t.Helper()
		reload()
		pid, err := rv.SubmitPrompt(ctx, e, "Perbaiki teks yang kepotong di detik 3.", "chatgpt")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := js.Enqueue(ctx, e, "revise", agent, &pid, "t"); err != nil {
			t.Fatal(err)
		}
		c, err := js.Next(ctx, "w", both)
		if err != nil || c == nil {
			t.Fatalf("next: %v %v", c, err)
		}
		return c
	}
	c = revise("claude")
	if c.ResumeSession != "" || !strings.Contains(c.Prompt, "another agent, Codex") {
		t.Fatalf("handover: resume=%q\n%s", c.ResumeSession, c.Prompt)
	}
	preview("r0002")
	js.Finish(ctx, c.ID, jobs.FinishInput{Status: "ok", Summary: ok, CodexSession: "cl-2"})
	// Codex's own r0001 session is stale after Claude's r0002: no resume.
	c = revise("codex")
	if c.ResumeSession != "" || !strings.Contains(c.Prompt, "another agent, Claude") {
		t.Fatalf("stale session resumed: %q", c.ResumeSession)
	}
	preview("r0003")
	js.Finish(ctx, c.ID, jobs.FinishInput{Status: "ok", Summary: ok, CodexSession: "cx-3"})
	if c = revise("codex"); c.ResumeSession != "cx-3" || strings.Contains(c.Prompt, "Handover") {
		t.Fatalf("same agent: resume=%q", c.ResumeSession)
	}
}
