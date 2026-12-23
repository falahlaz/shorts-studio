// Package jobs queues agent runs (Codex or Claude) and tracks them while the host worker
// executes them. One job runs at a time across the whole studio.
package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/falahlaz/shorts-studio/apps/server/internal/episode"
	"github.com/falahlaz/shorts-studio/apps/server/internal/events"
)

type Service struct {
	DB       *sql.DB
	Episodes *episode.Service
	Events   *events.Broker

	cleaning sync.Mutex // held while files are deleted; no job starts meanwhile
}

type Job struct {
	ID              int64  `json:"id"`
	EpisodeID       int64  `json:"episode_id"`
	Code            string `json:"code"`
	Title           string `json:"title"`
	Kind            string `json:"kind"`
	Agent           string `json:"agent"` // codex or claude
	PromptID        *int64 `json:"prompt_id,omitempty"`
	Status          string `json:"status"`
	AttentionReason string `json:"attention_reason,omitempty"`
	Revision        string `json:"revision,omitempty"`
	CancelRequested bool   `json:"cancel_requested"`
	CreatedAt       string `json:"created_at"`
	StartedAt       string `json:"started_at,omitempty"`
	FinishedAt      string `json:"finished_at,omitempty"`
	HeartbeatAt     string `json:"heartbeat_at,omitempty"`
	ExitCode        *int   `json:"exit_code,omitempty"`
	Summary         string `json:"summary,omitempty"`
	RequestedBy     string `json:"requested_by,omitempty"`
	LastLine        string `json:"last_line,omitempty"`
}

