package episode

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var revisionDirRe = regexp.MustCompile(`^r\d{4}$`)

var stageRank = map[string]int{}

func init() {
	for i, s := range Stages {
		stageRank[s] = i
	}
}

type scanned struct {
	rel, area, kind, revision string
	size                      int64
	mtime                     string
}

// Scan re-indexes the files of one episode folder and advances the stage when
// Codex output appears (review/rNNNN → review, final/*.mp4 → final). Stages
// never move backwards here.
func (s *Service) Scan(ctx context.Context, id int64) error {
	e, err := s.GetByID(ctx, id)
	if err != nil {
		return err
	}
	root := s.abs(e)
	// Legacy episodes share deliverables/ and have one revision per historical
	// folder. Their new distribution files live under publish/<code>/.
	var legacy map[string]string
	if e.Legacy {
		// Keep overlapping legacy uploads from committing stale file lists.
		s.legacyScanMu.Lock()
		defer s.legacyScanMu.Unlock()
		entries, _ := os.ReadDir(root)
		var names []string
		for _, en := range entries {
			if en.IsDir() && strings.HasPrefix(en.Name(), e.Code+"-") {
				names = append(names, en.Name())
			}
		}
		legacy = LegacyLabels(names)
	}
	publish := publishDir(e)
	var files []scanned
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable entries are skipped, not fatal
		}
		name := d.Name()
		if p != root && (strings.HasPrefix(name, ".") || name == "node_modules") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		top, _, nested := strings.Cut(rel, "/")
		inPublish := strings.HasPrefix(rel, publish+"/")
		if d.IsDir() {
			if legacy != nil && p != root {
				if top == "publish" && nested && rel != publish && !inPublish {
					return filepath.SkipDir
				}
				if top != "publish" && legacy[top] == "" {
					return filepath.SkipDir
				}
			}
			if strings.Count(rel, "/") >= 4 {
				return filepath.SkipDir
			}
			return nil
		}
		if legacy != nil && !nested {
			return nil // loose files in deliverables/ belong to no episode
		}
		if legacy != nil && top == "publish" && !inPublish {
			return nil
		}
		if rel == "episode.json" || !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		parts := strings.Split(rel, "/")
		f := scanned{rel: rel, kind: kindOf(name), size: info.Size(), mtime: info.ModTime().UTC().Format(time.RFC3339), area: "other"}
		switch {
		case inPublish:
			f.area = "publish"
		case legacy != nil:
			f.revision = legacy[parts[0]]
			f.area = "review"
			if strings.HasPrefix(f.revision, "final") {
				f.area = "final"
			}
		case parts[0] == "handoff":
			f.area = parts[0]
		case parts[0] == "review":
			f.area = "review"
			if len(parts) > 2 && revisionDirRe.MatchString(parts[1]) {
				f.revision = parts[1]
			}
		case parts[0] == "final":
			f.area = "final"
			f.revision = "final"
		}
		files = append(files, f)
		return nil
	})
	if err != nil {
		return err
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	revIDs := map[string]int64{}
	for _, f := range files {
		if f.revision == "" || revIDs[f.revision] != 0 {
			continue
		}
		kind, dir := "review", "review/"+f.revision
		if f.revision == "final" {
			kind, dir = "final", "final"
		}
		if legacy != nil {
			for folder, l := range legacy {
				if l == f.revision {
					dir = folder
				}
			}
			if strings.HasPrefix(f.revision, "final") {
				kind = "final"
			}
		}
		var rid int64
		if err := tx.QueryRowContext(ctx, `INSERT INTO revisions (episode_id, label, kind, dir) VALUES (?, ?, ?, ?)
			ON CONFLICT(episode_id, label) DO UPDATE SET dir = excluded.dir RETURNING id`, id, f.revision, kind, dir).Scan(&rid); err != nil {
			return err
		}
		revIDs[f.revision] = rid
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM files WHERE episode_id = ?`, id); err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO files (episode_id, revision_id, area, rel_path, kind, size, mtime) VALUES (?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	hasReview, hasFinalVideo := false, false
	for _, f := range files {
		var rid any
		if f.revision != "" {
			rid = revIDs[f.revision]
			if f.revision != "final" && f.kind == "video" {
				hasReview = true
			}
			if f.revision == "final" && f.kind == "video" {
				hasFinalVideo = true
			}
		}
		if _, err := stmt.ExecContext(ctx, id, rid, f.area, f.rel, f.kind, f.size, f.mtime); err != nil {
			return err
		}
	}
	target := e.Stage
	if e.Legacy {
		hasReview, hasFinalVideo = false, false // the importer sets legacy stages
	}
	if hasReview && stageRank[target] < stageRank["review"] {
		target = "review"
	}
	if hasFinalVideo && stageRank[target] < stageRank["final"] {
		target = "final"
	}
	if target != e.Stage {
		if _, err := tx.ExecContext(ctx, `UPDATE episodes SET stage = ?, updated_at = ? WHERE id = ?`, target, now(), id); err != nil {
			return err
		}
	} else if _, err := tx.ExecContext(ctx, `UPDATE episodes SET updated_at = ? WHERE id = ?`, now(), id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if target != e.Stage {
		s.Log(ctx, &id, "system", "stage.changed", map[string]any{"from": e.Stage, "to": target})
	}
	return nil
}

// ScanAll re-indexes every non-legacy episode.
func (s *Service) ScanAll(ctx context.Context) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM episodes WHERE legacy = 0`)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if err := s.Scan(ctx, id); err != nil {
			return err
		}
	}
	return nil
}
