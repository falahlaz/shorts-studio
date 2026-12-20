// Package review holds the owner's timestamped notes on a preview and the
// revision prompts ChatGPT (or the owner) writes from them.
package review

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/falahlaz/shorts-studio/apps/server/internal/episode"
)

type Service struct {
	DB       *sql.DB
	Episodes *episode.Service
}

type Note struct {
	ID         int64  `json:"id"`
	Revision   string `json:"revision"`
	TimecodeMS *int64 `json:"timecode_ms"`
	Body       string `json:"body"`
	Author     string `json:"author"`
	Resolved   bool   `json:"resolved"`
	CreatedAt  string `json:"created_at"`
}

type Prompt struct {
	ID           int64  `json:"id"`
	BaseRevision string `json:"base_revision,omitempty"`
	Body         string `json:"body"`
	Source       string `json:"source"`
	Status       string `json:"status"`
	CreatedAt    string `json:"created_at"`
}

func (s *Service) revisionID(ctx context.Context, episodeID int64, label string) (int64, string, error) {
	if label == "" {
		s.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(label),'') FROM revisions WHERE episode_id = ? AND kind = 'review'`, episodeID).Scan(&label)
		if label == "" {
			return 0, "", errors.New("belum ada preview untuk episode ini")
		}
	}
	var id int64
	err := s.DB.QueryRowContext(ctx, `SELECT id FROM revisions WHERE episode_id = ? AND label = ?`, episodeID, label).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", fmt.Errorf("revisi %s tidak ada", label)
	}
	return id, label, err
}

func (s *Service) AddNote(ctx context.Context, e episode.Episode, label string, tc *int64, body string, userID int64, actor string) (Note, error) {
	body = strings.TrimSpace(body)
	if body == "" || len(body) > 4000 {
		return Note{}, errors.New("catatan kosong atau terlalu panjang")
	}
	if tc != nil && *tc < 0 {
		return Note{}, errors.New("timecode tidak valid")
	}
	rid, label, err := s.revisionID(ctx, e.ID, label)
	if err != nil {
		return Note{}, err
	}
	var author any
	if userID > 0 {
		author = userID
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO review_notes (episode_id, revision_id, timecode_ms, body, author_id) VALUES (?, ?, ?, ?, ?)`,
		e.ID, rid, tc, body, author)
	if err != nil {
		return Note{}, err
	}
	id, _ := res.LastInsertId()
	s.Episodes.Log(ctx, &e.ID, actor, "note.added", map[string]any{"revision": label})
	notes, err := s.Notes(ctx, e.ID, label)
	for _, n := range notes {
		if n.ID == id {
			return n, err
		}
	}
	return Note{}, err
}

func (s *Service) Notes(ctx context.Context, episodeID int64, label string) ([]Note, error) {
	q := `SELECT n.id, r.label, n.timecode_ms, n.body, COALESCE(u.name,''), n.resolved, n.created_at FROM review_notes n
		JOIN revisions r ON r.id = n.revision_id LEFT JOIN users u ON u.id = n.author_id WHERE n.episode_id = ?`
	args := []any{episodeID}
	if label != "" {
		q += ` AND r.label = ?`
		args = append(args, label)
	}
	q += ` ORDER BY r.label, COALESCE(n.timecode_ms, 1e12), n.id`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Note{}
	for rows.Next() {
		var n Note
		rows.Scan(&n.ID, &n.Revision, &n.TimecodeMS, &n.Body, &n.Author, &n.Resolved, &n.CreatedAt)
		out = append(out, n)
	}
	return out, nil
}

