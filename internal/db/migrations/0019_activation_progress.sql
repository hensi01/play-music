ALTER TABLE users ADD COLUMN activation_song_ids TEXT[] NOT NULL DEFAULT '{}';

-- Keep the qualifying song IDs even if the catalogue later removes a track.
UPDATE users
SET activation_song_ids = ARRAY(
    SELECT DISTINCT song_id
    FROM qualified_listens
    WHERE user_id = users.id
    ORDER BY song_id
    LIMIT 10
)
WHERE EXISTS (SELECT 1 FROM qualified_listens WHERE user_id = users.id);
