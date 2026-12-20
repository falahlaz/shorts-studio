package episode

import (
	"sort"
	"strings"
)

// Media points at the files the UI plays or shows for one revision.
type Media struct {
	Revision     string   `json:"revision"`
	Video        string   `json:"video,omitempty"`
	ContactSheet string   `json:"contact_sheet,omitempty"`
	Images       []string `json:"images"`
	Reports      []string `json:"reports"`
	Archive      string   `json:"archive,omitempty"`
}

// MediaFor picks the video, contact sheet and reports for revision ("final",
// "r0001", or "" for loose files such as legacy deliverables).
func MediaFor(files []File, revision string) Media {
	m := Media{Revision: revision, Images: []string{}, Reports: []string{}}
	var videos []File
	for _, f := range files {
		if f.Revision != revision || (revision == "" && f.Area != "other") {
			continue
		}
		name := strings.ToLower(f.RelPath)
		switch {
		case f.Kind == "video":
			videos = append(videos, f)
		case f.Kind == "image" && strings.Contains(name, "contact-sheet") && m.ContactSheet == "":
			m.ContactSheet = f.RelPath
		case f.Kind == "image" && strings.Count(f.RelPath, "/") <= 2:
			m.Images = append(m.Images, f.RelPath)
		case f.Kind == "text" && strings.HasSuffix(name, ".md") && strings.Count(f.RelPath, "/") <= 2:
			m.Reports = append(m.Reports, f.RelPath)
		case f.Kind == "archive" && m.Archive == "":
			m.Archive = f.RelPath
		}
	}
	// Prefer a file called master/final, otherwise the largest video.
	sort.SliceStable(videos, func(i, j int) bool {
		si, sj := videoScore(videos[i]), videoScore(videos[j])
		if si != sj {
			return si > sj
		}
		return videos[i].Size > videos[j].Size
	})
	if len(videos) > 0 {
		m.Video = videos[0].RelPath
	}
	sort.Strings(m.Reports)
	return m
}

func videoScore(f File) int {
	n := strings.ToLower(f.RelPath)
	switch {
	case strings.Contains(n, "master"):
		return 3
	case strings.Contains(n, "final"):
		return 2
	case strings.Contains(n, "preview"):
		return 1
	}
	return 0
}

// LatestReview returns the highest rNNNN label, or "".
func LatestReview(revs []Revision) string {
	last := ""
	for _, r := range revs {
		if r.Kind == "review" && r.Label > last {
			last = r.Label
		}
	}
	return last
}
