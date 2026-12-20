package episode

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"
)

var ErrUploadLink = errors.New("link upload tidak valid, sudah dipakai, atau kedaluwarsa")

// CreateUploadLink returns a one-time token for uploading name into the episode.
// Thumbnails go to publish/, everything else to handoff/.
func (s *Service) CreateUploadLink(ctx context.Context, e Episode, name string, ttl time.Duration) (string, error) {
	if err := ValidFileName(name, AssetExts); err != nil {
		return "", err
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	_, err := s.DB.ExecContext(ctx, `INSERT INTO upload_links (id, episode_id, filename, expires_at) VALUES (?, ?, ?, ?)`,
		HashUpload(token), e.ID, name, time.Now().UTC().Add(ttl).Format(time.RFC3339))
	return token, err
}

// ConsumeUploadLink marks the link used and returns its episode and file name.
func (s *Service) ConsumeUploadLink(ctx context.Context, token string) (Episode, string, error) {
	var id int64
	var name string
	err := s.DB.QueryRowContext(ctx, `UPDATE upload_links SET used_at = ? WHERE id = ? AND used_at IS NULL AND expires_at > ?
		RETURNING episode_id, filename`, now(), HashUpload(token), time.Now().UTC().Format(time.RFC3339)).Scan(&id, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return Episode{}, "", ErrUploadLink
	}
	if err != nil {
		return Episode{}, "", err
	}
	e, err := s.GetByID(ctx, id)
	return e, name, err
}

// AreaFor picks the folder for an uploaded or image file.
func AreaFor(name string) string {
	if len(name) >= 10 && name[:10] == "thumbnail." {
		return "publish"
	}
	return "handoff"
}

func HashUpload(t string) string {
	h := sha256.Sum256([]byte("upload:" + t))
	return hex.EncodeToString(h[:])
}
