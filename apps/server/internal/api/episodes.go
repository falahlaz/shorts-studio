package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/falahlaz/shorts-studio/apps/server/internal/auth"
	"github.com/falahlaz/shorts-studio/apps/server/internal/episode"
	"github.com/falahlaz/shorts-studio/apps/server/internal/importer"
	"github.com/falahlaz/shorts-studio/apps/server/internal/jobs"
)

const maxUpload = 300 << 20 // handoff ZIPs and images

func (s *Server) episodeRoutes(mux *http.ServeMux) {
	owner := func(h http.HandlerFunc) http.Handler { return s.Auth.Require(h, auth.RoleOwner) }
	anyone := func(h http.HandlerFunc) http.Handler { return s.Auth.Require(h) }

	mux.Handle("GET /api/episodes", owner(s.listEpisodes))
	mux.Handle("POST /api/episodes", owner(s.createEpisode))
	mux.Handle("GET /api/episodes/{id}", anyone(s.getEpisode))
	mux.Handle("GET /api/lookup/{channel}/{code}", anyone(s.lookup))
	mux.Handle("POST /api/episodes/{id}/rescan", owner(s.rescan))
	mux.Handle("GET /api/episodes/{id}/file", anyone(s.serveFile))
	mux.Handle("GET /api/episodes/{id}/poster", anyone(s.poster))
	mux.Handle("PUT /api/episodes/{id}/files/{area}/{name}", owner(s.uploadFile))
	mux.Handle("PUT /api/episodes/{id}/publish/{platform}", owner(s.savePublish))
	mux.Handle("POST /api/episodes/{id}/attention/dismiss", owner(s.dismissAttention))
	mux.Handle("POST /api/episodes/{id}/jobs", owner(s.startJob))
	mux.Handle("GET /api/episodes/{id}/notes", owner(s.listNotes))
	mux.Handle("POST /api/episodes/{id}/notes", owner(s.addNote))
	mux.Handle("PATCH /api/episodes/{id}/notes/{nid}", owner(s.updateNote))
	mux.Handle("DELETE /api/episodes/{id}/notes/{nid}", owner(s.deleteNote))
	mux.Handle("GET /api/episodes/{id}/prompts", owner(s.listPrompts))
	mux.Handle("POST /api/episodes/{id}/prompts", owner(s.addPrompt))
	mux.Handle("PATCH /api/episodes/{id}/prompts/{pid}", owner(s.updatePrompt))
	mux.Handle("GET /api/episodes/{id}/review-brief", owner(s.reviewBrief))
	mux.Handle("POST /api/episodes/{id}/approve-final", owner(s.approveFinal))
	mux.Handle("POST /api/episodes/{id}/legacy-stage", owner(s.legacyStage))
	mux.Handle("POST /api/episodes/{id}/publications/{platform}", anyone(s.setPublication))

	mux.Handle("GET /api/jobs", owner(s.listJobs))
	mux.Handle("GET /api/jobs/{id}", owner(s.getJob))
	mux.Handle("GET /api/jobs/{id}/events", owner(s.jobEvents))
	mux.Handle("POST /api/jobs/{id}/cancel", owner(s.cancelJob))
	mux.Handle("POST /api/jobs/{id}/retry", owner(s.retryJob))
	mux.Handle("POST /api/jobs/{id}/continue", owner(s.continueJob))

	mux.Handle("GET /api/publish/queue", anyone(s.publishQueue))
	mux.Handle("GET /api/activity", owner(s.activity))
	mux.Handle("GET /api/events", anyone(s.sse))
	mux.Handle("POST /api/import-legacy", owner(s.importLegacy))
	mux.Handle("GET /api/cleanup", owner(s.cleanup))
	mux.Handle("POST /api/cleanup", owner(s.cleanup))
	mux.Handle("GET /api/settings", owner(s.settings))

	mux.HandleFunc("GET /upload/{token}", s.uploadPage)
	mux.HandleFunc("PUT /upload/{token}", s.uploadByLink)
	mux.HandleFunc("POST /upload/{token}", s.uploadByLink)
}

// ---------- helpers ----------

func user(r *http.Request) auth.User { u, _ := auth.UserFrom(r.Context()); return u }

func actor(r *http.Request) string { return "user:" + user(r).Username }

