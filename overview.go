package main

import (
	"context"
	"net/url"
	"sync"
	"time"
)

// Cache complete results only. Boundaries are the actual first and last
// included timestamps, so moving endAt doesn't needlessly evict a result.
type reportKey struct {
	site, query, first, last, unit, zone string
	revision                             int64
}
type reportCache struct {
	sync.Mutex
	values map[reportKey][]byte
}

func (db *database) report(ctx context.Context, site, metric string, q url.Values, p period, query string, args []any) ([]byte, error) {
	var result []byte
	fast := db.useOverview(metric, q)
	if !fast || p.end.Sub(p.start) < 24*time.Hour {
		err := db.QueryRowContext(ctx, query, args...).Scan(&result)
		return result, err
	}
	key := reportKey{site: site, query: query, unit: p.unit, zone: p.zone}
	err := db.QueryRowContext(ctx, `select revision,
 coalesce((select created_at from lite_overview where website_id=?1 and created_at between ?2 and ?3 order by created_at limit 1),''),
 coalesce((select created_at from lite_overview where website_id=?1 and created_at between ?2 and ?3 order by created_at desc limit 1),'')
 from lite_revision`, args[:3]...).Scan(&key.revision, &key.first, &key.last)
	if err != nil {
		return nil, err
	}
	db.cache.Lock()
	result = db.cache.values[key]
	db.cache.Unlock()
	if result != nil {
		return result, nil
	}
	if err = db.QueryRowContext(ctx, query, args...).Scan(&result); err != nil {
		return nil, err
	}
	if len(result) <= 65536 {
		db.cache.Lock()
		if db.cache.values == nil || len(db.cache.values) >= 64 {
			db.cache.values = make(map[reportKey][]byte)
		}
		db.cache.values[key] = result
		db.cache.Unlock()
	}
	return result, nil
}

func (db *database) useOverview(metric string, q url.Values) bool {
	if !db.overview {
		return false
	}
	for k := range q {
		if _, ok := dimensions[k]; ok {
			return false
		}
	}
	if metric == "metrics" {
		switch q.Get("type") {
		case "browser", "country", "path", "referrer":
			return true
		}
	}
	return metric == "stats" || metric == "pageviews"
}
