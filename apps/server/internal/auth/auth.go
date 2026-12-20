// Package auth handles users, password hashing and cookie sessions.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const CookieName = "ss_session"

type Role string

const (
	RoleOwner     Role = "owner"
	RolePublisher Role = "publisher"
)

type User struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Role     Role   `json:"role"`
}

var (
	ErrInvalidLogin = errors.New("username atau password salah")
	usernameRe      = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,31}$`)
	// dummyHash keeps failed lookups as slow as real comparisons.
	dummyHash, _ = bcrypt.GenerateFromPassword([]byte("timing-equaliser"), bcrypt.DefaultCost)
)

type Store struct {
	DB  *sql.DB
	TTL time.Duration
}

// CreateUser adds a user, or resets the password, name and role if it exists.
func (s *Store) CreateUser(ctx context.Context, username, name, password string, role Role) (int64, error) {
	username = strings.ToLower(strings.TrimSpace(username))
	if !usernameRe.MatchString(username) {
		return 0, fmt.Errorf("username must match %s", usernameRe)
	}
	if role != RoleOwner && role != RolePublisher {
		return 0, fmt.Errorf("role must be owner or publisher")
	}
	if len(password) < 10 {
		return 0, fmt.Errorf("password must be at least 10 characters")
	}
	if strings.TrimSpace(name) == "" {
		name = username
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.DB.QueryRowContext(ctx, `
		INSERT INTO users (username, name, password_hash, role) VALUES (?, ?, ?, ?)
		ON CONFLICT(username) DO UPDATE SET name = excluded.name, password_hash = excluded.password_hash, role = excluded.role, disabled = 0
		RETURNING id`, username, name, string(hash), string(role)).Scan(&id)
	if err != nil {
		return 0, err
	}
	// A password reset signs the user out everywhere.
	_, err = s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, id)
	return id, err
}

// Login checks credentials and returns a new session token.
func (s *Store) Login(ctx context.Context, username, password, userAgent string) (string, User, error) {
	var u User
	var hash string
	var role string
	err := s.DB.QueryRowContext(ctx, `SELECT id, username, name, role, password_hash FROM users WHERE username = ? AND disabled = 0`,
		strings.ToLower(strings.TrimSpace(username))).Scan(&u.ID, &u.Username, &u.Name, &role, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return "", User{}, ErrInvalidLogin
	}
	if err != nil {
		return "", User{}, err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return "", User{}, ErrInvalidLogin
	}
	u.Role = Role(role)
	token, err := randomToken()
	if err != nil {
		return "", User{}, err
	}
	exp := time.Now().UTC().Add(s.TTL).Format(time.RFC3339)
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO sessions (id, user_id, expires_at, user_agent) VALUES (?, ?, ?, ?)`,
		hashToken(token), u.ID, exp, truncate(userAgent, 200)); err != nil {
		return "", User{}, err
	}
	return token, u, nil
}

// UserForToken resolves a session token, refreshing last_seen_at.
func (s *Store) UserForToken(ctx context.Context, token string) (User, bool) {
	if token == "" {
		return User{}, false
	}
	var u User
	var role string
	now := time.Now().UTC().Format(time.RFC3339)
	err := s.DB.QueryRowContext(ctx, `
		SELECT u.id, u.username, u.name, u.role FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.id = ? AND s.expires_at > ? AND u.disabled = 0`, hashToken(token), now).Scan(&u.ID, &u.Username, &u.Name, &role)
	if err != nil {
		return User{}, false
	}
	u.Role = Role(role)
	s.DB.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ? WHERE id = ?`, now, hashToken(token))
	return u, true
}

func (s *Store) Logout(ctx context.Context, token string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, hashToken(token))
	return err
}

// PurgeExpired removes sessions past their expiry.
func (s *Store) PurgeExpired(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, time.Now().UTC().Format(time.RFC3339))
	return err
}

func (s *Store) SetCookie(w http.ResponseWriter, token string, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: token, Path: "/", HttpOnly: true, Secure: secure,
		SameSite: http.SameSiteLaxMode, MaxAge: int(s.TTL.Seconds()),
	})
}

func ClearCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: "", Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode, MaxAge: -1})
}

type ctxKey struct{}

func WithUser(ctx context.Context, u User) context.Context {
	return context.WithValue(ctx, ctxKey{}, u)
}

func UserFrom(ctx context.Context) (User, bool) {
	u, ok := ctx.Value(ctxKey{}).(User)
	return u, ok
}

// Require wraps h so only signed-in users with one of roles reach it.
func (s *Store) Require(h http.Handler, roles ...Role) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(CookieName)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "belum login")
			return
		}
		u, ok := s.UserForToken(r.Context(), c.Value)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "sesi berakhir, login lagi")
			return
		}
		if len(roles) > 0 && !hasRole(u.Role, roles) {
			writeErr(w, http.StatusForbidden, "akses ditolak")
			return
		}
		h.ServeHTTP(w, r.WithContext(WithUser(r.Context(), u)))
	})
}

func hasRole(r Role, roles []Role) bool {
	for _, x := range roles {
		if x == r {
			return true
		}
	}
	return false
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	fmt.Fprintf(w, `{"error":%q}`, msg)
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// ChangePassword checks the current password, sets a new one and ends the
// user's other sessions (keepToken stays valid).
func (s *Store) ChangePassword(ctx context.Context, userID int64, current, next, keepToken string) error {
	var hash string
	if err := s.DB.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id = ?`, userID).Scan(&hash); err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(current)) != nil {
		return errors.New("password lama salah")
	}
	if len(next) < 10 {
		return errors.New("password baru minimal 10 karakter")
	}
	nh, err := bcrypt.GenerateFromPassword([]byte(next), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, string(nh), userID); err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND id != ?`, userID, hashToken(keepToken))
	return err
}
