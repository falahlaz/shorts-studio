package episode_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/falahlaz/shorts-studio/apps/server/internal/db"
	"github.com/falahlaz/shorts-studio/apps/server/internal/episode"
	"github.com/falahlaz/shorts-studio/apps/server/internal/importer"
)

func setup(t *testing.T) (*episode.Service, string) {
	t.Helper()
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "Randomly Logical", "deliverables", "EP019-lama"), 0o755)
	os.MkdirAll(filepath.Join(root, "Randomly Logical", "shorts-studio", "experiments", "EP007-x"), 0o755)
	d, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return &episode.Service{DB: d, ContentRoot: root}, root
}

func TestCreateAllocatesAfterLegacyFolders(t *testing.T) {
	s, root := setup(t)
	ctx := context.Background()
	e, err := s.Create(ctx, episode.CreateInput{Title: "Kulkas", Slug: "kulkas"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	if e.Code != "EP020" {
		t.Fatalf("code = %s, want EP020", e.Code)
	}
	for _, sub := range []string{"handoff", "review", "final", "publish"} {
		if _, err := os.Stat(filepath.Join(root, "Randomly Logical", "episodes", "EP020-kulkas", sub)); err != nil {
			t.Fatal(err)
		}
	}
	if len(e.Publications) != 3 {
		t.Fatalf("publications = %d", len(e.Publications))
	}
	e2, _ := s.Create(ctx, episode.CreateInput{Title: "B", Slug: "b"}, "test")
	if e2.Code != "EP021" {
		t.Fatalf("second code = %s", e2.Code)
	}
	if _, err := s.Create(ctx, episode.CreateInput{Title: "C", Slug: "c", Code: "EP019"}, "test"); err == nil {
		t.Fatal("explicit code used by a legacy folder was accepted")
	}
	if _, err := s.Create(ctx, episode.CreateInput{Title: "D", Slug: "kulkas"}, "test"); err == nil {
		t.Fatal("duplicate slug accepted")
	}
	if _, err := s.Create(ctx, episode.CreateInput{Title: "E", Slug: "../x"}, "test"); err == nil {
		t.Fatal("bad slug accepted")
	}
}

func TestFilesScanAndStages(t *testing.T) {
	s, root := setup(t)
	ctx := context.Background()
	e, _ := s.Create(ctx, episode.CreateInput{Title: "Kulkas", Slug: "kulkas"}, "test")
	for _, bad := range []string{"../x.md", "a/b.md", ".h.md", "x.exe", ""} {
		if _, err := s.WriteFile(ctx, e, "handoff", bad, []byte("x"), episode.TextExts, "t"); err == nil {
			t.Errorf("WriteFile(%q) accepted", bad)
		}
	}
	if _, err := s.WriteFile(ctx, e, "review", "x.md", []byte("x"), episode.TextExts, "t"); err == nil {
		t.Error("write into review/ accepted")
	}
	missing, _ := s.MarkHandoffReady(ctx, e, "t")
	if len(missing) != 4 {
		t.Fatalf("missing = %v", missing)
	}
	for _, f := range episode.RequiredHandoff {
		if _, err := s.WriteFile(ctx, e, "handoff", f, []byte("isi"), episode.TextExts, "t"); err != nil {
			t.Fatal(err)
		}
	}
	if missing, _ = s.MarkHandoffReady(ctx, e, "t"); len(missing) != 0 {
		t.Fatalf("missing after writes = %v", missing)
	}
	dir := filepath.Join(root, "Randomly Logical", "episodes", "EP020-kulkas")
	os.MkdirAll(filepath.Join(dir, "review", "r0001"), 0o755)
	os.WriteFile(filepath.Join(dir, "review", "r0001", "EP020-preview.mp4"), []byte("v"), 0o644)
	os.WriteFile(filepath.Join(dir, "review", "r0001", "EP020-contact-sheet.jpg"), []byte("j"), 0o644)
	os.WriteFile(filepath.Join(dir, "review", "r0001", "REVIEW.md"), []byte("r"), 0o644)
	if err := s.Scan(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
	d, _ := s.Detail(ctx, e.ID)
	if d.Stage != "review" || len(d.Revisions) != 1 || d.Revisions[0].Label != "r0001" {
		t.Fatalf("stage=%s revisions=%+v", d.Stage, d.Revisions)
	}
	m := d.Media[0]
	if m.Video != "review/r0001/EP020-preview.mp4" || m.ContactSheet == "" || len(m.Reports) != 1 {
		t.Fatalf("media = %+v", m)
	}
	os.WriteFile(filepath.Join(dir, "final", "EP020-master.mp4"), []byte("v"), 0o644)
	s.Scan(ctx, e.ID)
	if e, _ = s.GetByID(ctx, e.ID); e.Stage != "final" {
		t.Fatalf("stage after final = %s", e.Stage)
	}
	// Stages never move back on scan.
	os.Remove(filepath.Join(dir, "final", "EP020-master.mp4"))
	s.Scan(ctx, e.ID)
	if e, _ = s.GetByID(ctx, e.ID); e.Stage != "final" {
		t.Fatalf("stage moved back to %s", e.Stage)
	}
	if _, err := s.Open(e, "../../../etc/passwd"); err == nil {
		t.Fatal("Open escaped the episode folder")
	}
}

func TestUploadLinkOneUse(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	e, _ := s.Create(ctx, episode.CreateInput{Title: "K", Slug: "k"}, "t")
	if _, err := s.CreateUploadLink(ctx, e, "../x.png", 0); err == nil {
		t.Fatal("bad name accepted")
	}
	tok, err := s.CreateUploadLink(ctx, e, "thumbnail.png", 1e10)
	if err != nil {
		t.Fatal(err)
	}
	if _, name, err := s.ConsumeUploadLink(ctx, tok); err != nil || name != "thumbnail.png" {
		t.Fatalf("consume: %v %s", err, name)
	}
	if _, _, err := s.ConsumeUploadLink(ctx, tok); err == nil {
		t.Fatal("link reused")
	}
	if episode.AreaFor("thumbnail.png") != "publish" || episode.AreaFor("storyboard.png") != "handoff" {
		t.Fatal("AreaFor")
	}
}

func TestSaveLegacyPublishRollsBackOnWriteFailure(t *testing.T) {
	s, root := setup(t)
	ctx := context.Background()
	if _, err := importer.Run(ctx, s.DB, s); err != nil {
		t.Fatal(err)
	}
	e, err := s.Find(ctx, episode.DefaultChannel, "EP019")
	if err != nil {
		t.Fatal(err)
	}
	p := episode.PublishPackage{Platform: "youtube", Description: "caption"}
	mirror := filepath.Join(root, e.Dir, "publish", e.Code, "captions.json")
	if err := os.MkdirAll(mirror, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := s.SavePublish(ctx, e, p, "test"); err == nil {
		t.Fatal("save succeeded with a directory in place of captions.json")
	}
	d, err := s.Detail(ctx, e.ID)
	if err != nil || len(d.Publish) != 0 {
		t.Fatalf("failed save left publish packages %+v, detail error: %v", d.Publish, err)
	}
	if err := os.Remove(mirror); err != nil {
		t.Fatal(err)
	}
	if err := s.SavePublish(ctx, e, p, "test"); err != nil {
		t.Fatalf("retry: %v", err)
	}
}

func TestDistribution(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	e, _ := s.Create(ctx, episode.CreateInput{Title: "K", Slug: "k"}, "t")
	if err := s.SetPublication(ctx, e, "tiktok", "published", "https://tiktok.com/@x/1", 1, "t"); err == nil {
		t.Fatal("publish before distribution accepted")
	}
	s.SetStage(ctx, e.ID, "final")
	e, _ = s.GetByID(ctx, e.ID)
	if err := s.ApproveFinal(ctx, e, "t"); err != nil {
		t.Fatal(err)
	}
	e, _ = s.GetByID(ctx, e.ID)
	if err := s.SetPublication(ctx, e, "tiktok", "published", "javascript:alert(1)", 1, "t"); err == nil {
		t.Fatal("bad url accepted")
	}
	for _, p := range []string{"youtube", "tiktok"} {
		if err := s.SetPublication(ctx, e, p, "published", "https://example.com/"+p, 0, "t"); err != nil {
			t.Fatal(err)
		}
	}
	s.SetPublication(ctx, e, "facebook", "skipped", "", 0, "t")
	if e, _ = s.GetByID(ctx, e.ID); e.Stage != "published" {
		t.Fatalf("stage = %s", e.Stage)
	}
}