func (s *Service) UpdateNote(ctx context.Context, episodeID, id int64, body *string, resolved *bool) error {
	if body != nil {
		b := strings.TrimSpace(*body)
		if b == "" || len(b) > 4000 {
			return errors.New("catatan kosong atau terlalu panjang")
		}
		if _, err := s.DB.ExecContext(ctx, `UPDATE review_notes SET body = ? WHERE id = ? AND episode_id = ?`, b, id, episodeID); err != nil {
			return err
		}
	}
	if resolved != nil {
		if _, err := s.DB.ExecContext(ctx, `UPDATE review_notes SET resolved = ? WHERE id = ? AND episode_id = ?`, *resolved, id, episodeID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) DeleteNote(ctx context.Context, episodeID, id int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM review_notes WHERE id = ? AND episode_id = ?`, id, episodeID)
	return err
}

// SubmitPrompt stores a revision prompt against the latest preview.
func (s *Service) SubmitPrompt(ctx context.Context, e episode.Episode, body, source string) (int64, error) {
	body = strings.TrimSpace(body)
	if len(body) < 20 {
		return 0, errors.New("prompt revisi terlalu pendek")
	}
	if len(body) > 64<<10 {
		return 0, errors.New("prompt revisi lebih dari 64 KB")
	}
	if source != "chatgpt" {
		source = "manual"
	}
	var base any
	if rid, _, err := s.revisionID(ctx, e.ID, ""); err == nil {
		base = rid
	}
	// Older drafts are superseded by the new one.
	s.DB.ExecContext(ctx, `UPDATE revision_prompts SET status = 'discarded' WHERE episode_id = ? AND status = 'draft'`, e.ID)
	res, err := s.DB.ExecContext(ctx, `INSERT INTO revision_prompts (episode_id, base_revision_id, body, source) VALUES (?, ?, ?, ?)`, e.ID, base, body, source)
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	actor := source
	if source == "manual" {
		actor = "owner"
	}
	s.Episodes.SetAttention(ctx, e.ID, true, "Prompt revisi baru siap dijalankan")
	s.Episodes.Log(ctx, &e.ID, actor, "prompt.submitted", map[string]any{"prompt_id": id})
	return id, nil
}

func (s *Service) Prompts(ctx context.Context, episodeID int64) ([]Prompt, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT p.id, COALESCE(r.label,''), p.body, p.source, p.status, p.created_at FROM revision_prompts p
		LEFT JOIN revisions r ON r.id = p.base_revision_id WHERE p.episode_id = ? ORDER BY p.id DESC LIMIT 20`, episodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Prompt{}
	for rows.Next() {
		var p Prompt
		rows.Scan(&p.ID, &p.BaseRevision, &p.Body, &p.Source, &p.Status, &p.CreatedAt)
		out = append(out, p)
	}
	return out, nil
}

func (s *Service) UpdatePrompt(ctx context.Context, episodeID, id int64, body *string, discard bool) error {
	var st string
	if err := s.DB.QueryRowContext(ctx, `SELECT status FROM revision_prompts WHERE id = ? AND episode_id = ?`, id, episodeID).Scan(&st); err != nil {
		return errors.New("prompt tidak ditemukan")
	}
	if st != "draft" {
		return errors.New("hanya draft yang bisa diubah")
	}
	if discard {
		_, err := s.DB.ExecContext(ctx, `UPDATE revision_prompts SET status = 'discarded' WHERE id = ?`, id)
		return err
	}
	if body != nil {
		b := strings.TrimSpace(*body)
		if len(b) < 20 {
			return errors.New("prompt revisi terlalu pendek")
		}
		_, err := s.DB.ExecContext(ctx, `UPDATE revision_prompts SET body = ? WHERE id = ?`, b, id)
		return err
	}
	return nil
}

// Package is what get_review hands to ChatGPT.
type Package struct {
	Code         string            `json:"code"`
	Title        string            `json:"title"`
	Revision     string            `json:"revision"`
	Stage        string            `json:"stage"`
	PreviewURL   string            `json:"preview_url,omitempty"`
	ContactSheet string            `json:"contact_sheet_url,omitempty"`
	Notes        []Note            `json:"notes"`
	Reports      map[string]string `json:"reports"`
	Checks       map[string]string `json:"checks"`
	PastPrompts  []Prompt          `json:"past_prompts"`
	ReviewPage   string            `json:"review_page"`
}

func (s *Service) Package(ctx context.Context, e episode.Episode, label, publicURL string) (Package, error) {
	_, label, err := s.revisionID(ctx, e.ID, label)
	if err != nil {
		return Package{}, err
	}
	d, err := s.Episodes.Detail(ctx, e.ID)
	if err != nil {
		return Package{}, err
	}
	p := Package{Code: e.Code, Title: e.Title, Revision: label, Stage: e.Stage, Reports: map[string]string{}, Checks: map[string]string{},
		ReviewPage: fmt.Sprintf("%s/e/%s/%s/review", publicURL, e.Channel, e.Code)}
	m := episode.MediaFor(d.Files, label)
	// Signed media links would leak via chat history; links point at the
	// authenticated app, so ChatGPT relies on the notes and reports text.
	if m.Video != "" {
		p.PreviewURL = fmt.Sprintf("%s/api/episodes/%d/file?path=%s", publicURL, e.ID, url.QueryEscape(m.Video))
	}
	if m.ContactSheet != "" {
		p.ContactSheet = fmt.Sprintf("%s/api/episodes/%d/file?path=%s", publicURL, e.ID, url.QueryEscape(m.ContactSheet))
	}
	for _, r := range m.Reports {
		if b, err := os.ReadFile(filepath.Join(s.Episodes.Abs(e), filepath.FromSlash(r))); err == nil {
			t := string(b)
			if len(t) > 12000 {
				t = t[:12000] + "\n…(truncated)"
			}
			p.Reports[filepath.Base(r)] = t
		}
	}
	for _, r := range d.Revisions {
		if r.Label == label {
			p.Checks = map[string]string{"fact_check": r.FactCheck, "technical": r.Technical, "licensing": r.Licensing}
		}
	}
	if p.Notes, err = s.Notes(ctx, e.ID, label); err != nil {
		return p, err
	}
	all, err := s.Prompts(ctx, e.ID)
	for i, pr := range all {
		if i >= 3 {
			break
		}
		p.PastPrompts = append(p.PastPrompts, pr)
	}
	if p.PastPrompts == nil {
		p.PastPrompts = []Prompt{}
	}
	return p, err
}

// Markdown renders notes as a paste-ready brief (fallback when MCP is down).
func (s *Service) Markdown(ctx context.Context, e episode.Episode, label, publicURL string) (string, error) {
	p, err := s.Package(ctx, e, label, publicURL)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Review %s %s — %s\n\n", p.Code, p.Revision, p.Title)
	fmt.Fprintf(&b, "Checks: fact %s · technical %s · licensing %s\n\n## Catatan\n\n", p.Checks["fact_check"], p.Checks["technical"], p.Checks["licensing"])
	for _, n := range p.Notes {
		if n.Resolved {
			continue
		}
		tc := "umum"
		if n.TimecodeMS != nil {
			ms := *n.TimecodeMS
			tc = fmt.Sprintf("%02d:%02d.%d", ms/60000, (ms/1000)%60, (ms%1000)/100)
		}
		fmt.Fprintf(&b, "- [%s] %s\n", tc, n.Body)
	}
	b.WriteString("\nTolong tulis prompt revisi Codex yang presisi berdasarkan catatan di atas.\n")
	return b.String(), nil
}