type Event struct {
	Seq     int64           `json:"seq"`
	TS      string          `json:"ts"`
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

// Claim is what the worker needs to run a job. Paths are relative to the
// content root so the host worker can resolve them against ~/Contents.
type Claim struct {
	Job
	EpisodeDir     string `json:"episode_dir"`
	Workdir        string `json:"workdir"`
	Prompt         string `json:"prompt"`
	ResumeSession  string `json:"resume_session,omitempty"`
	OutputSchema   string `json:"output_schema"`
	TimeoutMinutes int    `json:"timeout_minutes"`
}

var (
	ErrBusy     = errors.New("episode ini sudah punya job yang antre atau jalan")
	ErrBadStage = errors.New("tahap episode tidak cocok untuk aksi ini")
)

// Agents that can run a job. DefaultAgent is used when the caller names none.
const (
	AgentCodex   = "codex"
	AgentClaude  = "claude"
	DefaultAgent = AgentCodex
)

var agentNames = map[string]string{AgentCodex: "Codex", AgentClaude: "Claude"}

func now() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

const jobCols = `j.id, j.episode_id, e.code, e.title, j.kind, j.agent, j.prompt_id, j.status, COALESCE(j.attention_reason,''),
	COALESCE(j.revision_label,''), j.cancel_requested, j.created_at, COALESCE(j.started_at,''), COALESCE(j.finished_at,''),
	COALESCE(j.heartbeat_at,''), j.exit_code, COALESCE(j.summary,''), COALESCE(j.requested_by,''),
	COALESCE((SELECT payload FROM job_events WHERE job_id = j.id AND type IN ('log','progress') ORDER BY seq DESC LIMIT 1), '')`

func scanJob(sc interface{ Scan(...any) error }) (Job, error) {
	var j Job
	var last string
	err := sc.Scan(&j.ID, &j.EpisodeID, &j.Code, &j.Title, &j.Kind, &j.Agent, &j.PromptID, &j.Status, &j.AttentionReason, &j.Revision,
		&j.CancelRequested, &j.CreatedAt, &j.StartedAt, &j.FinishedAt, &j.HeartbeatAt, &j.ExitCode, &j.Summary, &j.RequestedBy, &last)
	j.LastLine = lineText(last)
	return j, err
}

// lineText extracts a readable line from a stored event payload.
func lineText(payload string) string {
	if payload == "" {
		return ""
	}
	var v struct {
		Text string `json:"text"`
	}
	if json.Unmarshal([]byte(payload), &v) == nil && v.Text != "" {
		return v.Text
	}
	return ""
}

func (s *Service) Get(ctx context.Context, id int64) (Job, error) {
	j, err := scanJob(s.DB.QueryRowContext(ctx, `SELECT `+jobCols+` FROM jobs j JOIN episodes e ON e.id = j.episode_id WHERE j.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return j, fmt.Errorf("job %d tidak ada", id)
	}
	return j, err
}

// List returns recent jobs, optionally for one episode.
func (s *Service) List(ctx context.Context, episodeID int64, limit int) ([]Job, error) {
	q := `SELECT ` + jobCols + ` FROM jobs j JOIN episodes e ON e.id = j.episode_id`
	args := []any{}
	if episodeID > 0 {
		q += ` WHERE j.episode_id = ?`
		args = append(args, episodeID)
	}
	q += ` ORDER BY j.id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, nil
}

func (s *Service) EventsAfter(ctx context.Context, id, afterSeq int64, limit int) ([]Event, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT seq, ts, type, payload FROM job_events WHERE job_id = ? AND seq > ? ORDER BY seq LIMIT ?`, id, afterSeq, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var e Event
		var p string
		rows.Scan(&e.Seq, &e.TS, &e.Type, &p)
		e.Payload = json.RawMessage(p)
		out = append(out, e)
	}
	return out, nil
}

// Enqueue starts produce, revise or final for an episode after checking its
// stage. agent is codex or claude; empty means DefaultAgent.
func (s *Service) Enqueue(ctx context.Context, e episode.Episode, kind, agent string, promptID *int64, actor string) (Job, error) {
	if agent == "" {
		agent = DefaultAgent
	}
	if agentNames[agent] == "" {
		return Job{}, fmt.Errorf("agent %q tidak dikenal", agent)
	}
	var active int
	s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE episode_id = ? AND status IN ('queued','running')`, e.ID).Scan(&active)
	if active > 0 {
		return Job{}, ErrBusy
	}
	d, err := s.Episodes.Detail(ctx, e.ID)
	if err != nil {
		return Job{}, err
	}
	var next string
	switch kind {
	case "produce":
		if e.Stage != "handoff" && !(e.Stage == "production" && e.NeedsAttention) {
			return Job{}, fmt.Errorf("%w: produksi hanya dari tahap handoff (sekarang %s)", ErrBadStage, e.Stage)
		}
		if len(e.MissingHandoff) > 0 {
			return Job{}, fmt.Errorf("handoff belum lengkap: %s", strings.Join(e.MissingHandoff, ", "))
		}
		next, promptID = nextReview(d.Revisions), nil
	case "revise":
		if e.Stage != "review" && !(e.Stage == "production" && e.NeedsAttention) {
			return Job{}, fmt.Errorf("%w: revisi hanya dari tahap review (sekarang %s)", ErrBadStage, e.Stage)
		}
		if promptID == nil {
			return Job{}, errors.New("revisi butuh prompt")
		}
		var st string
		if err := s.DB.QueryRowContext(ctx, `SELECT status FROM revision_prompts WHERE id = ? AND episode_id = ?`, *promptID, e.ID).Scan(&st); err != nil {
			return Job{}, errors.New("prompt revisi tidak ditemukan")
		}
		if st == "discarded" {
			return Job{}, errors.New("prompt ini sudah dibuang")
		}
		next = nextReview(d.Revisions)
	case "final":
		if e.Stage != "review" && !(e.Stage == "final_render" && e.NeedsAttention) {
			return Job{}, fmt.Errorf("%w: render final hanya dari tahap review (sekarang %s)", ErrBadStage, e.Stage)
		}
		if episode.LatestReview(d.Revisions) == "" {
			return Job{}, errors.New("belum ada preview yang di-review")
		}
		next, promptID = "final", nil
	default:
		return Job{}, fmt.Errorf("jenis job %q tidak dikenal", kind)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO jobs (episode_id, kind, agent, prompt_id, revision_label, requested_by) VALUES (?, ?, ?, ?, ?, ?)`,
		e.ID, kind, agent, promptID, next, actor)
	if err != nil {
		return Job{}, err
	}
	id, _ := res.LastInsertId()
	stage := map[string]string{"produce": "production", "revise": "production", "final": "final_render"}[kind]
	if _, err := tx.ExecContext(ctx, `UPDATE episodes SET stage = ?, needs_attention = 0, attention_reason = NULL, updated_at = ? WHERE id = ?`, stage, now(), e.ID); err != nil {
		return Job{}, err
	}
	if promptID != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE revision_prompts SET status = 'queued' WHERE id = ?`, *promptID); err != nil {
			return Job{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Job{}, err
	}
	s.Episodes.Log(ctx, &e.ID, actor, "job.queued", map[string]any{"job_id": id, "kind": kind, "agent": agent, "revision": next})
	j, err := s.Get(ctx, id)
	s.Events.Publish("job.updated", j)
	return j, err
}

func nextReview(revs []episode.Revision) string {
	n := 0
	for _, r := range revs {
		if r.Kind == "review" && len(r.Label) == 5 {
			var x int
			fmt.Sscanf(r.Label[1:], "%d", &x)
			if x > n {
				n = x
			}
		}
	}
	return fmt.Sprintf("r%04d", n+1)
}

// Next claims the oldest queued job the worker can run when nothing else is
// running. A worker that names no agents predates Claude and only runs Codex.
func (s *Service) Next(ctx context.Context, workerID string, agents []string) (*Claim, error) {
	if len(agents) == 0 {
		agents = []string{AgentCodex}
	}
	can, _ := json.Marshal(agents)
	if !s.cleaning.TryLock() {
		return nil, nil
	}
	defer s.cleaning.Unlock()
	var running int
	s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE status = 'running'`).Scan(&running)
	if running > 0 {
		return nil, nil
	}
	var id int64
	err := s.DB.QueryRowContext(ctx, `UPDATE jobs SET status = 'running', worker_id = ?, started_at = ?, heartbeat_at = ?
		WHERE id = (SELECT id FROM jobs WHERE status = 'queued'
			AND agent IN (SELECT value FROM json_each(?)) ORDER BY id LIMIT 1) AND status = 'queued' RETURNING id`,
		workerID, now(), now(), string(can)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	j, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	c, err := s.buildClaim(ctx, j)
	if err != nil {
		s.Finish(ctx, id, FinishInput{Status: "failed", Reason: "gagal menyiapkan job: " + err.Error()})
		return nil, err
	}
	s.Events.Publish("job.updated", j)
	s.Episodes.Log(ctx, &j.EpisodeID, j.Agent, "job.started", map[string]any{"job_id": id, "kind": j.Kind})
	return c, nil
}

func (s *Service) buildClaim(ctx context.Context, j Job) (*Claim, error) {
	e, err := s.Episodes.GetByID(ctx, j.EpisodeID)
	if err != nil {
		return nil, err
	}
	var workdir sql.NullString
	var root string
	if err := s.DB.QueryRowContext(ctx, `SELECT c.root_path, c.workdir FROM channels c JOIN episodes e ON e.channel_id = c.id WHERE e.id = ?`, e.ID).Scan(&root, &workdir); err != nil {
		return nil, err
	}
	wd := root
	if workdir.Valid && workdir.String != "" {
		wd = workdir.String
	}
	// Relative to the agent's working directory, so it is the same path on the
	// host (~/Contents) and in the container (/content).
	relToWork, err := filepath.Rel(filepath.FromSlash(wd), filepath.FromSlash(e.Dir))
	if err != nil {
		return nil, err
	}
	relToWork = filepath.ToSlash(relToWork)
	c := &Claim{Job: j, EpisodeDir: e.Dir, Workdir: wd, OutputSchema: OutputSchema, TimeoutMinutes: 90}
	var body, handover string
	var contOf sql.NullInt64
	var answer string
	s.DB.QueryRowContext(ctx, `SELECT continue_of, COALESCE(answer,'') FROM jobs WHERE id = ?`, j.ID).Scan(&contOf, &answer)
	if contOf.Valid {
		var asked string
		if err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(attention_reason,''), COALESCE(codex_session,'') FROM jobs WHERE id = ?`,
			contOf.Int64).Scan(&asked, &c.ResumeSession); err != nil {
			return nil, err
		}
		body = fmt.Sprintf("The owner answered what you asked at the end of job %d.\n\nYou asked:\n%s\n\nOwner's answer:\n%s\n\n"+
			"The answer is also recorded in %s/handoff/APPROVALS.md and counts as written authorization for what it approves. "+
			"Continue the same task from where you stopped, within what the owner approved. Do not redo work that is already done.",
			contOf.Int64, asked, answer, relToWork)
		c.Prompt = body + "\n\n" + contractFooter(e, relToWork, j)
		return c, nil
	}
	switch j.Kind {
	case "produce":
		b, err := os.ReadFile(filepath.Join(s.Episodes.Abs(e), "handoff", "CODEX_PROMPT.md"))
		if err != nil {
			return nil, fmt.Errorf("baca CODEX_PROMPT.md: %w", err)
		}
		body = string(b)
	case "revise":
		if j.PromptID == nil {
			return nil, errors.New("job revisi tanpa prompt")
		}
		if err := s.DB.QueryRowContext(ctx, `SELECT body FROM revision_prompts WHERE id = ?`, *j.PromptID).Scan(&body); err != nil {
			return nil, err
		}
		handover = s.resumeOrHandover(ctx, c, `AND kind IN ('produce','revise')`)
		os.MkdirAll(filepath.Join(s.Episodes.Abs(e), "revisions"), 0o755)
		os.WriteFile(filepath.Join(s.Episodes.Abs(e), "revisions", j.Revision+".prompt.md"), []byte(body), 0o644)
	case "final":
		body = fmt.Sprintf("Render the final master for %s from the approved preview %s at full quality (1080x1920). "+
			"Keep the edit, narration, captions and timing exactly as approved; only raise the export quality.", e.Code, s.latestReview(ctx, e.ID))
		handover = s.resumeOrHandover(ctx, c, "")
	}
	c.Prompt = strings.TrimSpace(body) + "\n\n" + handover + contractFooter(e, relToWork, j)
	return c, nil
}

// resumeOrHandover resumes the session of the episode's last successful run
// when the same agent made it. Otherwise the run starts a new session, and the
// returned note tells the agent to pick the work up from the files. filter
// narrows which jobs count.
func (s *Service) resumeOrHandover(ctx context.Context, c *Claim, filter string) string {
	var agent, session, revision string
	s.DB.QueryRowContext(ctx, `SELECT agent, codex_session, COALESCE(revision_label,'') FROM jobs WHERE episode_id = ? AND status = 'succeeded'
		AND codex_session IS NOT NULL `+filter+` ORDER BY id DESC LIMIT 1`, c.EpisodeID).Scan(&agent, &session, &revision)
	if agent == c.Agent {
		c.ResumeSession = session
	}
	if agent == "" || agent == c.Agent {
		return ""
	}
	return fmt.Sprintf("Handover: the last run (%s) was made by another agent, %s, and you do not have its session. "+
		"Before changing anything, read the handoff files, the reports of the latest preview, and the project source it was rendered from, "+
		"then build on that source instead of starting over.\n\n", revision, agentNames[agent])
}

func (s *Service) latestReview(ctx context.Context, episodeID int64) string {
	var l string
	s.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(label),'') FROM revisions WHERE episode_id = ? AND kind = 'review'`, episodeID).Scan(&l)
	return l
}

// AppendEvents stores worker output and returns whether cancel was requested.
func (s *Service) AppendEvents(ctx context.Context, id int64, evs []Event) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var status string
	var cancel bool
	var episodeID int64
	if err := tx.QueryRowContext(ctx, `SELECT status, cancel_requested, episode_id FROM jobs WHERE id = ?`, id).Scan(&status, &cancel, &episodeID); err != nil {
		return false, err
	}
	if status != "running" {
		return true, nil // tell the worker to stop: the job is no longer running
	}
	var seq int64
	tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq),0) FROM job_events WHERE job_id = ?`, id).Scan(&seq)
	for i := range evs {
		seq++
		evs[i].Seq = seq
		if evs[i].Type != "log" && evs[i].Type != "progress" && evs[i].Type != "status" {
			evs[i].Type = "log"
		}
		if len(evs[i].Payload) == 0 || !json.Valid(evs[i].Payload) {
			evs[i].Payload = json.RawMessage(`{}`)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO job_events (job_id, seq, type, payload) VALUES (?, ?, ?, ?)`, id, seq, evs[i].Type, string(evs[i].Payload)); err != nil {
			return false, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE jobs SET heartbeat_at = ? WHERE id = ?`, now(), id); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	for _, ev := range evs {
		s.Events.Publish("job.event", map[string]any{"job_id": id, "episode_id": episodeID, "seq": ev.Seq, "type": ev.Type, "payload": ev.Payload})
	}
	return cancel, nil
}

