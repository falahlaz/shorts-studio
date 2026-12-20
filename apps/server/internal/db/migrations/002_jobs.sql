-- Worker bookkeeping and per-channel Codex working directory.
ALTER TABLE channels ADD COLUMN workdir TEXT;            -- relative to the content root; NULL = root_path
ALTER TABLE jobs ADD COLUMN revision_label TEXT;         -- r0002 or final: where Codex must write
ALTER TABLE jobs ADD COLUMN cancel_requested INTEGER NOT NULL DEFAULT 0;
ALTER TABLE jobs ADD COLUMN heartbeat_at TEXT;
ALTER TABLE jobs ADD COLUMN summary TEXT;                -- Codex's final STUDIO_STATUS message
ALTER TABLE jobs ADD COLUMN requested_by TEXT;
CREATE INDEX jobs_episode ON jobs(episode_id, id DESC);
CREATE INDEX review_notes_rev ON review_notes(revision_id, timecode_ms);
CREATE INDEX revision_prompts_ep ON revision_prompts(episode_id, id DESC);
UPDATE channels SET workdir = 'Randomly Logical/shorts-studio' WHERE slug = 'randomly-logical';
