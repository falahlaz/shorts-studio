package jobs

import (
	"strings"
	"testing"

	"github.com/falahlaz/shorts-studio/apps/server/internal/episode"
)

func TestNarrationIsPreapproved(t *testing.T) {
	const approved = "already approved by the owner"
	for _, agent := range []string{AgentCodex, AgentClaude} {
		for kind, want := range map[string]bool{"produce": true, "revise": true, "final": false} {
			got := contractFooter(episode.Episode{Code: "EP034"}, "episodes/EP034-x", Job{ID: 7, Kind: kind, Agent: agent, Revision: "r0001"})
			if strings.Contains(got, approved) != want {
				t.Errorf("%s %s: narration approved = %v, want %v", agent, kind, !want, want)
			}
			if strings.Contains(got, "%!") || !strings.Contains(got, `"needs_approval"`) || !strings.Contains(got, "Never publish") {
				t.Errorf("%s %s: broken footer:\n%s", agent, kind, got)
			}
		}
	}
}
