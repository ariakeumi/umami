create table "user" (
 user_id text primary key, username text not null unique, password text not null,
 role text not null, two_factor_required integer not null default 0,
 updated_at text default current_timestamp, deleted_at text
);
create table app_setting (key text primary key, value text not null);
create table website (
 site_key integer primary key, website_id text not null unique, user_id text references "user", created_by text,
 name text not null, domain text, team_id text, reset_at text, deleted_at text,
 updated_at text default current_timestamp
);
create index website_owner on website(user_id);
create table session (
 session_id integer primary key, public_id blob not null unique check(typeof(public_id)='blob' and length(public_id)=16), website_id integer not null references website(site_key),
 browser text, os text, device text, screen text, language text, country text,
 region text, city text, distinct_id text,
 created_at integer not null default (cast(round(unixepoch('subsec')*1000) as integer)) check(typeof(created_at)='integer')
);
create index session_site on session(website_id,created_at);
create table visit (visit_id integer primary key, public_id blob not null unique check(typeof(public_id)='blob' and length(public_id)=16));
create table website_event (
 event_id integer primary key, website_id integer not null references website(site_key),
 session_id integer not null references session, visit_id integer not null references visit, event_type integer not null,
 url_path text, url_query text, page_title text, hostname text, referrer_domain text,
 referrer_path text, referrer_query text, event_name text, tag text,
 lcp real, inp real, cls real, fcp real, ttfb real,
 utm_source text, utm_medium text, utm_campaign text, utm_content text, utm_term text,
 gclid text, fbclid text, msclkid text, ttclid text, li_fat_id text, twclid text,
 created_at integer not null default (cast(round(unixepoch('subsec')*1000) as integer)) check(typeof(created_at)='integer')
);
create index event_site on website_event(website_id,created_at);
create index event_session on website_event(session_id);
create table event_data (
 event_data_id text primary key, website_id integer not null references website(site_key),
 website_event_id integer not null references website_event, data_key text not null,
 string_value text, number_value real, date_value text, data_type integer not null
);
create index data_event on event_data(website_event_id);
create table session_data (
 session_data_id text primary key, website_id integer not null references website(site_key),
 session_id integer not null references session, data_key text not null,
 string_value text, number_value real, date_value text, data_type integer not null,
 distinct_id text, created_at integer not null default (cast(round(unixepoch('subsec')*1000) as integer)) check(typeof(created_at)='integer'),
 unique(session_id,data_key)
);
create index data_site on session_data(website_id,created_at);
create table session_link (
 website_id integer not null references website(site_key), session_id integer not null references session on delete cascade,
 distinct_id text not null, created_at integer not null default (cast(round(unixepoch('subsec')*1000) as integer)) check(typeof(created_at)='integer'),
 primary key(session_id,distinct_id)
);
create index link_site on session_link(website_id,created_at);
pragma user_version=3;