func pathID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("id tidak valid")
	}
	return id, nil
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 256<<10))
	if err := dec.Decode(v); err != nil {
		return errors.New("body JSON tidak valid")
	}
	return nil
}

// fail maps service errors to HTTP status codes.
func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, episode.ErrNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, jobs.ErrBusy), errors.Is(err, jobs.ErrBadStage):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, context.Canceled):
		writeErr(w, 499, "dibatalkan")
	default:
		writeErr(w, http.StatusBadRequest, err.Error())
	}
}

// episodeFor loads {id}; publishers may only see episodes in distribution.
func (s *Server) episodeFor(w http.ResponseWriter, r *http.Request) (episode.Episode, bool) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return episode.Episode{}, false
	}
	e, err := s.Episodes.GetByID(r.Context(), id)
	if err != nil {
		fail(w, err)
		return e, false
	}
	if user(r).Role != auth.RoleOwner && !e.InPublishQueue() {
		writeErr(w, http.StatusNotFound, episode.ErrNotFound.Error())
		return e, false
	}
	return e, true
}

// ---------- episodes ----------

func (s *Server) listEpisodes(w http.ResponseWriter, r *http.Request) {
	list, err := s.Episodes.List(r.Context(), episode.ListFilter{Channel: r.URL.Query().Get("channel"), Stage: r.URL.Query().Get("stage")})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) createEpisode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Channel, Code, Title, Slug, Language string
		TopicKeys                            []string `json:"topic_keys"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	e, err := s.Episodes.Create(r.Context(), episode.CreateInput{Channel: in.Channel, Code: in.Code, Title: in.Title, Slug: in.Slug, Language: in.Language, TopicKeys: in.TopicKeys}, actor(r))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, e)
}

type episodeView struct {
	episode.Detail
	Jobs    any `json:"jobs,omitempty"`
	Prompts any `json:"prompts,omitempty"`
}

func (s *Server) getEpisode(w http.ResponseWriter, r *http.Request) {
	e, ok := s.episodeFor(w, r)
	if !ok {
		return
	}
	d, err := s.Episodes.Detail(r.Context(), e.ID)
	if err != nil {
		fail(w, err)
		return
	}
	v := episodeView{Detail: d}
	if user(r).Role == auth.RoleOwner {
		v.Jobs, _ = s.Jobs.List(r.Context(), e.ID, 20)
		v.Prompts, _ = s.Review.Prompts(r.Context(), e.ID)
	} else {
		// Publishers see the final master and the publish kit only.
		keep := []episode.File{}
		for _, f := range d.Files {
			if f.Area == "final" || f.Area == "publish" {
				keep = append(keep, f)
			}
		}
		v.Files = keep
		media := []episode.Media{}
		for _, m := range d.Media {
			if m.Revision == "final" {
				media = append(media, m)
			}
		}
		v.Media, v.Activity, v.Revisions = media, nil, nil
	}
	writeJSON(w, http.StatusOK, v)
}

// lookup resolves /e/<channel>/<code> URLs to an episode id.
func (s *Server) lookup(w http.ResponseWriter, r *http.Request) {
	e, err := s.Episodes.Find(r.Context(), r.PathValue("channel"), r.PathValue("code"))
	if err != nil || (user(r).Role != auth.RoleOwner && !e.InPublishQueue()) {
		writeErr(w, http.StatusNotFound, episode.ErrNotFound.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": e.ID})
}

func (s *Server) rescan(w http.ResponseWriter, r *http.Request) {
	e, ok := s.episodeFor(w, r)
	if !ok {
		return
	}
	if err := s.Episodes.Scan(r.Context(), e.ID); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// fileAllowed limits publishers to an episode's distribution assets.
func (s *Server) fileAllowed(ctx context.Context, u auth.User, e episode.Episode, rel string) bool {
	if u.Role == auth.RoleOwner {
		return true
	}
	if e.Legacy {
		// Legacy episodes share a directory. Require an indexed file for this
		// episode and allow its playable video when it has no separate master.
		var allowed bool
		err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM files WHERE episode_id = ? AND rel_path = ?
			AND (area IN ('final', 'publish') OR (kind = 'video' AND rel_path = ?))
		)`, e.ID, rel, e.PosterVideo).Scan(&allowed)
		return err == nil && allowed
	}
	return strings.HasPrefix(rel, "final/") || strings.HasPrefix(rel, "publish/")
}

