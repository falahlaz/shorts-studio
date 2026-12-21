-- A job that resumes a Codex run which stopped for the owner's approval.
ALTER TABLE jobs ADD COLUMN continue_of INTEGER REFERENCES jobs(id);
ALTER TABLE jobs ADD COLUMN answer TEXT;                 -- the owner's answer passed to Codex
