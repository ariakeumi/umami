package main

import (
	"database/sql/driver"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"modernc.org/sqlite"
)

func init() {
	// Format only the final API rows, keeping filters and grouping on native keys.
	sqlite.MustRegisterDeterministicScalarFunction("lite_iso", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if ms, ok := args[0].(int64); ok {
			return time.UnixMilli(ms).UTC().Format(sqliteTime), nil
		}
		return args[0], nil
	})
	sqlite.MustRegisterDeterministicScalarFunction("lite_uuid", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if b, ok := args[0].([]byte); ok {
			u, err := uuid.FromBytes(b)
			return u.String(), err
		}
		return args[0], nil
	})
	sqlite.MustRegisterDeterministicScalarFunction("initcap", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if args[0] == nil {
			return nil, nil
		}
		return cases.Title(language.Und).String(args[0].(string)), nil
	})
	sqlite.MustRegisterDeterministicScalarFunction("lite_bucket", 3, sqliteBucket)
}

var bucketFormats = map[string]string{
	"minute": "2006-01-02T15:04:00Z", "hour": "2006-01-02T15:00:00Z",
	"day": "2006-01-02T00:00:00Z", "month": "2006-01-01T00:00:00Z", "year": "2006-01-01T00:00:00Z",
}

// Cache one location to avoid reading zoneinfo for each event.
var lastZone atomic.Pointer[time.Location]

func sqliteBucket(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
	var t time.Time
	var err error
	switch v := args[0].(type) {
	case int64:
		t = time.UnixMilli(v)
	case string:
		t, err = time.Parse(time.RFC3339Nano, v)
	default:
		return nil, fmt.Errorf("invalid bucket timestamp %T", v)
	}
	if err != nil {
		return nil, err
	}
	name := args[2].(string)
	zone := lastZone.Load()
	if zone == nil || zone.String() != name {
		zone, err = time.LoadLocation(name)
		if err != nil {
			return nil, err
		}
		lastZone.Store(zone)
	}
	return t.In(zone).Format(bucketFormats[args[1].(string)]), nil
}

const sqliteDateRange = `select json_object(
 'startDate',(select lite_iso(min(created_at)) from website_event where website_id=?1 and created_at >= ?2),
 'endDate',(select lite_iso(max(created_at)) from website_event where website_id=?1 and created_at >= ?2))`

const sqliteStats = sqliteStatsPrefix + "(round(unixepoch(max(created_at),'subsec')*1000)-round(unixepoch(min(created_at),'subsec')*1000))" + sqliteStatsSuffix
const compactStats = sqliteStatsPrefix + "(max(created_at)-min(created_at))" + sqliteStatsSuffix
const sqliteStatsPrefix = `, visits as (
 select session_id,visit_id,count(*) filter(where event_type<>2) as views,
 max(event_type=2) as custom,
 `
const sqliteStatsSuffix = ` as ms
 from scoped where event_type<>5 group by session_id,visit_id
 having count(*) filter(where event_type<>2)>0)
 select json_object('pageviews',coalesce(sum(views),0),'visitors',count(distinct session_id),
 'visits',count(distinct visit_id),'bounces',count(*) filter(where views=1 and not custom),
 'totaltime',coalesce(sum(cast(ms as integer)/1000),0)) from visits`

const sqlitePageviews = `, points as (
 select lite_bucket(created_at,$4,$5) x,count(*) as views,count(distinct session_id) as visitors
 from scoped where event_type not in (2,5) group by 1)
 select json_object(
 'pageviews',json_group_array(json_object('x',x,'y',views) order by x),
 'sessions',json_group_array(json_object('x',x,'y',visitors) order by x)) from points`

const sqliteActivity = `select json_group_array(json_object('createdAt',lite_iso(created_at),'urlPath',url_path,
 'eventName',event_name,'referrerDomain',referrer_domain,'browser',browser,'os',os,
 'device',device,'country',country,'city',city))
 from (select * from scoped where event_type<>5 order by created_at desc limit 100)`

const sqliteSessions = `select json_group_array(json_object('id',lite_uuid(session_id),'browser',browser,'os',os,
 'device',device,'country',country,'city',city,'firstAt',lite_iso(firstAt),'lastAt',lite_iso(lastAt),'views',views,'events',events))
 from (select session_id,browser,os,device,country,city,min(created_at) firstAt,max(created_at) lastAt,
 count(*) filter(where event_type<>2) views,count(*) filter(where event_type=2) events
 from scoped where event_type<>5 group by session_id,browser,os,device,country,city
 order by max(created_at) desc limit 100)`

// Interpolate between the two nearest ranks, ignoring nulls per measurement.
var sqlitePerformanceSQL = sqlitePerformance()

func sqlitePerformance() string {
	var q strings.Builder
	q.WriteString(`, samples as (select lcp,inp,cls,fcp,ttfb from scoped where event_type=5)
 select json_object('samples',count(*)`)
	for _, field := range []string{"lcp", "inp", "cls", "fcp", "ttfb"} {
		fmt.Fprintf(&q, `,'%[1]s',(select sum(v*(1-abs(i-p))) from (
 select %[1]s v,row_number() over(order by %[1]s)-1 i,0.75*(count(*) over()-1) p
 from samples where %[1]s is not null) where abs(i-p)<1)`, field)
	}
	return q.String() + ") from samples"
}
