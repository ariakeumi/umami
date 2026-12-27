package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"golang.org/x/crypto/bcrypt"
)

func testBackends(t *testing.T, run func(*testing.T, *app)) {
	t.Run("sqlite", func(t *testing.T) {
		db, err := openDatabase(context.Background(), "sqlite:"+filepath.Join(t.TempDir(), "lite.db"), "sample-login")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		run(t, testApp(t, db))
	})
	if dsn := os.Getenv("LITE_TEST_DATABASE_URL"); dsn != "" {
		t.Run("postgres", func(t *testing.T) { run(t, testApp(t, testPostgres(t, dsn))) })
	}
}

func testPostgres(t *testing.T, dsn string) *database {
	ctx := context.Background()
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "lite_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	cfg.RuntimeParams["search_path"] = schema
	pool := &database{DB: stdlib.OpenDB(*cfg)}
	t.Cleanup(func() { pool.Close() })
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := pool.ExecContext(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	exec("create schema " + schema)
	t.Cleanup(func() { exec("drop schema " + schema + " cascade") })
	files, err := filepath.Glob("testdata/migrations/*/migration.sql")
	if err != nil || len(files) == 0 {
		t.Fatal("missing migrations")
	}
	for _, path := range files {
		sql, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		exec(strings.ReplaceAll(string(sql), `CREATE EXTENSION IF NOT EXISTS "pgcrypto";`, ""))
	}
	return pool
}
func testApp(t *testing.T, pool *database) *app {
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.ExecContext(context.Background(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("sample-login"), bcrypt.MinCost)
	exec(`update "user" set password=$1 where username='admin'`, string(hash))
	exec(`insert into website(website_id,name,domain,user_id)
 select '00000000-0000-0000-0000-000000000001','Blog','blog.example',user_id from "user" where username='admin'`)
	exec(`insert into website(website_id,name) values('00000000-0000-0000-0000-000000000002','Other')`)
	return &app{db: pool, secret: uuid.NewString()}
}

func clientForTest(t *testing.T, h http.Handler) func(string, string, int) string {
	var cookie *http.Cookie
	var cache string
	return func(path, body string, status int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 Chrome/130.0.0.0 Safari/537.36")
		r.Header.Set("X-Umami-Cache", cache)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s got %d want %d: %s", path, w.Code, status, w.Body)
		}
		if path == "/api/auth/login" && status == 200 {
			cookie = w.Result().Cookies()[0]
		}
		if path == "/api/send" && status == 200 {
			var v map[string]string
			json.Unmarshal(w.Body.Bytes(), &v)
			cache = v["cache"]
		}
		return w.Body.String()
	}
}

func TestBlog(t *testing.T) { testBackends(t, checkBlog) }
func checkBlog(t *testing.T, a *app) {
	h := a.routes()
	ctx := context.Background()
	const site = "00000000-0000-0000-0000-000000000001"
	const prefix = "/api/websites/" + site + "/"
	call := clientForTest(t, h)
	send := func(kind, fields string, status int) map[string]string {
		t.Helper()
		b := call("/api/send", `{"type":"`+kind+`","payload":{"website":"`+site+`","hostname":"blog.example","url":"/hello?utm_source=news","language":"zh-CN","screen":"1280x720",`+fields+`}}`, status)
		var v map[string]string
		if status == 200 {
			if json.Unmarshal([]byte(b), &v) != nil || v["cache"] == "" {
				t.Fatal(b)
			}
		}
		return v
	}
	call(prefix+"stats", "", 401)
	call("/api/send", `{"type":"event","payload":{"website":"bad"}}`, 400)
	page := send("event", `"referrer":"https://www.google.com/search?q=blog"`, 200)
	id := send("identify", `"id":"alice","data":{"plan":"free"}`, 200)
	event := send("event", `"id":"alice","name":"signup","data":{"nested":{"n":1.25},"active":true}`, 200)
	if id["sessionId"] != page["sessionId"] || event["visitId"] != page["visitId"] {
		t.Fatal("identity split")
	}
	send("performance", `"lcp":2020.5,"cls":0.05`, 200)
	const credentials = `{"username":"admin","password":"sample-login"}`
	call("/api/auth/login", credentials, 200)
	call("/api/websites/00000000-0000-0000-0000-000000000002/stats", "", 404)
	call(prefix+"stats?unit=bad", "", 400)
	call(prefix+"metrics?type=unknown", "", 400)
	for k := range dimensions {
		call(prefix+"metrics?type="+k, "", 200)
	}
	for route, want := range map[string]string{
		"active": `"visitors":1`, "stats": `"pageviews":1`, "pageviews?compare=prev": `"compare"`,
		"stats?path=%2Fhello&browser=Chrome": `"visitors":1`, "stats?country=XY": `"visitors":0`,
		"metrics?type=utmSource": "news", "metrics?type=event": "signup", "metrics?type=referrer": "google.com",
		"metrics?type=language": "zh", "events": "signup", "sessions": page["sessionId"], "performance": "2020.5", "realtime": "/hello", "daterange": "startDate",
	} {
		if got := call(prefix+route, "", 200); !strings.Contains(got, want) {
			t.Errorf("%s %s missing %s", route, got, want)
		}
	}
	// Deliberately fail the final write and verify the preceding event was rolled back.
	exec := func(sql string) {
		if _, e := a.db.ExecContext(ctx, sql); e != nil {
			t.Fatal(e)
		}
	}
	if a.db.sqlite {
		exec("create trigger test_fail before insert on event_data when new.data_key='fail' begin select raise(abort,'fail'); end")
	} else {
		exec("alter table event_data add constraint test_fail check(data_key<>'fail')")
	}
	send("event", `"name":"broken","data":{"fail":true}`, 500)
	var ok bool
	if e := a.db.QueryRowContext(ctx, `select (select count(*) from website_event)=3
 and exists(select 1 from event_data where data_key='nested.n' and number_value=1.25)
 and exists(select 1 from session_data where data_key='plan' and string_value='free')`).Scan(&ok); e != nil || !ok {
		t.Fatal("atomic write", e)
	}
	if _, err := a.db.ExecContext(ctx, "update website set reset_at=$1", a.db.timestampForResetTest(time.Now())); err != nil {
		t.Fatal(err)
	}
	if got := call(prefix+"stats", "", 200); !strings.Contains(got, `"pageviews":0`) {
		t.Fatal(got)
	}
	call("/api/auth/logout", "{}", 204)
	call(prefix+"stats", "", 401)
	exec(`update "user" set two_factor_required=true`)
	call("/api/auth/login", credentials, 401)
}

func TestSettings(t *testing.T) { testBackends(t, checkSettings) }
func checkSettings(t *testing.T, a *app) {
	h := a.routes()
	ctx := context.Background()
	admin, other := clientForTest(t, h), clientForTest(t, h)
	const site = "00000000-0000-0000-0000-000000000001"
	const path = "/api/settings/"
	admin("/api/settings", "", 401)
	admin("/api/auth/login", `{"username":"admin","password":"sample-login"}`, 200)
	admin(path+"site", `{"name":"second","domain":"two.example"}`, 204)
	admin(path+"site", `{"id":"`+site+`","name":"updated"}`, 204)
	admin(path+"add-user", `{"current":"sample-login","username":"reader","password":"sample-login","role":"view-only"}`, 204)
	other("/api/auth/login", `{"username":"reader","password":"sample-login"}`, 200)
	var info struct {
		ID    string
		Users []any
	}
	if json.Unmarshal([]byte(other("/api/settings", "", 200)), &info) != nil || info.Users != nil {
		t.Fatal("user visibility")
	}
	other(path+"site", `{"name":"blocked"}`, 403)
	other(path+"role", `{"id":"`+info.ID+`","role":"admin","current":"sample-login"}`, 403)
	admin(path+"role", `{"id":"`+info.ID+`","role":"user","current":"sample-login"}`, 204)
	other(path+"delete-site", `{"id":"`+site+`"}`, 404)
	other(path+"site", `{"name":"allowed"}`, 204)
	other(path+"account", `{"username":"new","password":"changed-login","current":"wrong"}`, 403)
	other(path+"account", `{"username":"new","password":"changed-login","current":"sample-login"}`, 204)
	other("/api/settings", "", 401)
	other("/api/auth/login", `{"username":"new","password":"changed-login"}`, 200)
	admin("/api/send", `{"type":"event","payload":{"website":"`+site+`","hostname":"blog.example","url":"/","name":"test","data":{"n":1}}}`, 200)
	if _, err := a.db.ExecContext(ctx, `update website_event set created_at=$1`, a.db.timestamp(time.Now().AddDate(0, 0, -100))); err != nil {
		t.Fatal(err)
	}
	for _, days := range []string{"180", "90"} {
		admin(path+"retention", `{"id":"`+site+`","current":"sample-login","days":`+days+`}`, 204)
		if err := a.prune(ctx); err != nil {
			t.Fatal(err)
		}
		var exists bool
		if err := a.db.QueryRowContext(ctx, "select exists(select 1 from website_event)").Scan(&exists); err != nil || exists != (days == "180") {
			t.Fatal(days, err)
		}
	}
	admin(path+"delete-site", `{"id":"`+site+`"}`, 204)
	if strings.Contains(admin("/api/websites", "", 200), site) {
		t.Fatal("deleted site visible")
	}
}

func TestBrowserNormalization(t *testing.T) { testBackends(t, checkBrowserNormalization) }
func checkBrowserNormalization(t *testing.T, a *app) {
	for _, pair := range [][2]string{
		{"chrome", "Chrome"}, {"CHROME", "Chrome"}, {"crios", "Chrome"},
		{"fxios", "Firefox"}, {"edge-chromium", "Edge"}, {"ios", "Safari"},
		{"opera-mini", "Opera Mini"}, {"samsung", "Samsung Browser"},
		{"chromium-webview", "Chrome (webview)"}, {" custom ", "Custom"},
	} {
		query := "with v(name) as (values (cast($1 as text)), (cast($2 as text))) select " + browserSQL("name") + ", count(*) from v where " + browserSQL("name") + "=" + browserSQL("$1") + " group by 1"
		var name string
		var count int
		err := a.db.QueryRowContext(context.Background(), query, pair[0], pair[1]).Scan(&name, &count)
		if err != nil || name != pair[1] || count != 2 {
			t.Errorf("%q: got %q count %d, err %v", pair, name, count, err)
		}
	}
}

func (db *database) timestampForResetTest(t time.Time) any {
	if db.sqlite {
		return t.UTC().Format(sqliteTime)
	}
	return t
}
