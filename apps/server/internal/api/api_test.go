package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/falahlaz/shorts-studio/apps/server/internal/auth"
	"github.com/falahlaz/shorts-studio/apps/server/internal/config"
	"github.com/falahlaz/shorts-studio/apps/server/internal/db"
)

func newTestServer(t *testing.T) (*httptest.Server, *auth.Store) {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	st := &auth.Store{DB: d, TTL: time.Hour}
	if _, err := st.CreateUser(ctx, "falah", "Falah", "correct-horse-battery", auth.RoleOwner); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateUser(ctx, "evira", "Evira", "another-long-secret", auth.RolePublisher); err != nil {
		t.Fatal(err)
	}
	s := &Server{Cfg: config.Config{}, DB: d, Auth: st, Limiter: auth.NewLoginLimiter(3, time.Minute),
		Web: fstest.MapFS{"index.html": {Data: []byte("<html>app</html>")}, "assets/a.js": {Data: []byte("js")}}, Version: "test"}
	mux := http.NewServeMux()
	s.Routes(mux)
	mux.Handle("GET /api/owner-only", st.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}), auth.RoleOwner))
	ts := httptest.NewServer(Middleware(mux))
	t.Cleanup(ts.Close)
	return ts, st
}

func post(t *testing.T, url, body string, cookie *http.Cookie) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("POST", url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res
}

func get(t *testing.T, url string, cookie *http.Cookie, hdr ...string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res
}

func sessionCookie(res *http.Response) *http.Cookie {
	for _, c := range res.Cookies() {
		if c.Name == auth.CookieName {
			return c
		}
	}
	return nil
}

func TestLoginFlowAndRoles(t *testing.T) {
	ts, _ := newTestServer(t)

	if res := get(t, ts.URL+"/api/me", nil); res.StatusCode != 401 {
		t.Fatalf("me without cookie = %d, want 401", res.StatusCode)
	}
	if res := post(t, ts.URL+"/api/auth/login", `{"username":"falah","password":"wrong-password"}`, nil); res.StatusCode != 401 {
		t.Fatalf("bad password = %d, want 401", res.StatusCode)
	}
	res := post(t, ts.URL+"/api/auth/login", `{"username":"FALAH","password":"correct-horse-battery"}`, nil)
	owner := sessionCookie(res)
	if res.StatusCode != 200 || owner == nil || !owner.HttpOnly {
		t.Fatalf("owner login = %d cookie=%v", res.StatusCode, owner)
	}
	if res := get(t, ts.URL+"/api/me", owner); res.StatusCode != 200 {
		t.Fatalf("me = %d", res.StatusCode)
	}
	if res := get(t, ts.URL+"/api/owner-only", owner); res.StatusCode != 200 {
		t.Fatalf("owner-only as owner = %d", res.StatusCode)
	}

	pub := sessionCookie(post(t, ts.URL+"/api/auth/login", `{"username":"evira","password":"another-long-secret"}`, nil))
	if res := get(t, ts.URL+"/api/owner-only", pub); res.StatusCode != 403 {
		t.Fatalf("owner-only as publisher = %d, want 403", res.StatusCode)
	}

	post(t, ts.URL+"/api/auth/logout", "", owner)
	if res := get(t, ts.URL+"/api/me", owner); res.StatusCode != 401 {
		t.Fatalf("me after logout = %d, want 401", res.StatusCode)
	}
}

func TestLoginRateLimit(t *testing.T) {
	ts, _ := newTestServer(t)
	for i := 0; i < 3; i++ {
		post(t, ts.URL+"/api/auth/login", `{"username":"falah","password":"nope-nope-nope"}`, nil)
	}
	if res := post(t, ts.URL+"/api/auth/login", `{"username":"falah","password":"correct-horse-battery"}`, nil); res.StatusCode != 429 {
		t.Fatalf("after 3 failures = %d, want 429", res.StatusCode)
	}
}

func TestPasswordResetEndsSessions(t *testing.T) {
	ts, st := newTestServer(t)
	c := sessionCookie(post(t, ts.URL+"/api/auth/login", `{"username":"evira","password":"another-long-secret"}`, nil))
	if _, err := st.CreateUser(context.Background(), "evira", "Evira", "brand-new-secret-1", auth.RolePublisher); err != nil {
		t.Fatal(err)
	}
	if res := get(t, ts.URL+"/api/me", c); res.StatusCode != 401 {
		t.Fatalf("old session after reset = %d, want 401", res.StatusCode)
	}
}

func TestSPAAndInternal(t *testing.T) {
	ts, _ := newTestServer(t)
	if res := get(t, ts.URL+"/e/EP018/review/r0001", nil); res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("client route = %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if res := get(t, ts.URL+"/assets/a.js", nil); res.StatusCode != 200 || !strings.Contains(res.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("asset = %d %q", res.StatusCode, res.Header.Get("Cache-Control"))
	}
	if res := get(t, ts.URL+"/api/nope", nil); res.StatusCode != 404 {
		t.Fatalf("unknown api = %d", res.StatusCode)
	}
	if res := get(t, ts.URL+"/internal/x", nil, "Cf-Connecting-Ip", "1.2.3.4"); res.StatusCode != 404 {
		t.Fatalf("internal via tunnel = %d", res.StatusCode)
	}
	if res := get(t, ts.URL+"/healthz", nil); res.StatusCode != 200 {
		t.Fatalf("healthz = %d", res.StatusCode)
	}
}

func TestMigrationsIdempotent(t *testing.T) {
	p := filepath.Join(t.TempDir(), "m.db")
	for i := 0; i < 2; i++ {
		d, err := db.Open(context.Background(), p)
		if err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
		var n int
		d.QueryRow(`SELECT COUNT(*) FROM channels`).Scan(&n)
		d.Close()
		if n != 2 {
			t.Fatalf("channels = %d, want 2", n)
		}
	}
}

func TestBackup(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	dir := t.TempDir()
	out, err := db.Backup(ctx, d, dir, 2)
	if err != nil {
		t.Fatal(err)
	}
	b, err := db.Open(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	b.QueryRow(`SELECT COUNT(*) FROM channels`).Scan(&n)
	b.Close()
	if n != 2 {
		t.Fatalf("channels in backup = %d", n)
	}
}
