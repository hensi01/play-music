package store

import (
	"context"
	"time"
)

// AdStat is the delivery counter of one creative in one country.
type AdStat struct {
	AdID        string
	Impressions int64
	Clicks      int64
}

// RecordAdEvent stores one impression or click of a playback. The primary key
// dedupes (ad, country, type, instance), so the player may retry the same event
// without inflating the counter.
func (s *Store) RecordAdEvent(ctx context.Context, adID, country, eventType, instanceID string) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO ad_events(ad_id, country, event_type, instance_id, created_at)
		 VALUES($1, $2, $3, $4, $5)
		 ON CONFLICT (ad_id, country, event_type, instance_id) DO NOTHING`,
		adID, country, eventType, instanceID, time.Now().UTC())
	return err
}

// AdStats returns per-creative totals for one country. Creatives with no event
// are absent from the slice; callers treat a missing id as zero.
func (s *Store) AdStats(ctx context.Context, country string) ([]AdStat, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT ad_id,
		        COUNT(*) FILTER (WHERE event_type = 'impression'),
		        COUNT(*) FILTER (WHERE event_type = 'click')
		   FROM ad_events
		  WHERE country = $1
		  GROUP BY ad_id`, country)
	if err != nil {
		return nil, err
	}
	return collect(rows, func(row scanner) (AdStat, error) {
		var st AdStat
		err := row.Scan(&st.AdID, &st.Impressions, &st.Clicks)
		return st, err
	})
}