type FinishInput struct {
	Status       string `json:"status"` // ok, needs_approval, blocked, failed, cancelled
	Reason       string `json:"reason"`
	Summary      string `json:"summary"` // raw final message (JSON per OutputSchema)
	ExitCode     *int   `json:"exit_code"`
	CodexSession string `json:"codex_session"` // session of the agent that ran, Codex or Claude
}

// Finish records the outcome, re-indexes the episode and sets what the owner
// has to do next.
func (s *Service) Finish(ctx context.Context, id int64, in FinishInput) error {
	j, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if j.Status != "running" && j.Status != "queued" {
		return nil // already finished (e.g. reaped)
	}
	status := map[string]string{"ok": "succeeded", "needs_approval": "needs_attention", "blocked": "needs_attention", "cancelled": "cancelled"}[in.Status]
	if status == "" {
		status = "failed"
	}
	reason := strings.TrimSpace(in.Reason)
	if _, err := s.DB.ExecContext(ctx, `UPDATE jobs SET status = ?, attention_reason = ?, finished_at = ?, exit_code = ?, summary = ?, codex_session = NULLIF(?, '') WHERE id = ?`,
		status, reason, now(), in.ExitCode, in.Summary, in.CodexSession, id); err != nil {
		return err
	}
	if err := s.Episodes.Scan(ctx, j.EpisodeID); err != nil {
		reason = strings.TrimSpace(reason + " (scan gagal: " + err.Error() + ")")
	}
	e, err := s.Episodes.GetByID(ctx, j.EpisodeID)
	if err != nil {
		return err
	}
	name := agentNames[j.Agent]
	revert := map[string]string{"produce": "handoff", "revise": "review", "final": "review"}[j.Kind]
	switch status {
	case "succeeded":
		if j.PromptID != nil {
			s.DB.ExecContext(ctx, `UPDATE revision_prompts SET status = 'run' WHERE id = ?`, *j.PromptID)
		}
		s.applyChecks(ctx, e.ID, j.Revision, in.Summary)
		if j.Kind == "final" {
			if e.Stage != "final" && e.Stage != "distribution" && e.Stage != "published" {
				s.Episodes.SetAttention(ctx, e.ID, true, name+" selesai tapi video final tidak ditemukan di final/")
			} else {
				s.Episodes.SetAttention(ctx, e.ID, false, "")
			}
		} else if e.Stage == "review" && s.latestReview(ctx, e.ID) == j.Revision {
			s.Episodes.SetAttention(ctx, e.ID, true, "Preview "+j.Revision+" siap di-review")
		} else {
			s.Episodes.SetAttention(ctx, e.ID, true, name+" selesai tapi video preview tidak ditemukan di review/"+j.Revision+"/")
		}
	case "cancelled":
		if revert == "review" && s.latestReview(ctx, e.ID) == "" {
			revert = "handoff"
		}
		s.Episodes.SetStage(ctx, e.ID, revert)
		if j.PromptID != nil {
			s.DB.ExecContext(ctx, `UPDATE revision_prompts SET status = 'draft' WHERE id = ?`, *j.PromptID)
		}
		s.Episodes.SetAttention(ctx, e.ID, false, "")
	default:
		if reason == "" {
			reason = name + " berhenti tanpa alasan (exit " + exitStr(in.ExitCode) + ")"
		}
		label := map[string]string{"needs_attention": name + " butuh lo: ", "failed": "Job gagal: "}[status]
		s.Episodes.SetAttention(ctx, e.ID, true, label+reason)
	}
	s.Episodes.Log(ctx, &e.ID, j.Agent, "job."+status, map[string]any{"job_id": id, "kind": j.Kind, "reason": reason})
	j, _ = s.Get(ctx, id)
	s.Events.Publish("job.updated", j)
	if status == "succeeded" && j.Kind == "final" && e.Stage == "final" {
		s.cleanupFinal(ctx, e)
	}
	return nil
}

