-- Mi Ritmo now supports exactly three catalogs: Brasil (br), México (mx) and
-- Colombia (co). Argentina, Chile and Peru are retired and their data is
-- folded into Colombia — the closest remaining catalog (Spanish language,
-- same Latin-American numbering plan conventions).
--
-- Order matters: users are deduplicated before the country is rewritten,
-- because idx_users_country_phone is UNIQUE over (country_code, phone) and two
-- accounts from different retired countries can collide once they share 'co'.

-- 1. Fold retired users into Colombia, keeping the oldest account when the
--    same phone was already registered under co or another retired country.
UPDATE users u
SET country_code = 'co'
WHERE u.country_code IN ('ar', 'cl', 'pe')
  AND NOT EXISTS (
      SELECT 1 FROM users other
      WHERE other.id <> u.id
        AND other.phone = u.phone
        AND other.phone <> ''
        AND (other.country_code = 'co' OR other.country_code IN ('ar', 'cl', 'pe'))
        AND (
            other.created_at < u.created_at
            OR (other.created_at = u.created_at AND other.id < u.id)
        )
  );

-- Any remaining retired account could not be folded in without breaking the
-- unique (country_code, phone) index: its phone is already owned by a kept
-- account under 'co'. Detach the phone so the account survives without
-- stealing the credential from the active one.
UPDATE users u
SET country_code = 'co',
    phone = NULL
WHERE u.country_code IN ('ar', 'cl', 'pe');

-- 2. Fold retired catalogs into Colombia.
UPDATE songs SET country = 'co' WHERE country IN ('ar', 'cl', 'pe');

INSERT INTO song_countries (song_id, country)
SELECT song_id, 'co' FROM song_countries WHERE country IN ('ar', 'cl', 'pe')
ON CONFLICT DO NOTHING;

DELETE FROM song_countries WHERE country IN ('ar', 'cl', 'pe');

-- 3. Tighten the CHECK constraint to the three supported catalogs.
ALTER TABLE song_countries DROP CONSTRAINT IF EXISTS song_countries_country_check;

ALTER TABLE song_countries
    ADD CONSTRAINT song_countries_country_check
    CHECK (country IN ('br', 'mx', 'co'));
