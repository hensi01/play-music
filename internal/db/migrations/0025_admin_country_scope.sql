-- Notifications and ads become per-country.
--
-- Ads were one global JSON document in `settings`. They now live in one row per
-- country (`ads_config_br`, `ads_config_mx`, `ads_config_co`). The current value
-- is copied to all three so nothing changes for listeners until an admin edits
-- a country.
--
-- Campaigns and their inbox entries carry the country they target. A campaign
-- created before this migration predates the split, so it becomes 'all' — the
-- value that keeps reaching every country.

ALTER TABLE push_campaigns ADD COLUMN IF NOT EXISTS country TEXT NOT NULL DEFAULT 'all';
ALTER TABLE notification_inbox ADD COLUMN IF NOT EXISTS country TEXT NOT NULL DEFAULT 'all';

-- ADD CONSTRAINT has no IF NOT EXISTS, and the guard must be against this
-- table (tests migrate into a private schema, so the name alone is ambiguous).
DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint
    WHERE conname = 'push_campaigns_country_check'
      AND conrelid = 'push_campaigns'::regclass
  ) THEN
    ALTER TABLE push_campaigns
      ADD CONSTRAINT push_campaigns_country_check
      CHECK (country IN ('all', 'br', 'mx', 'co'));
  END IF;
  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint
    WHERE conname = 'notification_inbox_country_check'
      AND conrelid = 'notification_inbox'::regclass
  ) THEN
    ALTER TABLE notification_inbox
      ADD CONSTRAINT notification_inbox_country_check
      CHECK (country IN ('all', 'br', 'mx', 'co'));
  END IF;
END $$;

-- The inbox is read per country, newest first.
DROP INDEX IF EXISTS notification_inbox_published;
CREATE INDEX IF NOT EXISTS notification_inbox_country_published
  ON notification_inbox (country, published_at DESC, id DESC);

INSERT INTO settings (key, value)
SELECT 'ads_config_' || c.code, s.value
FROM settings s
CROSS JOIN (VALUES ('br'), ('mx'), ('co')) AS c(code)
WHERE s.key = 'ads_config'
ON CONFLICT (key) DO NOTHING;

DELETE FROM settings WHERE key = 'ads_config';