func exitStr(c *int) string {
	if c == nil {
		return "?"
	}
	return fmt.Sprint(*c)
}

// applyChecks copies fact_check/technical/licensing from the agent's final message.
func (s *Service) applyChecks(ctx context.Context, episodeID int64, label, summary string) {
	var st Status
	if json.Unmarshal([]byte(summary), &st) != nil {
		return
	}
	norm := func(v string) string {
		if v == "pass" || v == "fail" {
			return v
		}
		return "unknown"
	}
	s.DB.ExecContext(ctx, `UPDATE revisions SET fact_check = ?, technical = ?, licensing = ? WHERE episode_id = ? AND label = ?`,
		norm(st.Checks.FactCheck), norm(st.Checks.Technical), norm(st.Checks.Licensing), episodeID, label)
}

// Cancel stops a queued job now, or asks the worker to stop a running one.
func (s *Service) Cancel(ctx context.Context, id int64, actor string) error {
	j, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	switch j.Status {
	case "queued":
		return s.Finish(ctx, id, FinishInput{Status: "cancelled", Reason: "dibatalkan oleh " + actor})
	case "running":
		_, err := s.DB.ExecContext(ctx, `UPDATE jobs SET cancel_requested = 1 WHERE id = ?`, id)
		s.Episodes.Log(ctx, &j.EpisodeID, actor, "job.cancel_requested", map[string]any{"job_id": id})
		j.CancelRequested = true
		s.Events.Publish("job.updated", j)
		return err
	}
	return errors.New("job sudah selesai")
}

