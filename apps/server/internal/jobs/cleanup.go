package jobs

import (
	"context"
	"errors"
	"log/slog"

	"github.com/falahlaz/shorts-studio/apps/server/internal/episode"
)

// CleanupReport says how much space leftovers take, or took once removed.
type CleanupReport struct {
	Bytes    int64            `json:"bytes"`
	Shared   int64            `json:"shared_bytes"` // bundler cache shared by all episodes
	Episodes []CleanupEpisode `json:"episodes"`
}

type CleanupEpisode struct {
	ID    int64  `json:"id"`
	Code  string `json:"code"`
	Bytes int64  `json:"bytes"`
}

// cleanupFinal runs after a successful final render. It never fails the job.
func (s *Service) cleanupFinal(ctx context.Context, e episode.Episode) {
	if !s.cleaning.TryLock() {
		return // a manual cleanup is running and covers this episode or the next will
	}
	defer s.cleaning.Unlock()
	ctx = context.WithoutCancel(ctx) // finish even if the worker hangs up
	n, err := s.Episodes.Cleanup(ctx, e, false)
	if err != nil {
		slog.Warn("cleanup", "episode", e.Code, "err", err)
	}
	shared, err := s.Episodes.CleanupShared(ctx, false)
	if err != nil {
		slog.Warn("cleanup shared cache", "err", err)
	}
	s.cleaned(ctx, e.ID, n+shared, "system")
}

func (s *Service) cleaned(ctx context.Context, episodeID, bytes int64, actor string) {
	if bytes == 0 {
		return
	}
	if err := s.Episodes.Scan(ctx, episodeID); err != nil {
		slog.Warn("scan after cleanup", "err", err)
	}
	s.Episodes.Log(ctx, &episodeID, actor, "episode.cleaned", map[string]any{"bytes": bytes})
}

// CleanupAll measures (dry) or removes the leftovers of every episode past its
// final render, plus the shared cache.
func (s *Service) CleanupAll(ctx context.Context, dry bool, actor string) (CleanupReport, error) {
	r := CleanupReport{Episodes: []CleanupEpisode{}}
	if !dry {
		if !s.cleaning.TryLock() {
			return r, errors.New("pembersihan lain masih jalan")
		}
		defer s.cleaning.Unlock()
		// Next claims nothing while cleaning is locked, so this stays true.
		var running int
		if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE status = 'running'`).Scan(&running); err != nil {
			return r, err
		}
		if running > 0 {
			return r, errors.New("masih ada job yang jalan; bersihkan setelah selesai")
		}
		ctx = context.WithoutCancel(ctx)
	}
	eps, err := s.Episodes.List(ctx, episode.ListFilter{})
	if err != nil {
		return r, err
	}
	var failed error
	for _, e := range eps {
		n, err := s.Episodes.Cleanup(ctx, e, dry)
		if err != nil {
			failed = errors.Join(failed, err)
		}
		if n == 0 {
			continue
		}
		r.Bytes += n
		r.Episodes = append(r.Episodes, CleanupEpisode{ID: e.ID, Code: e.Code, Bytes: n})
		if !dry {
			s.cleaned(ctx, e.ID, n, actor)
		}
	}
	r.Shared, err = s.Episodes.CleanupShared(ctx, dry)
	r.Bytes += r.Shared
	return r, errors.Join(failed, err)
}
