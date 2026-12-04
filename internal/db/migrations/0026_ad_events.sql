-- Ad impressions and clicks, recorded locally so the admin screen can show
-- whether a creative is actually running.
--
-- The partner (ads.nuvexaia.online) already counts these in its own `events`
-- table, but that panel belongs to the advertiser. The Mi Ritmo admin needs to
-- see delivery for the catalog they configured, without leaving the app.
--
-- One row per (ad, country, type, instance). `instance_id` is the per-playback
-- identifier the player generates, so replaying the same creative counts again
-- while a retry inside the same overlay does not. The primary key enforces the
-- dedupe, matching the partner's ON CONFLICT behaviour.

CREATE TABLE IF NOT EXISTS ad_events (
  ad_id       TEXT NOT NULL,
  country     TEXT NOT NULL CHECK (country IN ('br', 'mx', 'co')),
  event_type  TEXT NOT NULL CHECK (event_type IN ('impression', 'click')),
  instance_id TEXT NOT NULL,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (ad_id, country, event_type, instance_id)
);

-- The admin screen reads totals per ad and per country, newest first.
CREATE INDEX IF NOT EXISTS ad_events_country_created
  ON ad_events (country, created_at DESC);
