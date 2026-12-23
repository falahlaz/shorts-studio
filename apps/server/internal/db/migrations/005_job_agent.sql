-- Which coding agent runs the job. jobs.codex_session holds that agent's
-- session id, whichever agent it is.
ALTER TABLE jobs ADD COLUMN agent TEXT NOT NULL DEFAULT 'codex' CHECK (agent IN ('codex','claude'));
