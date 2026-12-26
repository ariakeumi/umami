package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/oschwald/geoip2-golang"
)

//go:embed static/*
var files embed.FS

type app struct {
	db     *database
	secret string
	geo    *geoip2.Reader
	auth   sessions
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	log.Printf("database request failed: %v", err)
	w.WriteHeader(500)
}

// Only content-addressed URLs can be cached across deployments.
func dashboardAssets(mux *http.ServeMux, assets fs.FS) {
	index, err := fs.ReadFile(assets, "index.html")
	if err != nil {
		panic(err)
	}
	for _, name := range []string{"app.js", "app.css"} {
		data, err := fs.ReadFile(assets, name)
		if err != nil {
			// Unit tests may run before the web build. main checks required files.
			continue
		}
		path := fmt.Sprintf("/assets/%x/%s", sha256.Sum256(data), name)
		index = bytes.ReplaceAll(index, []byte("/"+name), []byte(path))
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
		})
	}
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(index))
	})
}

func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	assets, _ := fs.Sub(files, "static")
	static := http.FileServer(http.FS(assets))
	dashboardAssets(mux, assets)
	mux.HandleFunc("GET /images/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=86400")
		static.ServeHTTP(w, r)
	})
	mux.HandleFunc("/api/send", a.collect)
	mux.HandleFunc("GET /api/heartbeat", func(w http.ResponseWriter, r *http.Request) {
		if err := a.db.PingContext(r.Context()); err != nil {
			w.WriteHeader(503)
			return
		}
		reply(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /script.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		static.ServeHTTP(w, r)
	})
	if alias := os.Getenv("TRACKER_SCRIPT_NAME"); alias != "" && alias != "script.js" {
		mux.HandleFunc("GET /"+alias, func(w http.ResponseWriter, r *http.Request) {
			r.URL.Path = "/script.js"
			mux.ServeHTTP(w, r)
		})
	}
	private := http.NewServeMux()
	private.HandleFunc("GET /api/settings", a.authorized(a.settings))
	private.HandleFunc("POST /api/settings/{action}", a.authorized(a.modify))
	private.HandleFunc("POST /api/auth/login", a.login)
	private.HandleFunc("POST /api/auth/logout", a.logout)
	private.HandleFunc("GET /api/websites", a.authorized(a.websites))
	private.HandleFunc("GET /api/websites/{id}/{metric}", a.authorized(a.analytics))
	mux.Handle("/api/", http.NewCrossOriginProtection().Handler(private))
	mux.Handle("/", static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: https://icons.duckduckgo.com; frame-ancestors 'none'")
		w.Header().Set("Cache-Control", "no-store")
		timeout := 15 * time.Second
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/websites/") {
			timeout = 55 * time.Second
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		mux.ServeHTTP(w, r.WithContext(ctx))
	})
}

func main() {
	for _, name := range []string{"app.js", "app.css", "script.js"} {
		if _, err := fs.Stat(files, "static/"+name); err != nil {
			log.Fatal("missing frontend assets: run make -C lite build")
		}
	}
	secret, url := os.Getenv("APP_SECRET"), os.Getenv("DATABASE_URL")
	if len(secret) < 32 || secret == "replace-me-with-a-random-string" || url == "" {
		log.Fatal("set DATABASE_URL and APP_SECRET (at least 32 characters)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := openDatabase(ctx, url, os.Getenv("SQLITE_ADMIN_PASSWORD"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	// Fail before accepting public collection if this is an older or empty schema.
	if _, err = db.ExecContext(ctx, `select w.reset_at,e.lcp,s.distinct_id
 from website w,website_event e,session s where false`); err != nil {
		log.Fatal("incompatible Umami schema: ", err)
	}
	if _, err = db.ExecContext(ctx, db.account()+" limit 0"); err != nil {
		log.Fatal("incompatible account schema: ", err)
	}
	a := app{db: db, secret: secret}
	if path := os.Getenv("GEOIP_DB"); path != "" {
		a.geo, err = geoip2.Open(path)
		if err != nil {
			log.Fatal(err)
		}
		defer a.geo.Close()
	}
	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = "127.0.0.1:3000"
	}
	go func() {
		for range time.Tick(time.Hour) {
			if err := a.prune(context.Background()); err != nil {
				log.Printf("retention cleanup failed: %v", err)
			}
		}
	}()
	srv := http.Server{Addr: addr, Handler: a.routes(), ReadTimeout: 8 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second}
	log.Printf("Umami Lite listening on %s", addr)
	log.Fatal(srv.ListenAndServe())
}
