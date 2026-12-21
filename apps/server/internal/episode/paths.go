package episode

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	codeRe     = regexp.MustCompile(`^EP\d{3}$`)
	slugRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	fileNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,119}$`)
	legacyEPRe = regexp.MustCompile(`^EP(\d{3})`)
)

func publishDir(e Episode) string {
	if e.Legacy {
		return "publish/" + e.Code
	}
	return "publish"
}

// Allowed extensions per kind of write.
var (
	TextExts  = map[string]bool{".md": true, ".txt": true, ".json": true}
	ImageExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".webp": true}
	AssetExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".zip": true, ".md": true, ".txt": true, ".json": true}
)

// ValidFileName checks a bare file name (no directories) against an extension set.
func ValidFileName(name string, exts map[string]bool) error {
	if !fileNameRe.MatchString(name) || strings.Contains(name, "..") {
		return fmt.Errorf("nama file %q tidak valid: pakai huruf, angka, titik, minus, underscore", name)
	}
	if !exts[strings.ToLower(filepath.Ext(name))] {
		keys := make([]string, 0, len(exts))
		for k := range exts {
			keys = append(keys, k)
		}
		return fmt.Errorf("ekstensi %q tidak diizinkan di sini (boleh: %s)", filepath.Ext(name), strings.Join(sortStrings(keys), " "))
	}
	return nil
}

// within joins rel onto base and refuses anything that escapes base.
func within(base, rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) {
		return "", errors.New("path tidak valid")
	}
	p := filepath.Join(base, filepath.FromSlash(rel))
	r, err := filepath.Rel(base, p)
	if err != nil || r == "." || strings.HasPrefix(r, "..") {
		return "", errors.New("path di luar folder episode")
	}
	return p, nil
}

func kindOf(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp4", ".mov", ".webm", ".m4v":
		return "video"
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
		return "image"
	case ".md", ".txt":
		return "text"
	case ".json":
		return "json"
	case ".zip":
		return "archive"
	case ".wav", ".mp3", ".m4a", ".aac":
		return "audio"
	}
	return "other"
}

func sortStrings(s []string) []string {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	return s
}
