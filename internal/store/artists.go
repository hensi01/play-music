package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"play-music/internal/model"
)

func artistColsFor(param string) string {
	cf := songCountryClause(param)
	return `
	a.id, a.name,
	(SELECT count(*)::int FROM albums al WHERE al.artist_id=a.id AND (` + param + ` = '' OR EXISTS (SELECT 1 FROM songs s WHERE s.album_id=al.id AND ` + cf + `))) AS album_count,
	(SELECT count(*)::int FROM songs s WHERE s.artist_id=a.id AND ` + cf + `) AS song_count`
}

func scanArtist(row scanner) (*model.Artist, error) {
	var a model.Artist
	err := row.Scan(&a.ID, &a.Name, &a.AlbumCount, &a.SongCount)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func collectArtists(rows pgx.Rows) ([]model.Artist, error) {
	artists, err := collect(rows, scanArtist)
	if err != nil {
		return nil, err
	}
	out := make([]model.Artist, len(artists))
	for i := range artists {
		out[i] = *artists[i]
	}
	return out, nil
}

func (s *Store) GetOrCreateArtist(ctx context.Context, name string) (string, error) {
	if name == "" {
		name = UnknownArtist
	}
	id := NewID()
	err := s.pool.QueryRow(ctx, `
		INSERT INTO artists (id, name, created_at)
		VALUES ($1, $2, now())
		ON CONFLICT (lower(name)) DO NOTHING
		RETURNING id`, id, name).Scan(&id)
	if err == nil {
		return id, nil
	}
	err = s.pool.QueryRow(ctx,
		"SELECT id FROM artists WHERE lower(name)=lower($1) LIMIT 1", name).Scan(&id)
	return id, err
}

func (s *Store) GetArtists(ctx context.Context) ([]model.Artist, error) {
	return s.getArtists(ctx, false)
}

func (s *Store) GetAdminArtists(ctx context.Context) ([]model.Artist, error) {
	return s.getArtists(ctx, true)
}

func (s *Store) getArtists(ctx context.Context, includeEmpty bool) ([]model.Artist, error) {
	rows, err := s.pool.Query(ctx, "SELECT "+artistColsFor("$1")+` FROM artists a
		WHERE $2 OR EXISTS (SELECT 1 FROM songs s WHERE s.artist_id=a.id AND `+songCountryClause("$1")+`)
		ORDER BY a.name COLLATE "C" ASC, a.id`, CountryFromContext(ctx), includeEmpty)
	if err != nil {
		return nil, err
	}
	return collectArtists(rows)
}

func (s *Store) ArtistSongIDs(ctx context.Context, id string) ([]string, error) {
	rows, err := s.pool.Query(ctx, "SELECT id FROM songs WHERE artist_id=$1 ORDER BY id", id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (s *Store) DeleteArtist(ctx context.Context, id string) ([]string, error) {
	var albumIDs []string
	err := dbTx(ctx, s, func(q queryer) error {
		// Prevent new song references between the final check and artist deletion.
		var artistID string
		err := q.QueryRow(ctx, "SELECT id FROM artists WHERE id=$1 FOR UPDATE", id).Scan(&artistID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var hasSongs bool
		if err := q.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM songs WHERE artist_id=$1)", id).Scan(&hasSongs); err != nil {
			return err
		}
		if hasSongs {
			return ErrStale
		}

		rows, err := q.Query(ctx, "SELECT id FROM albums WHERE artist_id=$1 ORDER BY id FOR UPDATE", id)
		if err != nil {
			return err
		}
		albumIDs, err = pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		rows, err = q.Query(ctx, `DELETE FROM albums a WHERE a.id=ANY($1)
			AND NOT EXISTS (SELECT 1 FROM songs s WHERE s.album_id=a.id) RETURNING a.id`, albumIDs)
		if err != nil {
			return err
		}
		deletedAlbumIDs, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if _, err := q.Exec(ctx, "UPDATE albums SET artist_id=NULL WHERE id=ANY($1)", albumIDs); err != nil {
			return err
		}
		if _, err := q.Exec(ctx, `DELETE FROM artworks
			WHERE (entity_type=$1 AND entity_id=$2) OR (entity_type=$3 AND entity_id=ANY($4))`,
			EntityArtist, id, EntityAlbum, deletedAlbumIDs); err != nil {
			return err
		}
		if _, err := q.Exec(ctx, `DELETE FROM user_likes
			WHERE (entity_type=$1 AND entity_id=$2) OR (entity_type=$3 AND entity_id=ANY($4))`,
			EntityArtist, id, EntityAlbum, deletedAlbumIDs); err != nil {
			return err
		}
		_, err = q.Exec(ctx, "DELETE FROM artists WHERE id=$1", id)
		return err
	})
	return albumIDs, err
}

func (s *Store) GetArtist(ctx context.Context, id string) (*model.Artist, error) {
	artist, err := scanArtist(s.pool.QueryRow(ctx,
		"SELECT "+artistColsFor("$2")+` FROM artists a
		WHERE a.id=$1 AND ($2 = '' OR EXISTS (SELECT 1 FROM songs s WHERE s.artist_id=a.id AND `+songCountryClause("$2")+`))`,
		id, CountryFromContext(ctx)))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return artist, err
}

func (s *Store) SearchArtists(ctx context.Context, q string, limit int) ([]model.Artist, error) {
	rows, err := s.pool.Query(ctx, "SELECT "+artistColsFor("$3")+` FROM artists a
		WHERE unaccent(a.name) ILIKE unaccent($1) ESCAPE '\'
		  AND ($3 = '' OR EXISTS (SELECT 1 FROM songs s WHERE s.artist_id=a.id AND `+songCountryClause("$3")+`))
		ORDER BY a.name LIMIT $2`, likePattern(q), limit, CountryFromContext(ctx))
	if err != nil {
		return nil, err
	}
	return collectArtists(rows)
}

func (s *Store) ApplyArtistLikes(ctx context.Context, userID string, artists []model.Artist) error {
	liked, err := s.likedEntityIDs(ctx, userID, EntityArtist, idsOf(artists, func(a model.Artist) string { return a.ID }))
	if err != nil {
		return err
	}
	for i := range artists {
		artists[i].Liked = liked[artists[i].ID]
	}
	return nil
}
