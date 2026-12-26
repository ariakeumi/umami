package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestGuard(t *testing.T) {
	h := (&app{}).routes()
	for _, path := range []string{"/api/websites", "/api/websites/abc/stats"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != 401 {
			t.Fatal(w.Code)
		}
	}
	if _, _, e := (&database{}).statement("metrics", "", url.Values{"type": {"bad"}}, period{}); e == nil {
		t.Fatal("invalid column")
	}
}

const testDate = "2025-01-01"

func TestPostgres(t *testing.T) {
	url := os.Getenv("LITE_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set LITE_TEST_DATABASE_URL")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, `
 set timezone='UTC';
 create temporary table website_event(website_id uuid default '00000000-0000-0000-0000-000000000001',
 session_id int,visit_id int,event_type int,created_at timestamptz);
 insert into pg_temp.website_event(session_id,visit_id,event_type,created_at) values
 (1,1,1,'2025-01-01 15:59:00'),(1,1,2,'2025-01-01 15:59:03.9'),
 (1,1,5,'2025-01-01 15:59:58'),(1,2,1,'2025-01-01 16:00:00'),
 (2,3,2,'2025-01-01 16:00:00'),(1,4,1,'2025-01-01 16:01:00'),
 (1,4,1,'2025-01-01 16:01:02');
 insert into pg_temp.website_event values('00000000-0000-0000-0000-000000000002',9,9,1,now());`)
	if err != nil {
		t.Fatal(err)
	}

	check := func(path, date, want string) {
		t.Helper()
		start, _ := time.Parse("2006-01-02", date)
		if path == "active" {
			start = time.Now().Add(-5 * time.Minute)
		}
		sql, args, e := (&database{}).statement(path, "00000000-0000-0000-0000-000000000001", nil, period{start, start.Add(24 * time.Hour), "day", "Asia/Shanghai"})
		if e != nil {
			t.Fatal(e)
		}
		var result []byte
		if e = conn.QueryRow(ctx, sql, args...).Scan(&result); e != nil {
			t.Fatal(e)
		}
		var a, b any
		if json.Unmarshal(result, &a) != nil || json.Unmarshal([]byte(want), &b) != nil || !reflect.DeepEqual(a, b) {
			t.Errorf("%s got %s want %s", path, result, want)
		}
	}
	check("stats", testDate, `{"pageviews":4,"visitors":1,"visits":3,"bounces":1,"totaltime":5}`)
	check("pageviews", testDate, `{"pageviews":[{"x":"2025-01-01T00:00:00Z","y":1},{"x":"2025-01-02T00:00:00Z","y":3}],"sessions":[{"x":"2025-01-01T00:00:00Z","y":1},{"x":"2025-01-02T00:00:00Z","y":1}]}`)
	check("pageviews", strings.ReplaceAll(testDate, "2025", "2024"), `{"pageviews":[],"sessions":[]}`)
	check("daterange", testDate, `{"startDate":"2025-01-01T15:59:00.000Z","endDate":"2025-01-01T16:01:02.000Z"}`)
	if _, err = conn.Exec(ctx, "insert into pg_temp.website_event(session_id,visit_id,event_type,created_at) values(1,5,1,now()),(1,5,1,now())"); err != nil {
		t.Fatal(err)
	}
	check("active", testDate, `{"visitors":1}`)
}
