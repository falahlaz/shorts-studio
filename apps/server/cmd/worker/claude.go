package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

// claudeSettings confines shell commands the way Codex's workspace-write
// sandbox does: they may write only to the working directory, the episode
// folder (--add-dir) and /tmp, with network for TTS and asset downloads. A run
// refuses to start if the sandbox is unavailable instead of going without it.
// Chrome needs Unix sockets to render, so those are open, and the sockets that
// would let a command act outside the sandbox (Docker, the user's systemd and
// D-Bus) are hidden. Of the claude.ai connectors only ElevenLabs loads; matching
// by URL is what works for them, a serverName entry blocks them all.
const claudeSettings = `{"allowedMcpServers":[{"serverUrl":"https://api.elevenlabs.io/v1/mcp"}],"sandbox":{"enabled":true,"failIfUnavailable":true,"autoAllowBashIfSandboxed":true,` +
	`"allowUnsandboxedCommands":false,"filesystem":{"allowWrite":["/tmp"],"denyRead":["/run/docker.sock","/run/user"]},` +
	`"network":{"allowedDomains":["*"],"allowAllUnixSockets":true}}}`

// claudeTools is what runs without asking; every other tool that needs approval
// is denied. The ElevenLabs connector has some 200 tools (phone agents, voice
// cloning, billing), so only the ones narration needs are listed.
var claudeTools = strings.Join(append([]string{"Bash", "WebSearch", "WebFetch"}, elevenLabsTools(
	"account_get_usage", "creative_list_voices", "creative_get_model_guide", "creative_get_model_schema",
	"creative_generate_speech", "creative_get_generations", "creative_list_flows", "creative_get_flow",
	"creative_get_flow_node", "creative_run_flow_nodes", "creative_get_flow_run_status", "creative_show_flow_results",
)...), ",")

func elevenLabsTools(names ...string) []string {
	for i, n := range names {
		names[i] = "mcp__claude_ai_Elevenlabs_MCP__" + n
	}
	return names
}

// claudeArgs builds the command line; the prompt comes from stdin. User
// settings are left out so personal hooks, tokens and CLAUDE.md do not reach
// production runs. Anything that would ask for approval is denied.
func claudeArgs(c *claim, epDir, settings string, extra []string) []string {
	args := []string{"-p", "--output-format", "stream-json", "--verbose",
		"--setting-sources", "project,local", "--settings", settings,
		"--permission-mode", "acceptEdits", "--permission-prompts", "none",
		"--add-dir", epDir, "--json-schema", c.OutputSchema}
	if c.ResumeSession != "" {
		args = append(args, "--resume", c.ResumeSession)
	}
	return append(args, extra...)
}

// claudeStream translates `claude -p --output-format stream-json` lines.
type claudeStream struct {
	cmds map[string]string // running Bash calls by tool_use id
}

func (s *claudeStream) line(line []byte) parsed {
	var v struct {
		Type      string `json:"type"`
		Subtype   string `json:"subtype"`
		SessionID string `json:"session_id"`
		Message   struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
		IsError    bool            `json:"is_error"`
		Result     string          `json:"result"`
		Structured json.RawMessage `json:"structured_output"`
		ToolName   string          `json:"tool_name"`
	}
	if json.Unmarshal(line, &v) != nil {
		return parsed{events: []event{*mk("log", "raw", string(line))}}
	}
	p := parsed{session: v.SessionID}
	add := func(e *event) { p.events = append(p.events, *e) }
	switch v.Type {
	case "system":
		switch v.Subtype {
		case "init":
			add(mk("status", "session", v.SessionID))
			add(mk("progress", "turn", "Claude mulai bekerja"))
		case "permission_denied":
			add(mk("log", "error", "Ditolak (butuh izin): "+v.ToolName))
		}
	case "assistant", "user":
		var blocks []struct {
			Type      string          `json:"type"`
			Text      string          `json:"text"`
			Thinking  string          `json:"thinking"`
			ID        string          `json:"id"`
			Name      string          `json:"name"`
			Input     map[string]any  `json:"input"`
			ToolUseID string          `json:"tool_use_id"`
			Content   json.RawMessage `json:"content"`
			IsError   bool            `json:"is_error"`
		}
		json.Unmarshal(v.Message.Content, &blocks) // plain-string content has no blocks
		for _, b := range blocks {
			switch {
			case b.Type == "text" && v.Type == "assistant" && b.Text != "":
				add(mk("log", "message", b.Text))
			case b.Type == "thinking" && b.Thinking != "":
				add(mk("progress", "thinking", b.Thinking))
			case b.Type == "tool_use":
				if e := s.toolUse(b.ID, b.Name, b.Input); e != nil {
					add(e)
				}
			case b.Type == "tool_result":
				cmd, isCmd := s.cmds[b.ToolUseID]
				delete(s.cmds, b.ToolUseID)
				switch out := resultText(b.Content); {
				case isCmd && b.IsError:
					add(mk("log", "command", "$ "+cmd+" (gagal)\n"+tail(out, 1500)))
				case isCmd:
					add(mk("log", "command", "$ "+cmd+"\n"+tail(out, 1500)))
				case b.IsError:
					add(mk("log", "error", tail(out, 800)))
				}
			}
		}
	case "result":
		if len(v.Structured) > 0 && string(v.Structured) != "null" {
			p.final = v.Structured
		}
		if v.IsError || v.Subtype != "success" {
			p.err = strings.TrimSpace(v.Subtype + ": " + v.Result)
			if v.Subtype == "success" { // API errors such as a usage limit
				p.err = v.Result
			}
			add(mk("status", "error", p.err))
		} else {
			add(mk("status", "turn", "Putaran selesai"))
		}
	}
	return p
}

func (s *claudeStream) toolUse(id, name string, in map[string]any) *event {
	str := func(k string) string { v, _ := in[k].(string); return v }
	switch name {
	case "Bash":
		if s.cmds == nil {
			s.cmds = map[string]string{}
		}
		s.cmds[id] = str("command")
		return mk("progress", "command", "$ "+str("command"))
	case "Write", "Edit", "NotebookEdit":
		return mk("log", "files", "Ubah file: "+str("file_path")+str("notebook_path"))
	case "Read":
		return mk("progress", "files", "Baca file: "+str("file_path"))
	case "StructuredOutput":
		return nil // the final status; reported through the result line
	}
	b, _ := json.Marshal(in)
	return mk("log", "tool", fmt.Sprintf("%s %s", name, tail(string(b), 800)))
}

// resultText flattens tool output, which is a string or a list of blocks.
func resultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Text string `json:"text"`
	}
	json.Unmarshal(raw, &blocks)
	var out []string
	for _, b := range blocks {
		if b.Text != "" {
			out = append(out, b.Text)
		}
	}
	return strings.Join(out, "\n")
}
