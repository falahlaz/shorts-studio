package api

import (
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/falahlaz/shorts-studio/apps/server/internal/jobs"
)

// workerRoutes is the API the host worker calls over loopback. It is
// refused when the request came through the tunnel and needs the worker token.
func (s *Server) workerRoutes(mux *http.ServeMux) {
	if s.Cfg.WorkerToken == "" {
		return
	}
	w := func(h http.HandlerFunc) http.Handler { return localOnly(s.requireWorker(h)) }
	mux.Handle("POST /internal/worker/next", w(s.workerNext))
	mux.Handle("POST /internal/jobs/{id}/events", w(s.workerEvents))
	mux.Handle("POST /internal/jobs/{id}/finish", w(s.workerFinish))
}

func (s *Server) requireWorker(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Get("Authorization")
		got := strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
		if got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(s.Cfg.WorkerToken)) != 1 {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		s.workerLast.Store(time.Now().Unix())
		next.ServeHTTP(w, r)
	})
}

func (s *Server) workerSeen() string {
	t := s.workerLast.Load()
	if t == 0 {
		return ""
	}
	return time.Unix(t, 0).UTC().Format(time.RFC3339)
}

// workerCan lists the agents the worker last said it can run.
func (s *Server) workerCan() []string {
	if a := s.workerAgents.Load(); a != nil {
		return *a
	}
	return []string{}
}

func (s *Server) workerNext(w http.ResponseWriter, r *http.Request) {
	var in struct {
		WorkerID string   `json:"worker_id"`
		Agents   []string `json:"agents"` // agent CLIs installed on the host
	}
	json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in)
	if len(in.Agents) == 0 {
		in.Agents = []string{jobs.AgentCodex} // a worker from before Claude support
	}
	s.workerAgents.Store(&in.Agents)
	c, err := s.Jobs.Next(r.Context(), in.WorkerID, in.Agents)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if c == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) workerEvents(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var evs []jobs.Event
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&evs); err != nil {
		writeErr(w, http.StatusBadRequest, "body JSON tidak valid")
		return
	}
	cancel, err := s.Jobs.AppendEvents(r.Context(), id, evs)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"cancel": cancel})
}

func (s *Server) workerFinish(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var in jobs.FinishInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "body JSON tidak valid")
		return
	}
	if err := s.Jobs.Finish(r.Context(), id, in); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
