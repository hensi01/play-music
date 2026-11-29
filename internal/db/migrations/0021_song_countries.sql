CREATE TABLE IF NOT EXISTS song_countries (
    song_id TEXT NOT NULL REFERENCES songs(id) ON DELETE CASCADE,
    country TEXT NOT NULL CHECK (country IN ('br', 'mx', 'co', 'ar', 'cl', 'pe')),
    PRIMARY KEY (song_id, country)
);

CREATE INDEX IF NOT EXISTS idx_song_countries_country_song
    ON song_countries (country, song_id);

INSERT INTO song_countries (song_id, country)
SELECT id, country
FROM songs
WHERE country IN ('br', 'mx', 'co', 'ar', 'cl', 'pe')
ON CONFLICT DO NOTHING;
