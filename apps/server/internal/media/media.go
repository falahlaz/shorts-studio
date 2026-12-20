// Package media makes poster frames for videos with ffmpeg, cached on disk.
package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

type Service struct {
	CacheDir string
	mu       sync.Mutex // one ffmpeg at a time keeps the box responsive
}

// Poster returns the path of a JPEG frame taken 1s into the video.
func (s *Service) Poster(ctx context.Context, video string) (string, error) {
	st, err := os.Stat(video)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%d", video, st.Size(), st.ModTime().UnixNano())))
	out := filepath.Join(s.CacheDir, "posters", hex.EncodeToString(h[:12])+".jpg")
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	os.MkdirAll(filepath.Dir(out), 0o755)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	tmp := out + ".tmp.jpg"
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-loglevel", "error", "-y", "-ss", "1", "-i", video,
		"-frames:v", "1", "-vf", "scale=540:-2", "-q:v", "4", tmp)
	if b, err := cmd.CombinedOutput(); err != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("ffmpeg: %v: %s", err, b)
	}
	return out, os.Rename(tmp, out)
}
