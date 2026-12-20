package episode

import (
	"regexp"
	"sort"
	"strings"
)

var (
	legacyFinalRe = regexp.MustCompile(`-(final(-r\d+)?|r\d+-final)$`)
	legacyRevRe   = regexp.MustCompile(`-r0*(\d+)$`)
)

// LegacyLabels maps the deliverables/ folders of one legacy episode to
// revision labels: EP016-x → r0001, EP016-x-r0002 → r0002,
// EP016-x-r0003-final → final. Clashes get a numeric suffix.
func LegacyLabels(folders []string) map[string]string {
	sorted := append([]string(nil), folders...)
	sort.Strings(sorted)
	out := map[string]string{}
	used := map[string]int{}
	for _, f := range sorted {
		label := "r0001"
		if legacyFinalRe.MatchString(f) {
			label = "final"
		} else if m := legacyRevRe.FindStringSubmatch(f); m != nil {
			label = "r" + strings.Repeat("0", max(0, 4-len(m[1]))) + m[1]
		}
		used[label]++
		if n := used[label]; n > 1 {
			label = label + "-" + string(rune('0'+n))
		}
		out[f] = label
	}
	return out
}
