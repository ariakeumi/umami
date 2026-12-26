package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestSQLiteRestart(t *testing.T) {
	ctx := context.Background()
	dsn := "sqlite://" + filepath.Join(t.TempDir(), "blog.db")
	if db, err := openDatabase(ctx, dsn, ""); err == nil {
		db.Close()
		t.Fatal("initialized without admin password")
	}
	db, err := openDatabase(ctx, dsn, "sample-login")
	if err != nil {
		t.Fatal(err)
	}
	call := clientForTest(t, (&app{db: db}).routes())
	const credentials = `{"username":"admin","password":"sample-login"}`
	call("/api/auth/login", credentials, 200)
	call("/api/settings/site", `{"name":"blog"}`, 204)
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = openDatabase(ctx, dsn, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	call = clientForTest(t, (&app{db: db}).routes())
	call("/api/auth/login", credentials, 200)
	var sites struct{ Data []struct{ Name string } }
	if err = json.Unmarshal([]byte(call("/api/websites", "", 200)), &sites); err != nil || len(sites.Data) != 1 || sites.Data[0].Name != "blog" {
		t.Fatal(sites, err)
	}
}

func TestSQLiteAnalytics(t *testing.T) {
	db, err := openDatabase(context.Background(), "file:"+filepath.Join(t.TempDir(), "report.db"), "sample-login")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`insert into website(website_id,name) values('a','Blog');
 insert into visit(public_id) values('v'); insert into session(public_id,website_id) values('s',1);
 insert into website_event(event_id,website_id,session_id,visit_id,event_type,created_at,lcp) values
 ('1',1,1,1,1,'2025-01-01T15:59:58.001Z',null),
 ('2',1,1,1,1,'2025-01-01T16:00:00.000Z',null),
 ('3',1,1,1,5,'2025-01-01T16:00:01.000Z',100),
 ('4',1,1,1,5,'2025-01-01T16:00:02.000Z',200)`)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for metric, want := range map[string]string{
		"daterange":   `{"startDate":"2025-01-01T15:59:58.001Z","endDate":"2025-01-01T16:00:02.000Z"}`,
		"stats":       `{"pageviews":2,"visitors":1,"visits":1,"bounces":0,"totaltime":1}`,
		"pageviews":   `{"pageviews":[{"x":"2025-01-01T00:00:00Z","y":1},{"x":"2025-01-02T00:00:00Z","y":1}],"sessions":[{"x":"2025-01-01T00:00:00Z","y":1},{"x":"2025-01-02T00:00:00Z","y":1}]}`,
		"performance": `{"samples":2,"lcp":175.0,"inp":null,"cls":null,"fcp":null,"ttfb":null}`,
	} {
		query, args, e := db.statement(metric, "1", nil, period{start, start.Add(24 * time.Hour), "day", "Asia/Shanghai"})
		if e != nil {
			t.Fatal(e)
		}
		var got string
		if e = db.QueryRow(query, args...).Scan(&got); e != nil || got != want {
			t.Errorf("%s got %s want %s err %v", metric, got, want, e)
		}
	}
}

func TestSessionLookupTimeout(t *testing.T) {
	db, err := openDatabase(context.Background(), "file:"+filepath.Join(t.TempDir(), "auth.db"), "sample-login")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := &app{db: db}
	a.auth.tokens = map[string]session{"valid": {expires: time.Now().Add(time.Hour)}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := httptest.NewRequest("GET", "/api/websites", nil).WithContext(ctx)
	r.AddCookie(&http.Cookie{Name: "lite_session", Value: "valid"})
	w := httptest.NewRecorder()
	a.authorized(a.websites)(w, r)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("got %d", w.Code)
	}
}

func TestSQLiteMigration(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "old.db"), filepath.Join(dir, "new.db")
	schema, err := os.ReadFile("testdata/sqlite-v1.sql")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", src)
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec(string(schema) + `insert into "user"(user_id,username,password,role) values('u','admin','x','admin')`)
	raw.Close()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	old, err := openDatabase(ctx, "sqlite:"+src, "")
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	checkBlog(t, testApp(t, old))
	if err = old.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = exec.LookPath("python3"); err != nil {
		t.Skip("migration needs Python 3")
	}
	if out, err := exec.Command("python3", "migrate_sqlite.py", src, dst).CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	db, err := openDatabase(ctx, "sqlite:"+dst, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var ok bool
	err = db.QueryRow(`select count(*)=1 from event_data d join website_event e on e.event_id=d.website_event_id
 join session s using(session_id) join visit v using(visit_id) join website w on w.site_key=e.website_id
 where d.data_key='nested.n' and e.event_name='signup' and length(s.public_id)=36 and length(v.public_id)=36 and w.name='Blog'`).Scan(&ok)
	if err != nil || !ok || !db.integerIDs {
		t.Fatal(ok, err)
	}
}