func (s *Server) resolveFile(w http.ResponseWriter, r *http.Request) (episode.Episode, string, string, bool) {
	e, ok := s.episodeFor(w, r)
	if !ok {
		return e, "", "", false
	}
	rel := filepath.ToSlash(filepath.Clean(r.URL.Query().Get("path")))
	if rel == "." || !s.fileAllowed(r.Context(), user(r), e, rel) {
		writeErr(w, http.StatusNotFound, "file tidak ditemukan")
		return e, "", "", false
	}
	p, err := s.Episodes.Open(e, rel)
	if err != nil {
		writeErr(w, http.StatusNotFound, "file tidak ditemukan")
		return e, "", "", false
	}
	return e, rel, p, true
}

// serveFile streams a file with Range support; ?download=1 forces a save dialog.
func (s *Server) serveFile(w http.ResponseWriter, r *http.Request) {
	e, rel, p, ok := s.resolveFile(w, r)
	if !ok {
		return
	}
	f, err := os.Open(p)
	if err != nil {
		writeErr(w, http.StatusNotFound, "file tidak ditemukan")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		writeErr(w, http.StatusNotFound, "file tidak ditemukan")
		return
	}
	name := filepath.Base(rel)
	if r.URL.Query().Get("download") == "1" {
		dl := name
		if !strings.HasPrefix(dl, e.Code) {
			dl = e.Code + "-" + name
		}
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": dl}))
	}
	if ct := mime.TypeByExtension(filepath.Ext(name)); ct != "" {
		w.Header().Set("Content-Type", ct)
	} else if ext := strings.ToLower(filepath.Ext(name)); ext == ".md" || ext == ".txt" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	}
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'; sandbox")
	http.ServeContent(w, r, name, st.ModTime(), f)
}

// poster returns a JPEG frame of a video (cached), for cards and players.
func (s *Server) poster(w http.ResponseWriter, r *http.Request) {
	_, _, p, ok := s.resolveFile(w, r)
	if !ok {
		return
	}
	if s.Media == nil {
		writeErr(w, http.StatusNotFound, "poster tidak tersedia")
		return
	}
	out, err := s.Media.Poster(r.Context(), p)
	if err != nil {
		writeErr(w, http.StatusNotFound, "poster tidak tersedia")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeFile(w, r, out)
}

func (s *Server) uploadFile(w http.ResponseWriter, r *http.Request) {
	e, ok := s.episodeFor(w, r)
	if !ok {
		return
	}
	area, name := r.PathValue("area"), r.PathValue("name")
	exts := episode.AssetExts
	if area == "publish" {
		exts = episode.ImageExts
		if strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".md") || strings.HasSuffix(name, ".txt") {
			exts = episode.TextExts
		}
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxUpload))
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, "file terlalu besar (maks 300 MB)")
		return
	}
	rel, err := s.Episodes.WriteFile(r.Context(), e, area, name, data, exts, actor(r))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": rel})
}

func (s *Server) savePublish(w http.ResponseWriter, r *http.Request) {
	e, ok := s.episodeFor(w, r)
	if !ok {
		return
	}
	var in episode.PublishPackage
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Platform = r.PathValue("platform")
	if err := s.Episodes.SavePublish(r.Context(), e, in, actor(r)); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) dismissAttention(w http.ResponseWriter, r *http.Request) {
	e, ok := s.episodeFor(w, r)
	if !ok {
		return
	}
	s.Episodes.SetAttention(r.Context(), e.ID, false, "")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------- jobs ----------

func (s *Server) startJob(w http.ResponseWriter, r *http.Request) {
	e, ok := s.episodeFor(w, r)
	if !ok {
		return
	}
	var in struct {
		Kind     string `json:"kind"`
		Agent    string `json:"agent"`
		PromptID *int64 `json:"prompt_id"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if e.Legacy {
		writeErr(w, http.StatusConflict, "episode lama (legacy) hanya bisa dilihat; jalankan produksi manual untuk episode ini")
		return
	}
	j, err := s.Jobs.Enqueue(r.Context(), e, in.Kind, in.Agent, in.PromptID, actor(r))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, j)
}

func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) {
	ep, _ := strconv.ParseInt(r.URL.Query().Get("episode"), 10, 64)
	list, err := s.Jobs.List(r.Context(), ep, 50)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	j, err := s.Jobs.Get(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, j)
}

func (s *Server) jobEvents(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	evs, err := s.Jobs.EventsAfter(r.Context(), id, after, 2000)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, evs)
}

func (s *Server) cancelJob(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.Jobs.Cancel(r.Context(), id, actor(r)); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) retryJob(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	j, err := s.Jobs.Retry(r.Context(), id, r.URL.Query().Get("agent"), actor(r))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, j)
}

func (s *Server) continueJob(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var in struct {
		Answer string `json:"answer"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "body tidak valid")
		return
	}
	j, err := s.Jobs.Continue(r.Context(), id, in.Answer, actor(r))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, j)
}

