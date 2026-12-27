package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Only expressions from this table may become SQL. Filter values are bound.
var dimensions = map[string]string{
	"path": "e.url_path", "query": "e.url_query", "title": "e.page_title", "hostname": "e.hostname",
	"referrer": "e.referrer_domain", "domain": "e.referrer_domain", "event": "e.event_name", "tag": "e.tag",
	"utmSource": "e.utm_source", "utmMedium": "e.utm_medium", "utmCampaign": "e.utm_campaign", "utmContent": "e.utm_content", "utmTerm": "e.utm_term",
	"browser": "s.browser", "os": "s.os", "device": "s.device", "screen": "s.screen", "language": "lower(substr(s.language,1,2))",
	"country": "s.country", "region": "s.region", "city": "s.city",
}

type period struct {
	start, end time.Time
	unit, zone string
}

func parsePeriod(q url.Values, now time.Time) (period, error) {
	p := period{now.AddDate(0, 0, -7), now, q.Get("unit"), q.Get("timezone")}
	if p.zone == "" {
		p.zone = "UTC"
	}
	if strings.EqualFold(p.zone, "utc") {
		p.zone = "UTC"
	}
	if _, err := time.LoadLocation(p.zone); err != nil || p.zone == "Local" {
		return p, errors.New("timezone")
	}
	switch p.unit {
	case "":
		p.unit = "day"
	case "minute", "hour", "day", "month", "year":
	default:
		return p, errors.New("unit")
	}
	if q.Has("startAt") || q.Has("endAt") {
		start, e1 := strconv.ParseInt(q.Get("startAt"), 10, 64)
		end, e2 := strconv.ParseInt(q.Get("endAt"), 10, 64)
		if e1 != nil || e2 != nil || start < 0 || end < start || end > 4102444800000 {
			return p, errors.New("date")
		}
		p.start = time.UnixMilli(start)
		p.end = time.UnixMilli(end)
	}
	return p, nil
}
func (p period) previous(compare string) period {
	if compare == "yoy" {
		p.start = p.start.AddDate(-1, 0, 0)
		p.end = p.end.AddDate(-1, 0, 0)
	} else {
		length := p.end.Sub(p.start) + time.Millisecond
		p.end = p.start.Add(-time.Millisecond)
		p.start = p.start.Add(-length)
	}
	return p
}

const activitySQL = `select coalesce(json_agg(t),'[]') from (
 select created_at as "createdAt",url_path as "urlPath",event_name as "eventName",
 referrer_domain as "referrerDomain",browser,os,device,country,city
 from scoped where event_type<>5 order by created_at desc limit 100) t`
const sessionsSQL = `select coalesce(json_agg(t),'[]') from (
 select session_id as id,browser,os,device,country,city,min(created_at) as "firstAt",max(created_at) as "lastAt",
 count(*) filter(where event_type<>2) as views,count(*) filter(where event_type=2) as events
 from scoped where event_type<>5 group by session_id,browser,os,device,country,city
 order by max(created_at) desc limit 100) t`
const performanceSQL = `select json_build_object('samples',count(*),
 'lcp',percentile_cont(0.75) within group(order by lcp),
 'inp',percentile_cont(0.75) within group(order by inp),
 'cls',percentile_cont(0.75) within group(order by cls),
 'fcp',percentile_cont(0.75) within group(order by fcp),
 'ttfb',percentile_cont(0.75) within group(order by ttfb))
 from scoped where event_type=5`

