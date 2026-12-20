// Package importer registers legacy episodes (EPnnn-slug folders made before
// Shorts Studio) as read-only "legacy" rows pointing at their folders.
package importer

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/falahlaz/shorts-studio/apps/server/internal/episode"
)

var folderRe = regexp.MustCompile(`^(EP\d{3})-(.+)$`)

type Result struct {
	Added   []string `json:"added"`
	Skipped []string `json:"skipped"`
}

// Run walks <root>/deliverables for every channel and registers one legacy
// episode per EP code (variant folders such as -r0002 or -final become its
// revisions). Codes already in the database are skipped; files stay put.
func Run(ctx context.Context, db *sql.DB, eps *episode.Service) (Result, error) {
	res := Result{Added: []string{}, Skipped: []string{}}
	rows, err := db.QueryContext(ctx, `SELECT id, root_path FROM channels`)
	if err != nil {
		return res, err
	}
	type ch struct {
		id   int64
		root string
	}
	var chans []ch
	for rows.Next() {
		var c ch
		rows.Scan(&c.id, &c.root)
		chans = append(chans, c)
	}
	rows.Close()
	for _, c := range chans {
		base := filepath.ToSlash(filepath.Join(c.root, "deliverables"))
		entries, err := os.ReadDir(filepath.Join(eps.ContentRoot, base))
		if err != nil {
			continue
		}
		groups := map[string][]string{}
		var codes []string
		for _, en := range entries {
			m := folderRe.FindStringSubmatch(en.Name())
			if !en.IsDir() || m == nil {
				continue
			}
			if groups[m[1]] == nil {
				codes = append(codes, m[1])
			}
			groups[m[1]] = append(groups[m[1]], en.Name())
		}
		sort.Strings(codes)
		for _, code := range codes {
			var n int
			db.QueryRowContext(ctx, `SELECT COUNT(*) FROM episodes WHERE channel_id = ? AND code = ?`, c.id, code).Scan(&n)
			if n > 0 {
				res.Skipped = append(res.Skipped, code)
				continue
			}
			folders := groups[code]
			labels := episode.LegacyLabels(folders)
			main := ""
			stage := "review"
			// The main folder is the first-cut one holding a video; ties go to
			// the shortest name (EP008 also has a report-only folder).
			score := func(f string) int {
				if hasVideo(filepath.Join(eps.ContentRoot, base, f)) {
					return 1
				}
				return 0
			}
			for _, f := range folders {
				if strings.HasPrefix(labels[f], "r0001") && (main == "" || score(f) > score(main) || (score(f) == score(main) && len(f) < len(main))) {
					main = f
				}
				if strings.HasPrefix(labels[f], "final") {
					stage = "published"
				}
			}
			if main == "" {
				sort.Strings(folders)
				main = folders[0]
			}
			slug := strings.ToLower(strings.TrimPrefix(main, code+"-"))
			title := titleFrom(filepath.Join(eps.ContentRoot, base, main), slug)
			r, err := db.ExecContext(ctx, `INSERT INTO episodes (channel_id, code, slug, title, stage, dir, legacy) VALUES (?, ?, ?, ?, ?, ?, 1)`,
				c.id, code, slug, title, stage, base)
			if err != nil {
				return res, fmt.Errorf("%s: %w", code, err)
			}
			id, _ := r.LastInsertId()
			if err := eps.Scan(ctx, id); err != nil {
				return res, err
			}
			eps.Log(ctx, &id, "system", "episode.imported", map[string]any{"folders": folders})
			res.Added = append(res.Added, code)
		}
	}
	return res, nil
}

// titleFrom reads a title from manifest.json, falling back to the slug.
func titleFrom(dir, slug string) string {
	if b, err := os.ReadFile(filepath.Join(dir, "manifest.json")); err == nil {
		var m struct {
			Title string `json:"title"`
		}
		if json.Unmarshal(b, &m) == nil && m.Title != "" {
			return m.Title
		}
	}
	t := strings.ReplaceAll(slug, "-", " ")
	if t != "" {
		t = strings.ToUpper(t[:1]) + t[1:]
	}
	return t
}

func hasVideo(dir string) bool {
	found := false
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.EqualFold(filepath.Ext(p), ".mp4") {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}