// ---------- review ----------

func (s *Server) listNotes(w http.ResponseWriter, r *http.Request) {
	e, ok := s.episodeFor(w, r)
	if !ok {
		return
	}
	n, err := s.Review.Notes(r.Context(), e.ID, r.URL.Query().Get("revision"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

func (s *Server) addNote(w http.ResponseWriter, r *http.Request) {
	e, ok := s.episodeFor(w, r)
	if !ok {
		return
	}
	var in struct {
		Revision   string `json:"revision"`
		TimecodeMS *int64 `json:"timecode_ms"`
		Body       string `json:"body"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	n, err := s.Review.AddNote(r.Context(), e, in.Revision, in.TimecodeMS, in.Body, user(r).ID, actor(r))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, n)
}

func (s *Server) updateNote(w http.ResponseWriter, r *http.Request) {
	e, ok := s.episodeFor(w, r)
	if !ok {
		return
	}
	nid, err := pathID(r, "nid")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var in struct {
		Body     *string `json:"body"`
		Resolved *bool   `json:"resolved"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.Review.UpdateNote(r.Context(), e.ID, nid, in.Body, in.Resolved); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) deleteNote(w http.ResponseWriter, r *http.Request) {
	e, ok := s.episodeFor(w, r)
	if !ok {
		return
	}
	nid, err := pathID(r, "nid")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.Review.DeleteNote(r.Context(), e.ID, nid); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) listPrompts(w http.ResponseWriter, r *http.Request) {
	e, ok := s.episodeFor(w, r)
	if !ok {
		return
	}
	p, err := s.Review.Prompts(r.Context(), e.ID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) addPrompt(w http.ResponseWriter, r *http.Request) {
	e, ok := s.episodeFor(w, r)
	if !ok {
		return
	}
	var in struct {
		Body string `json:"body"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	id, err := s.Review.SubmitPrompt(r.Context(), e, in.Body, "manual")
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (s *Server) updatePrompt(w http.ResponseWriter, r *http.Request) {
	e, ok := s.episodeFor(w, r)
	if !ok {
		return
	}
	pid, err := pathID(r, "pid")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var in struct {
		Body    *string `json:"body"`
		Discard bool    `json:"discard"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.Review.UpdatePrompt(r.Context(), e.ID, pid, in.Body, in.Discard); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) reviewBrief(w http.ResponseWriter, r *http.Request) {
	e, ok := s.episodeFor(w, r)
	if !ok {
		return
	}
	md, err := s.Review.Markdown(r.Context(), e, r.URL.Query().Get("revision"), s.Cfg.PublicURL)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"markdown": md})
}

// ---------- distribution ----------

func (s *Server) approveFinal(w http.ResponseWriter, r *http.Request) {
	e, ok := s.episodeFor(w, r)
	if !ok {
		return
	}
	if err := s.Episodes.ApproveFinal(r.Context(), e, actor(r)); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) legacyStage(w http.ResponseWriter, r *http.Request) {
	e, ok := s.episodeFor(w, r)
	if !ok {
		return
	}
	var in struct {
		Stage string `json:"stage"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.Episodes.SetLegacyStage(r.Context(), e, in.Stage, actor(r)); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) setPublication(w http.ResponseWriter, r *http.Request) {
	e, ok := s.episodeFor(w, r)
	if !ok {
		return
	}
	var in struct {
		Status string `json:"status"`
		URL    string `json:"url"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.Episodes.SetPublication(r.Context(), e, r.PathValue("platform"), in.Status, in.URL, user(r).ID, actor(r)); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) publishQueue(w http.ResponseWriter, r *http.Request) {
	list, err := s.Episodes.PublisherQueue(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// ---------- misc ----------

func (s *Server) activity(w http.ResponseWriter, r *http.Request) {
	a, err := s.Episodes.Activity(r.Context(), nil, 100)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

// cleanup measures leftovers on GET and deletes them on POST.
func (s *Server) cleanup(w http.ResponseWriter, r *http.Request) {
	rep, err := s.Jobs.CleanupAll(r.Context(), r.Method == http.MethodGet, actor(r))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) importLegacy(w http.ResponseWriter, r *http.Request) {
	res, err := importer.Run(r.Context(), s.DB, s.Episodes)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"public_url":       s.Cfg.PublicURL,
		"mcp_enabled":      s.Cfg.MCPToken != "",
		"mcp_url_hint":     s.Cfg.PublicURL + "/mcp/<token>",
		"worker_enabled":   s.Cfg.WorkerToken != "",
		"worker_last_seen": s.workerSeen(),
		"worker_agents":    s.workerCan(),
		"version":          s.Version,
	})
}

// sse streams live events to the browser.
func (s *Server) sse(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming tidak didukung")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	ch, cancel := s.Events.Subscribe()
	defer cancel()
	fmt.Fprint(w, "retry: 3000\n\n")
	fl.Flush()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	publisher := user(r).Role != auth.RoleOwner
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		case msg, ok := <-ch:
			if !ok {
				return
			}
			if publisher && !strings.Contains(string(msg[:min(len(msg), 40)]), "episode.updated") {
				continue // publishers only need to know an episode changed
			}
			fmt.Fprintf(w, "data: %s\n\n", msg)
			fl.Flush()
		}
	}
}

// ---------- one-time upload links ----------

var uploadTmpl = template.Must(template.New("u").Parse(`<!doctype html><html lang="id"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>Upload {{.}}</title>
<style>body{font-family:system-ui,sans-serif;background:#0a0b0d;color:#f2f3f5;display:grid;place-items:center;min-height:100vh;margin:0}
form{background:#111215;border:1px solid #2a2d33;border-radius:16px;padding:28px;max-width:360px;width:90%}
h1{font-size:18px;margin:0 0 6px}p{color:#9ea1a8;font-size:14px;margin:0 0 18px}
input{width:100%;margin-bottom:16px;color:#9ea1a8}button{width:100%;padding:10px;border:0;border-radius:10px;background:#f2f3f5;color:#0a0b0d;font-weight:600}</style>
</head><body><form method="post" enctype="multipart/form-data"><h1>Upload ke Shorts Studio</h1><p>File akan disimpan sebagai <b>{{.}}</b>. Link ini hanya bisa dipakai sekali.</p>
<input type="file" name="file" required><button type="submit">Upload</button></form></body></html>`))

func (s *Server) uploadPage(w http.ResponseWriter, r *http.Request) {
	var name string
	err := s.DB.QueryRowContext(r.Context(), `SELECT filename FROM upload_links WHERE id = ? AND used_at IS NULL AND expires_at > ?`,
		episode.HashUpload(r.PathValue("token")), time.Now().UTC().Format(time.RFC3339)).Scan(&name)
	if err != nil {
		http.Error(w, episode.ErrUploadLink.Error(), http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	uploadTmpl.Execute(w, name)
}

func (s *Server) uploadByLink(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	var body io.Reader = r.Body
	html := false
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		f, _, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "field 'file' wajib ada", http.StatusBadRequest)
			return
		}
		defer f.Close()
		body, html = f, r.Method == http.MethodPost && strings.Contains(r.Header.Get("Accept"), "text/html")
	}
	data, err := io.ReadAll(body)
	if err != nil {
		http.Error(w, "file terlalu besar (maks 300 MB)", http.StatusRequestEntityTooLarge)
		return
	}
	e, name, err := s.Episodes.ConsumeUploadLink(r.Context(), r.PathValue("token"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	rel, err := s.Episodes.WriteFile(r.Context(), e, episode.AreaFor(name), name, data, episode.AssetExts, "upload-link")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if html {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><body style="font-family:system-ui;background:#0a0b0d;color:#f2f3f5;display:grid;place-items:center;min-height:100vh">Tersimpan: %s/%s (%d byte). Tab ini boleh ditutup.</body>`,
			template.HTMLEscapeString(e.Code), template.HTMLEscapeString(rel), len(data))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": e.Code, "path": rel, "bytes": len(data)})
}
