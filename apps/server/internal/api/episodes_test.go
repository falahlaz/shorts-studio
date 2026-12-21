package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/falahlaz/shorts-studio/apps/server/internal/auth"
	"github.com/falahlaz/shorts-studio/apps/server/internal/config"
	"github.com/falahlaz/shorts-studio/apps/server/internal/db"
	"github.com/falahlaz/shorts-studio/apps/server/internal/episode"
	"github.com/falahlaz/shorts-studio/apps/server/internal/events"
	"github.com/falahlaz/shorts-studio/apps/server/internal/importer"
	"github.com/falahlaz/shorts-studio/apps/server/internal/jobs"
	"github.com/falahlaz/shorts-studio/apps/server/internal/review"
)

const workerToken = "worker-token-0123456789abcdef"

func newFullServer(t *testing.T) (*httptest.Server, *episode.Service, string) {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	st := &auth.Store{DB: d, TTL: time.Hour}
	st.CreateUser(ctx, "falah", "Falah", "correct-horse-battery", auth.RoleOwner)
	st.CreateUser(ctx, "evira", "Evira", "another-long-secret", auth.RolePublisher)
	root := t.TempDir()
	b := events.NewBroker()
	eps := &episode.Service{DB: d, ContentRoot: root, Events: b}
	s := &Server{Cfg: config.Config{WorkerToken: workerToken, PublicURL: "http://x"}, DB: d, Auth: st, Limiter: auth.NewLoginLimiter(30, time.Minute),
		Web: fstest.MapFS{"index.html": {Data: []byte("app")}}, Episodes: eps, Jobs: &jobs.Service{DB: d, Episodes: eps, Events: b},
		Review: &review.Service{DB: d, Episodes: eps}, Events: b}
	mux := http.NewServeMux()
	s.Routes(mux)
	ts := httptest.NewServer(Middleware(mux))
	t.Cleanup(ts.Close)
	return ts, eps, root
}

func login(t *testing.T, ts *httptest.Server, u, p string) *http.Cookie {
	t.Helper()
	c := sessionCookie(post(t, ts.URL+"/api/auth/login", fmt.Sprintf(`{"username":%q,"password":%q}`, u, p), nil))
	if c == nil {
		t.Fatalf("login %s failed", u)
	}
	return c
}

func TestPublisherSeesOnlyDistribution(t *testing.T) {
	ts, eps, root := newFullServer(t)
	ctx := context.Background()
	owner := login(t, ts, "falah", "correct-horse-battery")
	pub := login(t, ts, "evira", "another-long-secret")
	e, _ := eps.Create(ctx, episode.CreateInput{Title: "K", Slug: "k"}, "t")
	eps.WriteFile(ctx, e, "handoff", "script_locked.txt", []byte("rahasia"), episode.TextExts, "t")
	dir := filepath.Join(root, "Randomly Logical", "episodes", "EP001-k")
	os.WriteFile(filepath.Join(dir, "final", "EP001-master.mp4"), []byte("0123456789"), 0o644)
	eps.Scan(ctx, e.ID)
	id := fmt.Sprint(e.ID)

	if r := get(t, ts.URL+"/api/episodes/"+id, pub); r.StatusCode != 404 {
		t.Fatalf("publisher before distribution = %d", r.StatusCode)
	}
	if r := get(t, ts.URL+"/api/episodes", pub); r.StatusCode != 403 {
		t.Fatalf("publisher list = %d", r.StatusCode)
	}
	if r := post(t, ts.URL+"/api/episodes/"+id+"/approve-final", "{}", owner); r.StatusCode != 200 {
		t.Fatalf("approve = %d", r.StatusCode)
	}
	if r := get(t, ts.URL+"/api/episodes/"+id+"/file?path=final/EP001-master.mp4&download=1", pub, "Range", "bytes=2-5"); r.StatusCode != 206 ||
		!strings.Contains(r.Header.Get("Content-Disposition"), "EP001-master.mp4") {
		t.Fatalf("publisher final download = %d %s", r.StatusCode, r.Header.Get("Content-Disposition"))
	}
	if r := get(t, ts.URL+"/api/episodes/"+id+"/file?path=handoff/script_locked.txt", pub); r.StatusCode != 404 {
		t.Fatalf("publisher handoff = %d", r.StatusCode)
	}
	if r := get(t, ts.URL+"/api/episodes/"+id+"/file?path=../../../../etc/passwd", owner); r.StatusCode != 404 {
		t.Fatalf("traversal = %d", r.StatusCode)
	}
	if r := get(t, ts.URL+"/api/episodes/"+id+"/file?path=handoff/script_locked.txt", owner); r.StatusCode != 200 {
		t.Fatalf("owner handoff = %d", r.StatusCode)
	}
	if r := post(t, ts.URL+"/api/episodes/"+id+"/publications/tiktok", `{"status":"published","url":"https://tiktok.com/@x/video/1"}`, pub); r.StatusCode != 200 {
		t.Fatalf("publisher mark = %d", r.StatusCode)
	}
	if r := post(t, ts.URL+"/api/episodes/"+id+"/jobs", `{"kind":"produce"}`, pub); r.StatusCode != 403 {
		t.Fatalf("publisher start job = %d", r.StatusCode)
	}
}

