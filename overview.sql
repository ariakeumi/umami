-- Optional SQLite acceleration for unfiltered overview queries.
-- Run inside one transaction before enabling the new binary.
create table lite_overview (
 website_id integer not null, created_at integer not null, event_id integer not null,
 session_id integer not null, visit_id integer not null, event_type integer not null,
 url_path text, referrer_domain text, browser text, country text,
 primary key(website_id,created_at,event_id)
) without rowid;
create view lite_overview_source as
 select e.website_id,e.created_at,e.event_id,e.session_id,e.visit_id,e.event_type,
 e.url_path,e.referrer_domain,s.browser,s.country
 from website_event e join session s on s.session_id=e.session_id and s.website_id=e.website_id;
insert into lite_overview select * from lite_overview_source order by website_id,created_at,event_id;
create trigger lite_add after insert on website_event begin
 insert into lite_overview select * from lite_overview_source where event_id=new.event_id;
end;
create trigger lite_remove after delete on website_event begin
 delete from lite_overview where website_id=old.website_id and created_at=old.created_at and event_id=old.event_id;
end;
create trigger lite_change after update on website_event begin
 delete from lite_overview where website_id=old.website_id and created_at=old.created_at and event_id=old.event_id;
 insert into lite_overview select * from lite_overview_source where event_id=new.event_id;
end;
create trigger lite_session_change after update of browser,country on session begin
 update lite_overview set browser=new.browser,country=new.country
 where website_id=new.website_id and session_id=new.session_id;
end;
create table lite_revision (revision integer not null);
insert into lite_revision values(1);
create trigger lite_insert_rev after insert on lite_overview
-- Appends change the last timestamp only for periods that include them.
-- Backfills and equal timestamps must also invalidate earlier ranges.
when exists(select 1 from lite_overview where website_id=new.website_id
 and created_at>=new.created_at and event_id<>new.event_id)
begin update lite_revision set revision=revision+1; end;
create trigger lite_update_rev after update on lite_overview begin update lite_revision set revision=revision+1; end;
create trigger lite_delete_rev after delete on lite_overview begin update lite_revision set revision=revision+1; end;
