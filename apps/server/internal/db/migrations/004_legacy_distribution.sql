-- These Randomly Logical episodes are already on YouTube and still need
-- distribution to TikTok and Facebook. The original upload dates are unknown.
WITH platforms(platform, status, role) AS (
  VALUES ('youtube', 'published', 'owner'),
         ('tiktok', 'pending', 'publisher'),
         ('facebook', 'pending', 'publisher')
)
INSERT INTO publications (episode_id, platform, status, assignee_id)
SELECT e.id, p.platform, p.status,
       (SELECT id FROM users WHERE role = p.role AND disabled = 0 ORDER BY id LIMIT 1)
FROM episodes e
JOIN channels c ON c.id = e.channel_id
CROSS JOIN platforms p
WHERE c.slug = 'randomly-logical'
  AND e.code IN ('EP016', 'EP017', 'EP018', 'EP019')
  AND e.legacy = 1
  AND e.stage IN ('published', 'distribution')
ON CONFLICT (episode_id, platform) DO NOTHING;

UPDATE episodes
SET stage = 'distribution', updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE channel_id = (SELECT id FROM channels WHERE slug = 'randomly-logical')
  AND code IN ('EP016', 'EP017', 'EP018', 'EP019')
  AND legacy = 1
  AND stage = 'published'
  AND EXISTS (SELECT 1 FROM publications WHERE episode_id = episodes.id AND status = 'pending');
