package jobs_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/falahlaz/shorts-studio/apps/server/internal/db"
	"github.com/falahlaz/shorts-studio/apps/server/internal/episode"
	"github.com/falahlaz/shorts-studio/apps/server/internal/jobs"
)

func TestCleanupAfterFinal(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	eps := &episode.Service{DB: d, ContentRoot: root}
	js := &jobs.Service{DB: d, Episodes: eps}
	channel := filepath.Join(root, "Randomly Logical")
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(channel, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	exists := func(rel string) bool {
		_, err := os.Lstat(filepath.Join(channel, rel))
		return err == nil
	}
	e, err := eps.Create(ctx, episode.CreateInput{Title: "Kulkas", Slug: "kulkas"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range episode.RequiredHandoff {
		eps.WriteFile(ctx, e, "handoff", f, []byte("Buat video."), episode.TextExts, "t")
	}
	const ep = "episodes/EP001-kulkas/"
	const cache = "shorts-studio/experiments/001/node_modules/.cache/webpack/remotion/"
	master, other := strings.Repeat("m", 1<<20), strings.Repeat("x", 1<<20)
	gone := []string{
		ep + "experiment/.cache/webpack/r/0.pack", ep + "experiment/work/bundle/bundle.js",
		ep + "experiment/work/svg-frames/1.svg", ep + "experiment/work/puppeteer_dev_chrome_profile-x/f",
		ep + "experiment/work/foley.wav", ep + "experiment/__pycache__/a.pyc",
	}
	keep := []string{
		ep + "experiment/mix.py", ep + "experiment/work/narration.mp3", ep + "experiment/work/master.wav",
		ep + "audio/foley.wav",                                      // no narration beside it: may be a source
		ep + "assets/bundle/logo.svg",                               // a folder named bundle that is not a build
		ep + "review/r0001/svg-frames/1.svg",                        // deliverable folder
		"shorts-studio/experiments/001/node_modules/react/index.js", // shared by every episode
	}
	for _, f := range append(append([]string{}, gone...), keep...) {
		write(f, "x")
	}
	write(ep+"experiment/work/copy.mp4", master)
	write(ep+"experiment/work/other.mp4", other) // same size as the master, different content
	write(ep+"review/r0001/p.mp4", "v")
	write(cache+"old/0.pack", "x")
	write(cache+"new/0.pack", "x")
	old := time.Now().Add(-72 * time.Hour)
	for _, p := range []string{"old/0.pack", "old"} {
		os.Chtimes(filepath.Join(channel, cache, p), old, old)
	}
	if err := os.Symlink("../../../shorts-studio/experiments/001/node_modules", filepath.Join(channel, ep, "experiment/node_modules")); err != nil {
		t.Fatal(err)
	}
	if err := eps.Scan(ctx, e.ID); err != nil {
		t.Fatal(err)
	}

	// In review nothing is cleanable.
	if r, err := js.CleanupAll(ctx, false, "t"); err != nil || len(r.Episodes) != 0 {
		t.Fatalf("cleaned before final: %+v %v", r, err)
	}
	write(cache+"old/0.pack", "x")
	os.Chtimes(filepath.Join(channel, cache, "old/0.pack"), old, old)
	os.Chtimes(filepath.Join(channel, cache, "old"), old, old)

	e, _ = eps.GetByID(ctx, e.ID)
	j, err := js.Enqueue(ctx, e, "final", "", nil, "t")
	if err != nil {
		t.Fatal(err)
	}
	js.Next(ctx, "w", nil)
	if _, err := js.CleanupAll(ctx, false, "t"); err == nil {
		t.Fatal("cleaned while a job is running")
	}
	write(ep+"final/EP001-master.mp4", master)
	if err := js.Finish(ctx, j.ID, jobs.FinishInput{Status: "ok", Summary: `{"status":"ok"}`}); err != nil {
		t.Fatal(err)
	}
	for _, f := range append(gone, ep+"experiment/work/copy.mp4", cache+"old/0.pack") {
		if exists(f) {
			t.Errorf("still there: %s", f)
		}
	}
	for _, f := range append(keep, ep+"experiment/work/other.mp4", ep+"final/EP001-master.mp4", ep+"review/r0001/p.mp4",
		ep+"experiment/node_modules", ep+"handoff/CODEX_PROMPT.md", cache+"new/0.pack") {
		if !exists(f) {
			t.Errorf("deleted: %s", f)
		}
	}
	if r, err := js.CleanupAll(ctx, true, "t"); err != nil || r.Bytes != 0 {
		t.Fatalf("second pass: %+v %v", r, err)
	}
}