// Retry queues the same kind of work again after a failure, with another agent
// if one is named (e.g. when the first ran out of quota).
func (s *Service) Retry(ctx context.Context, id int64, agent, actor string) (Job, error) {
	j, err := s.Get(ctx, id)
	if err != nil {
		return Job{}, err
	}
	if j.Status != "failed" && j.Status != "needs_attention" {
		return Job{}, errors.New("hanya job yang gagal atau butuh tindakan yang bisa diulang")
	}
	e, err := s.Episodes.GetByID(ctx, j.EpisodeID)
	if err != nil {
		return Job{}, err
	}
	if agent == "" {
		agent = j.Agent
	}
	if j.PromptID != nil {
		s.DB.ExecContext(ctx, `UPDATE revision_prompts SET status = 'draft' WHERE id = ?`, *j.PromptID)
	}
	return s.Enqueue(ctx, e, j.Kind, agent, j.PromptID, actor)
}

// Continue answers a run that stopped with needs_approval: the answer is
// recorded in handoff/APPROVALS.md and the same agent session resumes with
// it, writing into the same revision.
func (s *Service) Continue(ctx context.Context, id int64, answer, actor string) (Job, error) {
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return Job{}, errors.New("jawaban kosong")
	}
	if len(answer) > 8000 {
		return Job{}, errors.New("jawaban terlalu panjang (maks 8000 karakter)")
	}
	j, err := s.Get(ctx, id)
	if err != nil {
		return Job{}, err
	}
	if j.Status != "needs_attention" {
		return Job{}, errors.New("hanya job yang menunggu persetujuan yang bisa dilanjutkan")
	}
	var session string
	s.DB.QueryRowContext(ctx, `SELECT COALESCE(codex_session,'') FROM jobs WHERE id = ?`, id).Scan(&session)
	if session == "" {
		return Job{}, fmt.Errorf("sesi %s job ini tidak tersimpan; pakai Ulangi", agentNames[j.Agent])
	}
	var newer int
	s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE episode_id = ? AND id > ?`, j.EpisodeID, id).Scan(&newer)
	if newer > 0 {
		return Job{}, errors.New("sudah ada job yang lebih baru untuk episode ini")
	}
	e, err := s.Episodes.GetByID(ctx, j.EpisodeID)
	if err != nil {
		return Job{}, err
	}
	if err := s.recordApproval(ctx, e, j, answer, actor); err != nil {
		return Job{}, fmt.Errorf("simpan APPROVALS.md: %w", err)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO jobs (episode_id, kind, agent, prompt_id, revision_label, requested_by, continue_of, answer) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ID, j.Kind, j.Agent, j.PromptID, j.Revision, actor, id, answer)
	if err != nil {
		return Job{}, err
	}
	nid, _ := res.LastInsertId()
	stage := map[string]string{"produce": "production", "revise": "production", "final": "final_render"}[j.Kind]
	if _, err := tx.ExecContext(ctx, `UPDATE episodes SET stage = ?, needs_attention = 0, attention_reason = NULL, updated_at = ? WHERE id = ?`, stage, now(), e.ID); err != nil {
		return Job{}, err
	}
	if j.PromptID != nil {
		tx.ExecContext(ctx, `UPDATE revision_prompts SET status = 'queued' WHERE id = ?`, *j.PromptID)
	}
	if err := tx.Commit(); err != nil {
		return Job{}, err
	}
	s.Episodes.Log(ctx, &e.ID, actor, "job.queued", map[string]any{"job_id": nid, "kind": j.Kind, "agent": j.Agent, "revision": j.Revision, "continue_of": id})
	nj, err := s.Get(ctx, nid)
	if err == nil {
		s.Events.Publish("job.updated", nj)
	}
	return nj, err
}

func (s *Service) recordApproval(ctx context.Context, e episode.Episode, j Job, answer, actor string) error {
	p := filepath.Join(s.Episodes.Abs(e), "handoff", "APPROVALS.md")
	old, _ := os.ReadFile(p)
	if len(old) == 0 {
		old = []byte("# Approvals\n\nOwner answers to agent requests. Each entry is written authorization for what it approves.\n")
	}
	who := actor
	if who == "" {
		who = "owner"
	}
	entry := fmt.Sprintf("\n## %s · job #%d (%s %s) · %s\n\n**%s asked:** %s\n\n**Answer:**\n\n%s\n",
		time.Now().Format("2006-01-02 15:04 MST"), j.ID, j.Kind, j.Revision, who, agentNames[j.Agent], strings.TrimSpace(j.AttentionReason), answer)
	_, err := s.Episodes.WriteFile(ctx, e, "handoff", "APPROVALS.md", append(old, entry...), episode.TextExts, actor)
	return err
}

// ReapStale fails running jobs whose worker stopped sending heartbeats.
func (s *Service) ReapStale(ctx context.Context, after time.Duration) {
	cut := time.Now().UTC().Add(-after).Format("2006-01-02T15:04:05.000Z")
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM jobs WHERE status = 'running' AND COALESCE(heartbeat_at, started_at) < ?`, cut)
	if err != nil {
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		s.Finish(ctx, id, FinishInput{Status: "failed", Reason: fmt.Sprintf("worker tidak mengirim kabar selama %s (mati atau restart?)", after)})
	}
}
