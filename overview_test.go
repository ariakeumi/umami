package main

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOverview(t *testing.T) {
	ctx := context.Background()
	dsn := "sqlite:" + filepath.Join(t.TempDir(), "data.db")
	d, err := openDatabase(ctx, dsn, "test-password")
	if err != nil {
		t.Fatal(err)
	}
	schema, err := os.ReadFile("overview.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, err = d.Exec(`insert into website(website_id,name) values('w','Blog');
 insert into visit(public_id) values(zeroblob(16)); insert into session(public_id,website_id,browser,country) values(zeroblob(16),1,'ios','CN');
 insert into website_event(event_id,website_id,session_id,visit_id,event_type,created_at,url_path)
 values(1,1,1,1,1,cast(round(unixepoch('2025-01-02T00:00:00.000Z','subsec')*1000) as integer),'/');` + string(schema))
	if err != nil {
		t.Fatal(err)
	}
	d.Close()
	d, err = openDatabase(ctx, dsn, "")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if !d.overview {
		t.Fatal("missing overview")
	}
	p := period{time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), "day", "UTC"}
	for _, stmt := range []string{"select 1", `insert into website_event(event_id,website_id,session_id,visit_id,event_type,created_at,url_path) values(2,1,1,1,1,cast(round(unixepoch('2025-01-02T00:00:00.000Z','subsec')*1000) as integer),'/2')`, "update session set browser='edge-ios'", "update website_event set event_type=2 where event_id=1", "delete from website_event"} {
		if _, err = d.Exec(stmt); err != nil {
			t.Fatal(err)
		}
		for _, m := range []string{"stats", "pageviews", "path", "country", "browser", "referrer"} {
			q := url.Values{}
			if m != "stats" && m != "pageviews" {
				q.Set("type", m)
				m = "metrics"
			}
			var want []byte
			for _, fast := range []bool{false, true, true} {
				d.overview = fast
				sql, args, err := d.statement(m, "1", q, p)
				if err != nil {
					t.Fatal(err)
				}
				got, err := d.report(ctx, "w", m, q, p, sql, args)
				if err != nil {
					t.Fatal(err)
				}
				if !fast {
					want = got
				} else if !bytes.Equal(want, got) {
					t.Fatalf("%s %s %s", m, want, got)
				}
			}
		}
	}
}
