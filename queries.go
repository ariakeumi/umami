package main

const active = `
select json_build_object('visitors',count(distinct session_id))
from website_event where website_id=$1 and created_at >= $2`

const dateRange = `
select json_build_object(
 'startDate',to_char(min(created_at) at time zone 'UTC','YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'),
 'endDate',to_char(max(created_at) at time zone 'UTC','YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'))
from website_event where website_id=$1 and created_at >= $2`

// Preserve the original visit duration and bounce rules. Custom events extend
// a visit, but a custom event alone does not create a pageview.
const stats = `
, visits as (
 select session_id,visit_id,count(*) filter(where event_type<>2) as views,
        bool_or(event_type=2) as custom,
        floor(extract(epoch from max(created_at)-min(created_at))) as duration
 from scoped
 where event_type<>5
 group by session_id,visit_id
 having count(*) filter(where event_type<>2)>0
)
select json_build_object(
 'pageviews',coalesce(sum(views),0),
 'visitors',count(distinct session_id),
 'visits',count(distinct visit_id),
 'bounces',count(*) filter(where views=1 and not custom),
 'totaltime',coalesce(sum(duration),0))
from visits`

// Bucket in local wall time. The UI expects the same literal Z suffix as Prisma.
const pageviews = `
, buckets as (
 select date_trunc($4,created_at at time zone $5::text) as bucket,
        count(*) as views,count(distinct session_id) as visitors
 from scoped
 where event_type not in (2,5)
 group by 1
), points as (
 select to_char(bucket,'YYYY-MM-DD"T"HH24:MI:SS"Z"') as x,views,visitors from buckets
)
select json_build_object(
 'pageviews',coalesce(json_agg(json_build_object('x',x,'y',views) order by x),'[]'),
 'sessions',coalesce(json_agg(json_build_object('x',x,'y',visitors) order by x),'[]'))
from points`
