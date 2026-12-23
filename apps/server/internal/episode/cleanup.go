package episode

import (
	"context"
	"crypto/sha256"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Cleanup removes what a finished render leaves behind and nothing else: it
// works from a list of things known to be rebuildable, so an unknown file is
// always kept. Source code, narration, reports and everything in the
// deliverable folders below stay.

// deliverables are the folders cleanup never touches.
var deliverables = map[string]bool{"handoff": true, "review": true, "final": true, "publish": true, "revisions": true}

// Audio that mix.py builds from the narration next to it. master.wav stays: it
// is the only lossless copy of the approved mix.
var derivedAudio = map[string]bool{"foley.wav": true, "natural-mix.wav": true, "mix-premaster.wav": true, "voice-delivery.wav": true}

const (
	minDuplicate   = 1 << 20        // smaller copies are not worth hashing
	sharedCacheAge = 48 * time.Hour // newer shared cache may still serve an episode in review
)

type leftover struct {
	path string
	size int64
}

// Cleanable reports whether the episode is past its final render.
func (e Episode) Cleanable() bool {
	if e.Legacy {
		return e.Stage == "published"
	}
	return stageRank[e.Stage] >= stageRank["final"]
}

// Cleanup deletes the episode's leftovers and returns the bytes freed. With
// dry set it only measures.
func (s *Service) Cleanup(ctx context.Context, e Episode, dry bool) (int64, error) {
	if !e.Cleanable() {
		return 0, nil
	}
	root := s.abs(e)
	if e.Legacy {
		// deliverables/ is shared: only this episode's folders, only caches.
		entries, err := os.ReadDir(root)
		if err != nil {
			return 0, err
		}
		var found []leftover
		for _, en := range entries {
			if en.IsDir() && strings.HasPrefix(en.Name(), e.Code+"-") {
				found = append(found, leftovers(filepath.Join(root, en.Name()), nil, true)...)
			}
		}
		return remove(ctx, found, dry)
	}
	if !hasVideo(filepath.Join(root, "final")) {
		return 0, nil // never clean an episode whose master is missing
	}
	return remove(ctx, leftovers(root, deliverables, false), dry)
}

// CleanupShared removes old Remotion bundler caches from the channels' shared
// projects (<workdir>/experiments/*). Every render adds about 250 MB there.
func (s *Service) CleanupShared(ctx context.Context, dry bool) (int64, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT workdir FROM channels WHERE COALESCE(workdir,'') <> ''`)
	if err != nil {
		return 0, err
	}
	var dirs []string
	for rows.Next() {
		var d string
		rows.Scan(&d)
		dirs = append(dirs, d)
	}
	rows.Close()
	var found []leftover
	cut := time.Now().Add(-sharedCacheAge)
	for _, d := range dirs {
		base := filepath.Join(s.ContentRoot, filepath.FromSlash(d), "experiments")
		projects, _ := os.ReadDir(base)
		for _, p := range projects {
			for _, c := range []string{".cache", "node_modules/.cache"} {
				// webpack/<config>/<hash>: judge each build on its own age.
				if real, err := filepath.EvalSymlinks(filepath.Join(base, p.Name(), c)); err != nil || real != filepath.Join(base, p.Name(), c) {
					continue // missing, or a link to a project visited on its own
				}
				builds, _ := filepath.Glob(filepath.Join(base, p.Name(), c, "webpack", "*", "*"))
				for _, b := range builds {
					if size, newest := measure(b); newest.Before(cut) {
						found = append(found, leftover{b, size})
					}
				}
			}
		}
	}
	return remove(ctx, found, dry)
}

// leftovers lists what can go under root. skip names top-level folders to
// leave alone; cachesOnly limits the list to bundler caches. Symlinks are
// never followed and node_modules is never entered: episodes share it.
func leftovers(root string, skip map[string]bool, cachesOnly bool) []leftover {
	var out []leftover
	var big []leftover
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if name == "node_modules" || (skip[name] && filepath.Dir(p) == root) {
				return filepath.SkipDir
			}
			if isCache(p) || (!cachesOnly && isScratch(p)) {
				size, _ := measure(p)
				out = append(out, leftover{p, size})
				return filepath.SkipDir
			}
			return nil
		}
		if cachesOnly || !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		switch {
		case derivedAudio[name] && hasNarration(filepath.Dir(p)):
			out = append(out, leftover{p, info.Size()})
		case info.Size() >= minDuplicate:
			big = append(big, leftover{p, info.Size()})
		}
		return nil
	})
	if len(big) > 0 {
		out = append(out, duplicates(root, big)...)
	}
	return out
}

func isCache(p string) bool {
	return filepath.Base(p) == "webpack" && filepath.Base(filepath.Dir(p)) == ".cache"
}

// isScratch matches render working folders: raster frames, browser profiles,
// Python bytecode and the compiled Remotion bundle.
func isScratch(p string) bool {
	name := filepath.Base(p)
	switch name {
	case "svg-frames", "native-frames", "__pycache__":
		return true
	case "bundle":
		_, err := os.Stat(filepath.Join(p, "bundle.js"))
		return err == nil
	}
	return strings.HasPrefix(name, "puppeteer_dev_chrome_profile-") || strings.HasPrefix(name, "playwright_chromiumdev_profile-")
}

func hasNarration(dir string) bool {
	for _, n := range []string{"narration.mp3", "narration.wav", "narration.m4a"} {
		if st, err := os.Stat(filepath.Join(dir, n)); err == nil && st.Size() > 0 {
			return true
		}
	}
	return false
}

func hasVideo(dir string) bool {
	entries, _ := os.ReadDir(dir)
	for _, en := range entries {
		if info, err := en.Info(); err == nil && info.Mode().IsRegular() && info.Size() > 0 && kindOf(en.Name()) == "video" {
			return true
		}
	}
	return false
}

// duplicates returns the files whose exact content is also in a deliverable
// folder, such as the working copy of the master or its ZIP.
func duplicates(root string, files []leftover) []leftover {
	kept := map[int64][]string{}
	for dir := range deliverables {
		filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return nil
			}
			if info, err := d.Info(); err == nil && info.Size() >= minDuplicate {
				kept[info.Size()] = append(kept[info.Size()], p)
			}
			return nil
		})
	}
	sums := map[string]string{}
	sum := func(p string) string {
		if v, ok := sums[p]; ok {
			return v
		}
		sums[p] = fileSum(p)
		return sums[p]
	}
	var out []leftover
	for _, f := range files {
		for _, k := range kept[f.size] {
			if a := sum(f.path); a != "" && a == sum(k) {
				out = append(out, f)
				break
			}
		}
	}
	return out
}

// fileSum is empty when the file cannot be read in full.
func fileSum(p string) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return string(h.Sum(nil))
}

func measure(dir string) (size int64, newest time.Time) {
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if info, err := d.Info(); err == nil {
			if info.Mode().IsRegular() {
				size += info.Size()
			}
			if info.ModTime().After(newest) {
				newest = info.ModTime()
			}
		}
		return nil
	})
	return size, newest
}

func remove(ctx context.Context, found []leftover, dry bool) (int64, error) {
	var freed int64
	var first error
	for _, l := range found {
		if err := ctx.Err(); err != nil {
			return freed, err
		}
		if !dry {
			if err := os.RemoveAll(l.path); err != nil {
				if first == nil {
					first = err
				}
				continue
			}
		}
		freed += l.size
	}
	return freed, first
}
