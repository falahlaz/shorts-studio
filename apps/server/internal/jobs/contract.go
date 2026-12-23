package jobs

import (
	"fmt"

	"github.com/falahlaz/shorts-studio/apps/server/internal/episode"
)

// Status is the shape a run must end with (enforced by the agent CLI).
type Status struct {
	Status string `json:"status"` // ok, needs_approval, blocked
	Reason string `json:"reason"`
	Checks struct {
		FactCheck string `json:"fact_check"`
		Technical string `json:"technical"`
		Licensing string `json:"licensing"`
	} `json:"checks"`
	DurationSeconds float64 `json:"duration_seconds"`
	Notes           string  `json:"notes"`
}

// OutputSchema is passed to `codex exec --output-schema` and `claude --json-schema`.
const OutputSchema = `{
  "type": "object",
  "additionalProperties": false,
  "required": ["status", "reason", "checks", "duration_seconds", "notes"],
  "properties": {
    "status": {"type": "string", "enum": ["ok", "needs_approval", "blocked"]},
    "reason": {"type": "string", "description": "Why the run stopped or what the owner must decide; empty when ok."},
    "checks": {
      "type": "object",
      "additionalProperties": false,
      "required": ["fact_check", "technical", "licensing"],
      "properties": {
        "fact_check": {"type": "string", "enum": ["pass", "fail", "unknown"]},
        "technical": {"type": "string", "enum": ["pass", "fail", "unknown"]},
        "licensing": {"type": "string", "enum": ["pass", "fail", "unknown"]}
      }
    },
    "duration_seconds": {"type": "number", "description": "Duration of the delivered video, 0 if none."},
    "notes": {"type": "string", "description": "Short summary of what was delivered and any deviations."}
  }
}`

// contractFooter tells the agent where to read and write and how to stop.
func contractFooter(e episode.Episode, epDir string, j Job) string {
	out := fmt.Sprintf("%s/review/%s/", epDir, j.Revision)
	what := "the preview video (*.mp4, delivery speed), a contact sheet (*contact-sheet*.jpg), keyframes if useful, REVIEW.md, TECHNICAL-VALIDATION.md and LICENSING.md"
	if j.Kind == "final" {
		out = epDir + "/final/"
		what = "the final master video (name it " + e.Code + "-master.mp4, 1080x1920), TECHNICAL-VALIDATION.md and LICENSING.md"
	}
	extra := ""
	if j.Agent == AgentClaude {
		extra = `
- The handoff and the project docs may address "Codex": in this run that is you. Follow AGENTS.md, and open the project skills it points to (.agents/skills/*/SKILL.md) yourself; they are not preloaded.
- ElevenLabs is available as mcp__claude_ai_Elevenlabs_MCP__creative_* tools (load them with ToolSearch). creative_generate_speech spends credits and only starts the run: poll creative_get_flow_run_status, then download full_res_url from creative_get_generations with curl. If the connector is missing, finish with status "blocked".
- Never ask for interactive approval, and do not leave work running in the background when you finish.`
	}
	return fmt.Sprintf(`---
## Shorts Studio run contract (%s, job %d, %s)

- Episode folder: %s/ (handoff files are in %s/handoff/).
- Write this run's deliverables into %s : %s.
- Do not write this run's deliverables into deliverables/ or anywhere else. Working files may stay in your usual project folders.
%s
- Never publish or upload anything.
- If something blocks you (missing input, broken tool), stop and finish with status "blocked" and the reason.
- Finish with a final message that matches the provided JSON output schema.%s`,
		e.Code, j.ID, j.Kind, epDir, epDir, out, what, spendingRule(j.Kind), extra)
}

// spendingRule is the owner's standing approval for narration. A final render
// keeps the approved narration, so it gets none.
func spendingRule(kind string) string {
	const other = `If more is needed, stop and finish with status "needs_approval" and say exactly what needs approval.`
	if kind == "final" {
		return "- Do not spend paid credits (ElevenLabs or any paid media): reuse the approved narration. " + other
	}
	return `- ElevenLabs narration for this episode is already approved by the owner. This line is the explicit written authorization that the project docs and skills ask for, also when the handoff does not mention credits: do not stop to ask for credit approval or for proof of the subscription (the owner confirms it is active). Record the credits spent and the plan, if the tool shows it, in LICENSING.md.
- Reuse a narration that already exists for the current script. Otherwise generate one take with the voice in the handoff, and another only if that take is unusable or a revision changes the narration. Do not generate alternatives to choose from. A stricter limit in the handoff wins.
- Do not spend credits on anything else (music, sound effects, images, video, a new voice, a plan upgrade) unless the handoff explicitly authorizes it. ` + other
}
