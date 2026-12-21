// Package episode owns episodes: creation, handoff files, publish packages,
// the folder index and the activity log. Folders under the content root are
// the source of truth for files; the database holds state and paths.
package episode

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/falahlaz/shorts-studio/apps/server/internal/events"
)

// RequiredHandoff lists the files Codex needs before production can start.
var RequiredHandoff = []string{"CODEX_PROMPT.md", "script_locked.txt", "shot_directions.md", "acceptance_criteria.md"}

var Stages = []string{"handoff", "production", "review", "final_render", "final", "distribution", "published"}

var Platforms = []string{"youtube", "tiktok", "facebook"}

var ErrNotFound = errors.New("episode tidak ditemukan")

const DefaultChannel = "randomly-logical"

type Service struct {
	DB           *sql.DB
	ContentRoot  string
	Events       *events.Broker // optional; live updates for the web app
	legacyScanMu sync.Mutex
}

type Episode struct {
	ID              int64         `json:"id"`
	Channel         string        `json:"channel"`
	ChannelName     string        `json:"channel_name"`
	Code            string        `json:"code"`
	Slug            string        `json:"slug"`
	Title           string        `json:"title"`
	Language        string        `json:"language"`
	TopicKeys       []string      `json:"topic_keys"`
	Stage           string        `json:"stage"`
	NeedsAttention  bool          `json:"needs_attention"`
	AttentionReason string        `json:"attention_reason,omitempty"`
	Dir             string        `json:"dir"`
	Legacy          bool          `json:"legacy"`
	CreatedAt       string        `json:"created_at"`
	UpdatedAt       string        `json:"updated_at"`
	Thumbnail       string        `json:"thumbnail,omitempty"`    // rel path inside the episode dir
	PosterVideo     string        `json:"poster_video,omitempty"` // newest video, for a frame when there is no thumbnail
	MissingHandoff  []string      `json:"missing_handoff"`
	Publications    []Publication `json:"publications"`
}

type Publication struct {
	Platform    string `json:"platform"`
	Status      string `json:"status"`
	URL         string `json:"url,omitempty"`
	Assignee    string `json:"assignee,omitempty"`
	PublishedAt string `json:"published_at,omitempty"`
}

type File struct {
	RelPath  string `json:"path"`
	Area     string `json:"area"`
	Kind     string `json:"kind"`
	Size     int64  `json:"size"`
	MTime    string `json:"mtime"`
	Revision string `json:"revision,omitempty"`
}

type Revision struct {
	Label     string `json:"label"`
	Kind      string `json:"kind"`
	Dir       string `json:"dir"`
	FactCheck string `json:"fact_check"`
	Technical string `json:"technical"`
	Licensing string `json:"licensing"`
	CreatedAt string `json:"created_at"`
}

