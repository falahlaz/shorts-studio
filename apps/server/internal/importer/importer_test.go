package importer

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/falahlaz/shorts-studio/apps/server/internal/db"
	"github.com/falahlaz/shorts-studio/apps/server/internal/episode"
)

func TestImportGroupsVariants(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dl := filepath.Join(root, "Randomly Logical", "deliverables")
	for _, f := range []string{
		"EP016-gue-lupa/EP016-preview.mp4",
		"EP016-gue-lupa/EP016-contact-sheet.jpg",
		"EP016-gue-lupa-r0002/EP016-preview.mp4",
		"EP016-gue-lupa-r0003-final/EP016-master.mp4",
		"EP004-bike-pedal/a.mp4",
		"EP004-seat-belt/b.mp4",
		"EP018-kulkas/REVIEW.md",
	} {
		p := filepath.Join(dl, f)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
	}
	os.WriteFile(filepath.Join(dl, "EP008-report.zip"), []byte("z"), 0o644)
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	eps := &episode.Service{DB: d, ContentRoot: root}
	res, err := Run(ctx, d, eps)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Added) != 3 {
		t.Fatalf("added = %v", res.Added)
	}
	e, _ := eps.Find(ctx, "", "EP016")
	det, err := eps.Detail(ctx, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("files=%d", len(det.Files))
	if e.Stage != "published" || !e.Legacy || len(det.Revisions) != 3 {
		t.Fatalf("EP016 stage=%s revisions=%+v", e.Stage, det.Revisions)
	}
	if m := episode.MediaFor(det.Files, "final"); m.Video != "EP016-gue-lupa-r0003-final/EP016-master.mp4" {
		t.Fatalf("final media = %+v", m)
	}
	if m := episode.MediaFor(det.Files, "r0001"); m.Video != "EP016-gue-lupa/EP016-preview.mp4" || m.ContactSheet == "" {
		t.Fatalf("r0001 media = %+v", m)
	}
	e4, _ := eps.Find(ctx, "", "EP004")
	d4, _ := eps.Detail(ctx, e4.ID)
	if len(d4.Revisions) != 2 || len(d4.Files) != 2 {
		t.Fatalf("EP004 = %+v files=%d", d4.Revisions, len(d4.Files))
	}
	e18, _ := eps.Find(ctx, "", "EP018")
	if e18.Stage != "review" || e18.Title != "Kulkas" {
		t.Fatalf("EP018 = %s %q", e18.Stage, e18.Title)
	}
	if err := eps.SetLegacyStage(ctx, e18, "published", "t"); err != nil {
		t.Fatal(err)
	}
	if e18, _ = eps.GetByID(ctx, e18.ID); e18.Stage != "published" {
		t.Fatalf("legacy stage = %s", e18.Stage)
	}
	if err := eps.SetLegacyStage(ctx, e18, "final", "t"); err == nil {
		t.Fatal("bad legacy stage accepted")
	}
	if res, _ := Run(ctx, d, eps); len(res.Added) != 0 || len(res.Skipped) != 3 {
		t.Fatalf("second run = %+v", res)
	}
	// New episodes still number after legacy codes.
	n, err := eps.Create(ctx, episode.CreateInput{Title: "Baru", Slug: "baru"}, "t")
	if err != nil || n.Code != "EP019" {
		t.Fatalf("next = %s %v", n.Code, err)
	}
}
