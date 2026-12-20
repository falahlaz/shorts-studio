-- Shorts Studio initial schema. The database stores state and file paths only;
-- file contents live in the episode folders under the content root.

CREATE TABLE users (
  id            INTEGER PRIMARY KEY,
  username      TEXT NOT NULL UNIQUE COLLATE NOCASE,
  name          TEXT NOT NULL,
  email         TEXT,
  password_hash TEXT NOT NULL,
  role          TEXT NOT NULL CHECK (role IN ('owner', 'publisher')),
  created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
  disabled      INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE sessions (
  id           TEXT PRIMARY KEY,            -- sha256 hex of the cookie token
  user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
  last_seen_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
  expires_at   TEXT NOT NULL,
  user_agent   TEXT
);
CREATE INDEX sessions_user ON sessions(user_id);

CREATE TABLE channels (
  id         INTEGER PRIMARY KEY,
  slug       TEXT NOT NULL UNIQUE,
  name       TEXT NOT NULL,
  root_path  TEXT NOT NULL,               -- relative to the content root
  platforms  TEXT NOT NULL DEFAULT '["youtube","tiktok","facebook"]'
);

CREATE TABLE episodes (
  id               INTEGER PRIMARY KEY,
  channel_id       INTEGER NOT NULL REFERENCES channels(id),
  code             TEXT NOT NULL,          -- EP019
  slug             TEXT NOT NULL,
  title            TEXT NOT NULL,
  language         TEXT,
  topic_keys       TEXT NOT NULL DEFAULT '[]',
  stage            TEXT NOT NULL DEFAULT 'handoff' CHECK (stage IN
                     ('handoff','production','review','final_render','final','distribution','published')),
  needs_attention  INTEGER NOT NULL DEFAULT 0,
  attention_reason TEXT,
  dir              TEXT NOT NULL,          -- relative to the content root
  legacy           INTEGER NOT NULL DEFAULT 0,
  created_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
  updated_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
  UNIQUE (channel_id, code)
);

CREATE TABLE revisions (
  id          INTEGER PRIMARY KEY,
  episode_id  INTEGER NOT NULL REFERENCES episodes(id) ON DELETE CASCADE,
  label       TEXT NOT NULL,               -- r0001, final
  kind        TEXT NOT NULL CHECK (kind IN ('review', 'final')),
  dir         TEXT NOT NULL,
  duration_ms INTEGER,
  fact_check  TEXT NOT NULL DEFAULT 'unknown' CHECK (fact_check IN ('pass','fail','unknown')),
  technical   TEXT NOT NULL DEFAULT 'unknown' CHECK (technical IN ('pass','fail','unknown')),
  licensing   TEXT NOT NULL DEFAULT 'unknown' CHECK (licensing IN ('pass','fail','unknown')),
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
  UNIQUE (episode_id, label)
);

CREATE TABLE files (
  id          INTEGER PRIMARY KEY,
  episode_id  INTEGER NOT NULL REFERENCES episodes(id) ON DELETE CASCADE,
  revision_id INTEGER REFERENCES revisions(id) ON DELETE CASCADE,
  area        TEXT NOT NULL CHECK (area IN ('handoff','review','final','publish','other')),
  rel_path    TEXT NOT NULL,               -- relative to the episode dir
  kind        TEXT NOT NULL,               -- video, image, markdown, json, archive, other
  size        INTEGER NOT NULL,
  mtime       TEXT NOT NULL,
  UNIQUE (episode_id, rel_path)
);

CREATE TABLE review_notes (
  id          INTEGER PRIMARY KEY,
  episode_id  INTEGER NOT NULL REFERENCES episodes(id) ON DELETE CASCADE,
  revision_id INTEGER NOT NULL REFERENCES revisions(id) ON DELETE CASCADE,
  timecode_ms INTEGER,
  body        TEXT NOT NULL,
  author_id   INTEGER REFERENCES users(id),
  resolved    INTEGER NOT NULL DEFAULT 0,
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE revision_prompts (
  id               INTEGER PRIMARY KEY,
  episode_id       INTEGER NOT NULL REFERENCES episodes(id) ON DELETE CASCADE,
  base_revision_id INTEGER REFERENCES revisions(id),
  body             TEXT NOT NULL,
  source           TEXT NOT NULL CHECK (source IN ('chatgpt', 'manual')),
  status           TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','queued','run','discarded')),
  created_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE jobs (
  id               INTEGER PRIMARY KEY,
  episode_id       INTEGER NOT NULL REFERENCES episodes(id) ON DELETE CASCADE,
  kind             TEXT NOT NULL CHECK (kind IN ('produce','revise','final')),
  prompt_id        INTEGER REFERENCES revision_prompts(id),
  status           TEXT NOT NULL DEFAULT 'queued' CHECK (status IN
                     ('queued','running','needs_attention','succeeded','failed','cancelled')),
  attention_reason TEXT,
  worker_id        TEXT,
  codex_session    TEXT,
  created_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
  started_at       TEXT,
  finished_at      TEXT,
  exit_code        INTEGER
);
CREATE INDEX jobs_status ON jobs(status, created_at);

CREATE TABLE job_events (
  job_id  INTEGER NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
  seq     INTEGER NOT NULL,
  ts      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
  type    TEXT NOT NULL CHECK (type IN ('log','progress','status')),
  payload TEXT NOT NULL,
  PRIMARY KEY (job_id, seq)
);

CREATE TABLE publish_packages (
  episode_id  INTEGER NOT NULL REFERENCES episodes(id) ON DELETE CASCADE,
  platform    TEXT NOT NULL CHECK (platform IN ('youtube','tiktok','facebook')),
  title       TEXT NOT NULL DEFAULT '',
  description TEXT NOT NULL DEFAULT '',
  hashtags    TEXT NOT NULL DEFAULT '',
  updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
  PRIMARY KEY (episode_id, platform)
);

CREATE TABLE publications (
  episode_id   INTEGER NOT NULL REFERENCES episodes(id) ON DELETE CASCADE,
  platform     TEXT NOT NULL CHECK (platform IN ('youtube','tiktok','facebook')),
  assignee_id  INTEGER REFERENCES users(id),
  status       TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','published','skipped')),
  url          TEXT,
  published_at TEXT,
  published_by INTEGER REFERENCES users(id),
  PRIMARY KEY (episode_id, platform)
);

CREATE TABLE activity (
  id         INTEGER PRIMARY KEY,
  ts         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
  actor      TEXT NOT NULL,               -- user:<id>, chatgpt, codex, system
  episode_id INTEGER REFERENCES episodes(id) ON DELETE SET NULL,
  verb       TEXT NOT NULL,
  detail     TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX activity_ts ON activity(ts DESC);

CREATE TABLE upload_links (
  id         TEXT PRIMARY KEY,            -- sha256 hex of the URL token
  episode_id INTEGER NOT NULL REFERENCES episodes(id) ON DELETE CASCADE,
  filename   TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  used_at    TEXT
);

INSERT INTO channels (slug, name, root_path) VALUES
  ('randomly-logical', 'Randomly Logical', 'Randomly Logical'),
  ('nextlayer', 'NextLayer', 'NextLayer');