type PublishPackage struct {
	Platform    string `json:"platform"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Hashtags    string `json:"hashtags"`
	UpdatedAt   string `json:"updated_at"`
}

type Activity struct {
	ID        int64           `json:"id"`
	TS        string          `json:"ts"`
	Actor     string          `json:"actor"`
	EpisodeID *int64          `json:"episode_id,omitempty"`
	Code      string          `json:"code,omitempty"`
	Verb      string          `json:"verb"`
	Detail    json.RawMessage `json:"detail"`
}

type Detail struct {
	Episode
	Files     []File           `json:"files"`
	Revisions []Revision       `json:"revisions"`
	Publish   []PublishPackage `json:"publish"`
	Activity  []Activity       `json:"activity"`
	Media     []Media          `json:"media"` // one per revision, plus "" for loose legacy files
}

type CreateInput struct {
	Channel   string
	Code      string // optional; next free code when empty
	Title     string
	Slug      string
	Language  string
	TopicKeys []string
}

func now() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

type channel struct {
	ID        int64
	Slug      string
	Name      string
	Root      string
	Platforms []string
}

func (s *Service) channel(ctx context.Context, slug string) (channel, error) {
	if slug == "" {
		slug = DefaultChannel
	}
	var c channel
	var plat string
	err := s.DB.QueryRowContext(ctx, `SELECT id, slug, name, root_path, platforms FROM channels WHERE slug = ?`, slug).
		Scan(&c.ID, &c.Slug, &c.Name, &c.Root, &plat)
	if errors.Is(err, sql.ErrNoRows) {
		return c, fmt.Errorf("channel %q tidak ada", slug)
	}
	json.Unmarshal([]byte(plat), &c.Platforms)
	return c, err
}

// nextCode returns one more than the highest EPnnn known in the database or
// in any folder name under the channel root (legacy episodes included).
func (s *Service) nextCode(ctx context.Context, c channel) (string, error) {
	max := 0
	rows, err := s.DB.QueryContext(ctx, `SELECT code FROM episodes WHERE channel_id = ?`, c.ID)
	if err != nil {
		return "", err
	}
	for rows.Next() {
		var code string
		rows.Scan(&code)
		if m := legacyEPRe.FindStringSubmatch(code); m != nil {
			if n, _ := strconv.Atoi(m[1]); n > max {
				max = n
			}
		}
	}
	rows.Close()
	for _, n := range s.folderCodes(c) {
		if n > max {
			max = n
		}
	}
	return fmt.Sprintf("EP%03d", max+1), nil
}

// folderCodes lists EP numbers found in folder names up to three levels below
// the channel root (deliverables/EP019-x, shorts-studio/experiments/EP005-x, ...).
func (s *Service) folderCodes(c channel) []int {
	root := filepath.Join(s.ContentRoot, c.Root)
	var out []int
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || e.Name() == "node_modules" {
				continue
			}
			if m := legacyEPRe.FindStringSubmatch(e.Name()); m != nil {
				n, _ := strconv.Atoi(m[1])
				out = append(out, n)
				continue
			}
			if depth < 3 {
				walk(filepath.Join(dir, e.Name()), depth+1)
			}
		}
	}
	walk(root, 1)
	return out
}

// Create makes the episode folder and row, and the per-platform publication slots.
func (s *Service) Create(ctx context.Context, in CreateInput, actor string) (Episode, error) {
	c, err := s.channel(ctx, in.Channel)
	if err != nil {
		return Episode{}, err
	}
	in.Title = strings.TrimSpace(in.Title)
	in.Slug = strings.TrimSpace(in.Slug)
	if in.Title == "" {
		return Episode{}, errors.New("judul wajib diisi")
	}
	if !slugRe.MatchString(in.Slug) {
		return Episode{}, errors.New("slug harus huruf kecil, angka, dan minus (contoh: gue-buka-kulkas)")
	}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if code == "" {
		if code, err = s.nextCode(ctx, c); err != nil {
			return Episode{}, err
		}
	} else if !codeRe.MatchString(code) {
		return Episode{}, errors.New("kode harus format EPnnn, contoh EP020")
	} else {
		n, _ := strconv.Atoi(code[2:])
		for _, f := range s.folderCodes(c) {
			if f == n {
				return Episode{}, fmt.Errorf("%s sudah dipakai folder lain; kosongkan kode supaya dapat nomor berikutnya", code)
			}
		}
	}
	var exists int
	s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM episodes WHERE channel_id = ? AND (code = ? OR slug = ?)`, c.ID, code, in.Slug).Scan(&exists)
	if exists > 0 {
		return Episode{}, fmt.Errorf("kode %s atau slug %s sudah dipakai", code, in.Slug)
	}
	if in.TopicKeys == nil {
		in.TopicKeys = []string{}
	}
	rel := filepath.ToSlash(filepath.Join(c.Root, "episodes", code+"-"+in.Slug))
	abs := filepath.Join(s.ContentRoot, filepath.FromSlash(rel))
	for _, sub := range []string{"handoff", "review", "final", "publish"} {
		if err := os.MkdirAll(filepath.Join(abs, sub), 0o755); err != nil {
			return Episode{}, fmt.Errorf("buat folder: %w", err)
		}
	}
	topics, _ := json.Marshal(in.TopicKeys)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Episode{}, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO episodes (channel_id, code, slug, title, language, topic_keys, dir) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		c.ID, code, in.Slug, in.Title, in.Language, string(topics), rel)
	if err != nil {
		return Episode{}, err
	}
	id, _ := res.LastInsertId()
	for _, p := range c.Platforms {
		role := "publisher"
		if p == "youtube" {
			role = "owner"
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO publications (episode_id, platform, assignee_id)
			VALUES (?, ?, (SELECT id FROM users WHERE role = ? AND disabled = 0 ORDER BY id LIMIT 1))`, id, p, role); err != nil {
			return Episode{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Episode{}, err
	}
	s.writeMeta(ctx, id)
	s.Log(ctx, &id, actor, "episode.created", map[string]any{"code": code, "title": in.Title})
	return s.GetByID(ctx, id)
}

// writeMeta mirrors the episode identity into episode.json so the folder
// explains itself even without the database.
func (s *Service) writeMeta(ctx context.Context, id int64) {
	e, err := s.GetByID(ctx, id)
	if err != nil {
		return
	}
	b, _ := json.MarshalIndent(map[string]any{
		"code": e.Code, "slug": e.Slug, "title": e.Title, "language": e.Language, "channel": e.Channel,
		"topic_keys": e.TopicKeys, "created_at": e.CreatedAt,
	}, "", "  ")
	writeAtomic(filepath.Join(s.abs(e), "episode.json"), b)
}

func (s *Service) abs(e Episode) string {
	return filepath.Join(s.ContentRoot, filepath.FromSlash(e.Dir))
}

// Find resolves a channel + code to the episode.
func (s *Service) Find(ctx context.Context, channelSlug, code string) (Episode, error) {
	c, err := s.channel(ctx, channelSlug)
	if err != nil {
		return Episode{}, err
	}
	var id int64
	err = s.DB.QueryRowContext(ctx, `SELECT id FROM episodes WHERE channel_id = ? AND code = ?`, c.ID, strings.ToUpper(strings.TrimSpace(code))).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return Episode{}, fmt.Errorf("%w: %s", ErrNotFound, code)
	}
	if err != nil {
		return Episode{}, err
	}
	return s.GetByID(ctx, id)
}

const episodeCols = `e.id, c.slug, c.name, e.code, e.slug, e.title, COALESCE(e.language,''), e.topic_keys, e.stage,
	e.needs_attention, COALESCE(e.attention_reason,''), e.dir, e.legacy, e.created_at, e.updated_at`

func scanEpisode(sc interface{ Scan(...any) error }) (Episode, error) {
	var e Episode
	var topics string
	err := sc.Scan(&e.ID, &e.Channel, &e.ChannelName, &e.Code, &e.Slug, &e.Title, &e.Language, &topics, &e.Stage,
		&e.NeedsAttention, &e.AttentionReason, &e.Dir, &e.Legacy, &e.CreatedAt, &e.UpdatedAt)
	json.Unmarshal([]byte(topics), &e.TopicKeys)
	if e.TopicKeys == nil {
		e.TopicKeys = []string{}
	}
	return e, err
}

func (s *Service) GetByID(ctx context.Context, id int64) (Episode, error) {
	e, err := scanEpisode(s.DB.QueryRowContext(ctx, `SELECT `+episodeCols+` FROM episodes e JOIN channels c ON c.id = e.channel_id WHERE e.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return e, ErrNotFound
	}
	if err != nil {
		return e, err
	}
	return e, s.decorate(ctx, &e)
}