func TestPublisherQueueIncludesTrackedLegacyEpisodes(t *testing.T) {
	ts, eps, root := newFullServer(t)
	ctx := context.Background()
	pub := login(t, ts, "evira", "another-long-secret")
	deliverables := filepath.Join(root, "Randomly Logical", "deliverables")
	for _, rel := range []string{"EP015-lama-final/master.mp4", "EP016-lama-final/master.mp4", "EP016-lama/preview.mp4", "EP019-lama/preview.mp4"} {
		path := filepath.Join(deliverables, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(rel), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := importer.Run(ctx, eps.DB, eps); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"EP016", "EP019"} {
		e, err := eps.Find(ctx, episode.DefaultChannel, code)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := eps.DB.ExecContext(ctx, `INSERT INTO publications (episode_id, platform, status)
			VALUES (?, 'youtube', 'published'), (?, 'tiktok', 'pending'), (?, 'facebook', 'pending')`, e.ID, e.ID, e.ID); err != nil {
			t.Fatal(err)
		}
		if err := eps.SetStage(ctx, e.ID, "distribution"); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequestWithContext(ctx, "GET", ts.URL+"/api/publish/queue", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(pub)
	queue, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Body.Close()
	var rows []episode.Episode
	if queue.StatusCode != 200 || json.NewDecoder(queue.Body).Decode(&rows) != nil {
		t.Fatalf("publisher queue status = %d", queue.StatusCode)
	}
	if len(rows) != 2 || !slices.ContainsFunc(rows, func(e episode.Episode) bool { return e.Code == "EP016" && e.Stage == "distribution" }) {
		t.Fatalf("unexpected publisher queue: %+v", rows)
	}
	for _, e := range rows {
		base := fmt.Sprintf("%s/api/episodes/%d", ts.URL, e.ID)
		if r := get(t, base, pub); r.StatusCode != 200 {
			t.Fatalf("%s detail status = %d", e.Code, r.StatusCode)
		}
		if e.PosterVideo == "" {
			t.Fatalf("%s missing playable video", e.Code)
		}
		if r := get(t, base+"/file?path="+url.QueryEscape(e.PosterVideo), pub); r.StatusCode != 200 {
			t.Fatalf("%s video status = %d", e.Code, r.StatusCode)
		}
		for _, inaccessible := range []string{"EP015-lama-final/master.mp4", "EP016-lama/preview.mp4"} {
			if r := get(t, base+"/file?path="+url.QueryEscape(inaccessible), pub); r.StatusCode != 404 {
				t.Fatalf("%s can open %q: status %d", e.Code, inaccessible, r.StatusCode)
			}
		}
		for _, platform := range []string{"tiktok", "facebook"} {
			if r := post(t, base+"/publications/"+platform, `{"status":"published"}`, pub); r.StatusCode != 200 {
				t.Fatalf("%s mark %s = %d", e.Code, platform, r.StatusCode)
			}
		}
		updated, err := eps.GetByID(ctx, e.ID)
		if err != nil || updated.Stage != "published" || slices.ContainsFunc(updated.Publications, func(p episode.Publication) bool { return p.Status != "published" }) {
			t.Fatalf("%s publication state after uploads = %+v, err = %v", e.Code, updated, err)
		}
	}
}

func TestWorkerAPIGuards(t *testing.T) {
	ts, _, _ := newFullServer(t)
	call := func(tok string, hdr ...string) int {
		req, _ := http.NewRequest("POST", ts.URL+"/internal/worker/next", strings.NewReader(`{"worker_id":"w"}`))
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r.StatusCode
	}
	if c := call(""); c != 401 {
		t.Fatalf("no token = %d", c)
	}
	if c := call(workerToken, "Cf-Connecting-Ip", "1.2.3.4"); c != 404 {
		t.Fatalf("via tunnel = %d", c)
	}
	if c := call(workerToken); c != 204 {
		t.Fatalf("empty queue = %d", c)
	}
}

func TestUploadLinkHTTP(t *testing.T) {
	ts, eps, root := newFullServer(t)
	ctx := context.Background()
	e, _ := eps.Create(ctx, episode.CreateInput{Title: "K", Slug: "k"}, "t")
	tok, _ := eps.CreateUploadLink(ctx, e, "storyboard.png", time.Minute)
	if r := get(t, ts.URL+"/upload/"+tok, nil); r.StatusCode != 200 {
		t.Fatalf("page = %d", r.StatusCode)
	}
	req, _ := http.NewRequest("PUT", ts.URL+"/upload/"+tok, strings.NewReader("\x89PNG...."))
	r, _ := http.DefaultClient.Do(req)
	if r.StatusCode != 200 {
		t.Fatalf("put = %d", r.StatusCode)
	}
	if _, err := os.Stat(filepath.Join(root, "Randomly Logical", "episodes", "EP001-k", "handoff", "storyboard.png")); err != nil {
		t.Fatal(err)
	}
	req, _ = http.NewRequest("PUT", ts.URL+"/upload/"+tok, strings.NewReader("again"))
	if r, _ = http.DefaultClient.Do(req); r.StatusCode != 404 {
		t.Fatalf("reuse = %d", r.StatusCode)
	}
}
