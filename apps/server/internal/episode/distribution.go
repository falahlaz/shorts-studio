package episode

import (
	"context"
	"errors"
	"net/url"
	"strings"
)

// MarkFinalApproved moves an episode with a final master to distribution.
func (s *Service) ApproveFinal(ctx context.Context, e Episode, actor string) error {
	if e.Stage != "final" {
		return errors.New("episode belum di tahap final")
	}
	if err := s.SetStage(ctx, e.ID, "distribution"); err != nil {
		return err
	}
	s.SetAttention(ctx, e.ID, false, "")
	s.Log(ctx, &e.ID, actor, "final.approved", map[string]any{})
	return nil
}

// SetPublication records a platform as published (with its URL) or skipped,
// or resets it to pending. The episode becomes published when every
// platform is done.
func (s *Service) SetPublication(ctx context.Context, e Episode, platform, status, link string, userID int64, actor string) error {
	if e.Stage != "distribution" && e.Stage != "published" {
		return errors.New("episode belum siap didistribusikan")
	}
	if status != "published" && status != "skipped" && status != "pending" {
		return errors.New("status harus published, skipped, atau pending")
	}
	link = strings.TrimSpace(link)
	if link != "" {
		u, err := url.Parse(link)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return errors.New("URL postingan tidak valid")
		}
	}
	var pubAt, pubBy any
	if status == "published" {
		pubAt = now()
		if userID > 0 {
			pubBy = userID
		}
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE publications SET status = ?, url = NULLIF(?, ''), published_at = ?, published_by = ? WHERE episode_id = ? AND platform = ?`,
		status, link, pubAt, pubBy, e.ID, platform)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("platform tidak terdaftar untuk episode ini")
	}
	var pending int
	s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM publications WHERE episode_id = ? AND status = 'pending'`, e.ID).Scan(&pending)
	if pending == 0 && e.Stage == "distribution" {
		s.SetStage(ctx, e.ID, "published")
	} else if pending > 0 && e.Stage == "published" {
		s.SetStage(ctx, e.ID, "distribution")
	}
	s.Log(ctx, &e.ID, actor, "publication."+status, map[string]any{"platform": platform, "url": link})
	return nil
}

// InPublishQueue reports whether an episode has entered platform distribution.
func (e Episode) InPublishQueue() bool {
	return (e.Stage == "distribution" || e.Stage == "published") && (!e.Legacy || len(e.Publications) > 0)
}

// PublisherQueue lists episodes in distribution and completed episodes with
// platform tracking.
func (s *Service) PublisherQueue(ctx context.Context) ([]Episode, error) {
	all, err := s.List(ctx, ListFilter{})
	if err != nil {
		return nil, err
	}
	out := []Episode{}
	for _, e := range all {
		if e.InPublishQueue() {
			out = append(out, e)
		}
	}
	return out, nil
}

// SetLegacyStage marks an imported episode as still in review or published.
// Once platform tracking starts, publication records drive the stage.
func (s *Service) SetLegacyStage(ctx context.Context, e Episode, stage, actor string) error {
	if !e.Legacy {
		return errors.New("hanya untuk episode lama")
	}
	if len(e.Publications) > 0 {
		return errors.New("ubah status tayang lewat platform distribusi")
	}
	if stage != "review" && stage != "published" {
		return errors.New("status harus review atau published")
	}
	if err := s.SetStage(ctx, e.ID, stage); err != nil {
		return err
	}
	s.Log(ctx, &e.ID, actor, "stage.changed", map[string]any{"from": e.Stage, "to": stage})
	return nil
}