// decorate fills thumbnail, missing handoff files and publication status.
func (s *Service) decorate(ctx context.Context, e *Episode) error {
	have := map[string]bool{}
	rows, err := s.DB.QueryContext(ctx, `SELECT f.rel_path, f.kind, COALESCE(r.label,'') FROM files f
		LEFT JOIN revisions r ON r.id = f.revision_id WHERE f.episode_id = ?`, e.ID)
	if err != nil {
		return err
	}
	var best []File
	publishPrefix := publishDir(*e) + "/"
	for rows.Next() {
		var p, kind, label string
		rows.Scan(&p, &kind, &label)
		have[p] = true
		if kind == "video" && label != "" {
			best = append(best, File{RelPath: p, Kind: kind, Revision: label})
		}
		name, inPublish := strings.CutPrefix(p, publishPrefix)
		if e.Thumbnail == "" && kind == "image" && inPublish && strings.HasPrefix(name, "thumbnail.") && !strings.Contains(name, "/") {
			e.Thumbnail = p
		}
	}
	rows.Close()
	// Final beats any review; otherwise the highest rNNNN label.
	top := ""
	for _, f := range best {
		if f.Revision > top || strings.HasPrefix(f.Revision, "final") {
			top = f.Revision
			if strings.HasPrefix(top, "final") {
				break
			}
		}
	}
	if top != "" {
		e.PosterVideo = MediaFor(best, top).Video
	}
	e.MissingHandoff = []string{}
	for _, f := range RequiredHandoff {
		if e.Legacy {
			break // legacy episodes predate the handoff folder
		}
		if !have["handoff/"+f] {
			e.MissingHandoff = append(e.MissingHandoff, f)
		}
	}
	e.Publications = []Publication{}
	prow, err := s.DB.QueryContext(ctx, `SELECT p.platform, p.status, COALESCE(p.url,''), COALESCE(u.name,''), COALESCE(p.published_at,'')
		FROM publications p LEFT JOIN users u ON u.id = p.assignee_id WHERE p.episode_id = ? ORDER BY CASE p.platform WHEN 'youtube' THEN 0 WHEN 'tiktok' THEN 1 ELSE 2 END`, e.ID)
	if err != nil {
		return err
	}
	defer prow.Close()
	for prow.Next() {
		var p Publication
		prow.Scan(&p.Platform, &p.Status, &p.URL, &p.Assignee, &p.PublishedAt)
		e.Publications = append(e.Publications, p)
	}
	return nil
}