func (db *database) statement(metric, site string, q url.Values, p period) (string, []any, error) {
	args := []any{site, db.timestamp(p.start), db.timestamp(p.end)}
	if metric == "active" {
		return db.jsonSQL(active), args[:2], nil
	}
	if metric == "daterange" {
		return db.query(dateRange, sqliteDateRange), args[:2], nil
	}
	join := metric == "sessions" || metric == "events" || metric == "realtime"
	condition := ""
	if metric == "pageviews" {
		args = append(args, p.unit, p.zone)
	}
	for k, values := range q {
		switch k {
		case "startAt", "endAt", "unit", "timezone", "compare", "type", "limit", "offset":
			continue
		}
		col, ok := dimensions[k]
		if !ok || len(values) != 1 {
			return "", nil, errors.New("unsupported filter")
		}
		join = join || strings.Contains(col, "s.")
		args = append(args, values[0])
		param := fmt.Sprintf("$%d", len(args))
		if k == "browser" {
			col, param = browserSQL(col), browserSQL(param)
		}
		condition += " and " + col + "=" + param
	}
	var body string
	switch metric {
	case "stats":
		body = db.query(stats, sqliteStats)
		if db.compact {
			body = compactStats
		}
	case "pageviews":
		body = db.query(pageviews, sqlitePageviews)
	case "sessions":
		body = db.query(sessionsSQL, sqliteSessions)
	case "realtime", "events":
		body = db.query(activitySQL, sqliteActivity)
	case "performance":
		body = db.query(performanceSQL, sqlitePerformanceSQL)
	case "metrics":
		typ := q.Get("type")
		col, ok := dimensions[typ]
		if !ok {
			return "", nil, errors.New("dimension")
		}
		limit, offset := 100, 0
		var err error
		if q.Has("limit") {
			limit, err = strconv.Atoi(q.Get("limit"))
			if err != nil || limit < 1 || limit > 500 {
				return "", nil, errors.New("limit")
			}
		}
		if q.Has("offset") {
			offset, err = strconv.Atoi(q.Get("offset"))
			if err != nil || offset < 0 || offset > 100000 {
				return "", nil, errors.New("offset")
			}
		}
		join = join || strings.Contains(col, "s.")
		col = strings.NewReplacer("e.", "", "s.", "").Replace(col)
		count, where := "count(distinct session_id)", "event_type not in (2,5)"
		if typ == "event" {
			count = "count(*)"
			where = "event_type=2"
		}
		extra, group := "", "1"
		if typ == "region" || typ == "city" {
			extra = ",country"
			group = "1,3"
		}
		projection := "coalesce(json_agg(t),'[]')"
		if db.sqlite {
			projection = "json_group_array(json_object('x',x,'y',y))"
			if extra != "" {
				projection = "json_group_array(json_object('x',x,'y',y,'country',country))"
			}
		}
		body = fmt.Sprintf(`select %s from (
 select %s x,%s y%s from scoped where %s and %s<>'' group by %s order by 2 desc,1 limit %d offset %d) t`, projection, col, count, extra, where, col, group, limit, offset)
	default:
		return "", nil, errors.New("metric")
	}
	fields, from := "e.*", "website_event e"
	if db.useOverview(metric, q) {
		from = "lite_overview e"
		if q.Get("type") == "browser" && metric == "metrics" {
			fields = "e.session_id,e.event_type," + browserSQL("e.browser") + " as browser"
		}
	} else if join {
		if db.integerIDs && metric == "sessions" {
			fields = "s.public_id as session_id,e.created_at,e.event_type"
		}
		fields += "," + browserSQL("s.browser") + " as browser,s.os,s.device,s.language,s.screen,s.country,s.region,s.city"
		from += " join session s on s.session_id=e.session_id and s.website_id=e.website_id"
	}
	return "with scoped as (select " + fields + " from " + from + " where e.website_id=$1 and e.created_at between $2 and $3" + condition + ") " + body, args, nil
}

func (a *app) analytics(w http.ResponseWriter, r *http.Request, user string) {
	site, metric := r.PathValue("id"), r.PathValue("metric")
	if _, err := uuid.Parse(site); err != nil {
		w.WriteHeader(400)
		return
	}
	var reset *time.Time
	projection := "select reset_at"
	if a.db.integerIDs {
		projection += ",site_key"
	}
	row := a.db.QueryRowContext(r.Context(), projection+owned+" and website_id=$2", user, site)
	var err error
	if a.db.sqlite {
		var raw *string
		dest := []any{&raw}
		if a.db.integerIDs {
			dest = append(dest, &site)
		}
		if err = row.Scan(dest...); err == nil && raw != nil {
			var t time.Time
			t, err = time.Parse(time.RFC3339Nano, *raw)
			reset = &t
		}
	} else {
		err = row.Scan(&reset)
	}
	if err == sql.ErrNoRows {
		w.WriteHeader(404)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	q := r.URL.Query()
	now := time.Now()
	p, err := parsePeriod(q, now)
	if err != nil {
		w.WriteHeader(400)
		return
	}
	switch metric {
	case "active":
		p.start = now.Add(-5 * time.Minute)
	case "daterange":
		p.start = time.UnixMilli(0)
	case "realtime":
		p.start = now.Add(-30 * time.Minute)
		p.end = now
	}
	load := func(period period) json.RawMessage {
		if reset != nil && period.start.Before(*reset) {
			period.start = *reset
		}
		sql, args, e := a.db.statement(metric, site, q, period)
		if e != nil {
			w.WriteHeader(400)
			return nil
		}
		result, e := a.db.report(r.Context(), site, metric, q, period, sql, args)
		if e != nil {
			fail(w, e)
			return nil
		}
		return result
	}
	result := load(p)
	if result == nil {
		return
	}
	if metric == "stats" || metric == "pageviews" && q.Get("compare") != "" {
		previous := p.previous(q.Get("compare"))
		comparison := load(previous)
		if comparison == nil {
			return
		}
		var data map[string]any
		if err = json.Unmarshal(result, &data); err != nil {
			fail(w, err)
			return
		}
		if metric == "stats" {
			data["comparison"] = comparison
		} else {
			var prev map[string]any
			if err = json.Unmarshal(comparison, &prev); err != nil {
				fail(w, err)
				return
			}
			prev["startDate"], prev["endDate"] = previous.start, previous.end
			data["startDate"], data["endDate"], data["compare"] = p.start, p.end, prev
		}
		reply(w, 200, data)
		return
	}
	reply(w, 200, result)
}
