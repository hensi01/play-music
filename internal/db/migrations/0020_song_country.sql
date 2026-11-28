ALTER TABLE songs ADD COLUMN IF NOT EXISTS country TEXT NOT NULL DEFAULT 'all';
CREATE INDEX IF NOT EXISTS idx_songs_country ON songs (country);