type ListFilter struct {
	Channel string
	Stage   string
}

func (s *Service) List(ctx context.Context, f ListFilter) ([]Episode, error) {
	q := `SELECT ` + episodeCols + ` FROM episodes e JOIN channels c ON c.id = e.channel_id WHERE 1=1`
	var args []any
	if f.Channel != "" {
		q += ` AND c.slug = ?`
		args = append(args, f.Channel)
	}
	if f.Stage != "" {
		q += ` AND e.stage = ?`
		args = append(args, f.Stage)
	}
	q += ` ORDER BY e.needs_attention DESC, e.code DESC`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	var out []Episode
	for rows.Next() {
		e, err := scanEpisode(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, e)
	}
	rows.Close()
	for i := range out {
		if err := s.decorate(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	if out == nil {
		out = []Episode{}
	}
	return out, nil
}

func (s *Service) Detail(ctx context.Context, id int64) (Detail, error) {
	e, err := s.GetByID(ctx, id)
	if err != nil {
		return Detail{}, err
	}
	d := Detail{Episode: e, Files: []File{}, Revisions: []Revision{}, Publish: []PublishPackage{}}
	rows, err := s.DB.QueryContext(ctx, `SELECT f.rel_path, f.area, f.kind, f.size, f.mtime, COALESCE(r.label,'')
		FROM files f LEFT JOIN revisions r ON r.id = f.revision_id WHERE f.episode_id = ? ORDER BY f.area, f.rel_path`, id)
	if err != nil {
		return d, err
	}
	for rows.Next() {
		var f File
		rows.Scan(&f.RelPath, &f.Area, &f.Kind, &f.Size, &f.MTime, &f.Revision)
		d.Files = append(d.Files, f)
	}
	rows.Close()
	rrows, err := s.DB.QueryContext(ctx, `SELECT label, kind, dir, fact_check, technical, licensing, created_at FROM revisions WHERE episode_id = ? ORDER BY label`, id)
	if err != nil {
		return d, err
	}
	for rrows.Next() {
		var r Revision
		rrows.Scan(&r.Label, &r.Kind, &r.Dir, &r.FactCheck, &r.Technical, &r.Licensing, &r.CreatedAt)
		d.Revisions = append(d.Revisions, r)
	}
	rrows.Close()
	d.Publish, err = publishPackages(ctx, s.DB, id)
	if err != nil {
		return d, err
	}
	d.Media = []Media{}
	for _, r := range d.Revisions {
		d.Media = append(d.Media, MediaFor(d.Files, r.Label))
	}
	if loose := MediaFor(d.Files, ""); loose.Video != "" || loose.ContactSheet != "" {
		d.Media = append(d.Media, loose)
	}
	d.Activity, err = s.Activity(ctx, &id, 30)
	return d, err
}

func publishPackages(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, id int64) ([]PublishPackage, error) {
	rows, err := q.QueryContext(ctx, `SELECT platform, title, description, hashtags, updated_at FROM publish_packages WHERE episode_id = ?
		ORDER BY CASE platform WHEN 'youtube' THEN 0 WHEN 'tiktok' THEN 1 ELSE 2 END`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	packages := []PublishPackage{}
	for rows.Next() {
		var p PublishPackage
		if err := rows.Scan(&p.Platform, &p.Title, &p.Description, &p.Hashtags, &p.UpdatedAt); err != nil {
			return nil, err
		}
		packages = append(packages, p)
	}
	return packages, rows.Err()
}

// WriteFile stores a file in area (handoff or publish) and re-indexes the episode.
func (s *Service) WriteFile(ctx context.Context, e Episode, area, name string, data []byte, exts map[string]bool, actor string) (string, error) {
	if area != "handoff" && area != "publish" {
		return "", errors.New("area harus handoff atau publish")
	}
	if err := ValidFileName(name, exts); err != nil {
		return "", err
	}
	if len(data) == 0 {
		return "", errors.New("file kosong")
	}
	rel := area + "/" + name
	if area == "publish" {
		rel = publishDir(e) + "/" + name
	}
	p, err := within(s.abs(e), rel)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	if err := writeAtomic(p, data); err != nil {
		return "", err
	}
	if err := s.Scan(ctx, e.ID); err != nil {
		return "", err
	}
	s.Log(ctx, &e.ID, actor, "file.saved", map[string]any{"path": rel, "bytes": len(data)})
	return rel, nil
}

// SavePublish upserts one platform's caption package and mirrors all
// packages to captions.json in the episode's publish directory.
func (s *Service) SavePublish(ctx context.Context, e Episode, p PublishPackage, actor string) error {
	ok := false
	for _, x := range Platforms {
		ok = ok || x == p.Platform
	}
	if !ok {
		return fmt.Errorf("platform harus salah satu dari %s", strings.Join(Platforms, ", "))
	}
	if len(p.Title) > 300 || len(p.Description) > 6000 || len(p.Hashtags) > 1000 {
		return errors.New("judul/deskripsi/hashtag terlalu panjang")
	}
	path, err := within(s.abs(e), publishDir(e)+"/captions.json")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO publish_packages (episode_id, platform, title, description, hashtags, updated_at)
		VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(episode_id, platform) DO UPDATE SET title = excluded.title,
		description = excluded.description, hashtags = excluded.hashtags, updated_at = excluded.updated_at`,
		e.ID, p.Platform, strings.TrimSpace(p.Title), strings.TrimSpace(p.Description), strings.TrimSpace(p.Hashtags), now()); err != nil {
		return err
	}
	packages, err := publishPackages(ctx, tx, e.ID)
	if err != nil {
		return err
	}
	b, _ := json.MarshalIndent(packages, "", "  ")
	if err := writeAtomic(path, b); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if err := s.Scan(ctx, e.ID); err != nil {
		return err
	}
	s.Log(ctx, &e.ID, actor, "publish.saved", map[string]any{"platform": p.Platform})
	return nil
}

// MarkHandoffReady records that the creative session is done. It returns the
// required files still missing; the episode is flagged when any are.
func (s *Service) MarkHandoffReady(ctx context.Context, e Episode, actor string) ([]string, error) {
	if err := s.Scan(ctx, e.ID); err != nil {
		return nil, err
	}
	e, err := s.GetByID(ctx, e.ID)
	if err != nil {
		return nil, err
	}
	reason := ""
	if len(e.MissingHandoff) > 0 {
		reason = "Handoff belum lengkap: " + strings.Join(e.MissingHandoff, ", ")
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE episodes SET needs_attention = 1, attention_reason = ?, updated_at = ? WHERE id = ?`,
		nullIfEmpty(reason, "Handoff siap: kirim ke produksi"), now(), e.ID); err != nil {
		return nil, err
	}
	s.Log(ctx, &e.ID, actor, "handoff.ready", map[string]any{"missing": e.MissingHandoff})
	return e.MissingHandoff, nil
}

func nullIfEmpty(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// Log appends to the activity feed; failures are ignored on purpose.
func (s *Service) Log(ctx context.Context, episodeID *int64, actor, verb string, detail map[string]any) {
	b, _ := json.Marshal(detail)
	s.DB.ExecContext(ctx, `INSERT INTO activity (actor, episode_id, verb, detail) VALUES (?, ?, ?, ?)`, actor, episodeID, verb, string(b))
	s.Events.Publish("activity", map[string]any{"episode_id": episodeID, "actor": actor, "verb": verb})
	if episodeID != nil {
		s.Events.Publish("episode.updated", map[string]any{"id": *episodeID})
	}
}

// Abs is the absolute folder of the episode inside the content root.
func (s *Service) Abs(e Episode) string { return s.abs(e) }

// SetAttention sets or clears the "needs you" flag.
func (s *Service) SetAttention(ctx context.Context, id int64, on bool, reason string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE episodes SET needs_attention = ?, attention_reason = ?, updated_at = ? WHERE id = ?`,
		on, reason, now(), id)
	s.Events.Publish("episode.updated", map[string]any{"id": id})
	return err
}

// SetStage moves the episode to stage (callers enforce the transition rules).
func (s *Service) SetStage(ctx context.Context, id int64, stage string) error {
	if _, ok := stageRank[stage]; !ok {
		return fmt.Errorf("stage %q tidak dikenal", stage)
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE episodes SET stage = ?, updated_at = ? WHERE id = ?`, stage, now(), id)
	s.Events.Publish("episode.updated", map[string]any{"id": id})
	return err
}

func (s *Service) Activity(ctx context.Context, episodeID *int64, limit int) ([]Activity, error) {
	q := `SELECT a.id, a.ts, a.actor, a.episode_id, COALESCE(e.code,''), a.verb, a.detail FROM activity a LEFT JOIN episodes e ON e.id = a.episode_id`
	args := []any{}
	if episodeID != nil {
		q += ` WHERE a.episode_id = ?`
		args = append(args, *episodeID)
	}
	q += ` ORDER BY a.id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Activity{}
	for rows.Next() {
		var a Activity
		var detail string
		rows.Scan(&a.ID, &a.TS, &a.Actor, &a.EpisodeID, &a.Code, &a.Verb, &detail)
		a.Detail = json.RawMessage(detail)
		out = append(out, a)
	}
	return out, nil
}

// Open returns the absolute path of a file inside the episode, for serving.
func (s *Service) Open(e Episode, rel string) (string, error) {
	p, err := within(s.abs(e), rel)
	if err != nil {
		return "", err
	}
	if e.Legacy {
		cleanRel, err := filepath.Rel(s.abs(e), p)
		if err != nil {
			return "", err
		}
		cleanRel = filepath.ToSlash(cleanRel)
		if strings.HasPrefix(cleanRel, "publish/") && !strings.HasPrefix(cleanRel, publishDir(e)+"/") {
			return "", ErrNotFound
		}
	}
	// Refuse symlinks that point outside the episode folder.
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", ErrNotFound
	}
	base, _ := filepath.EvalSymlinks(s.abs(e))
	if r, err := filepath.Rel(base, real); err != nil || strings.HasPrefix(r, "..") {
		return "", errors.New("path di luar folder episode")
	}
	return real, nil
}

func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	os.Chmod(tmp.Name(), 0o644)
	return os.Rename(tmp.Name(), path)
}
