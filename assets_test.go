package main

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"testing/fstest"
)

func TestDashboardAssets(t *testing.T) {
	build := func(js string) *http.ServeMux {
		mux := http.NewServeMux()
		dashboardAssets(mux, fstest.MapFS{
			"index.html": {Data: []byte(`<link href="/app.css"><script src="/app.js"></script>`)},
			"app.css":    {Data: []byte("body{}")},
			"app.js":     {Data: []byte(js)},
		})
		return mux
	}
	get := func(h http.Handler, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	paths := func(h http.Handler) []string {
		urls := regexp.MustCompile(`/assets/[a-f0-9]{64}/app\.(js|css)`).FindAllString(get(h, "/").Body.String(), -1)
		if len(urls) != 2 {
			t.Fatal(urls)
		}
		return urls
	}
	first, second := build("one"), build("two")
	a, b := paths(first), paths(second)
	if a[0] != b[0] || a[1] == b[1] || get(second, a[1]).Code != 404 {
		t.Fatal(a, b)
	}
	for i, path := range a {
		w := get(first, path)
		if w.Code != 200 || w.Body.String() != []string{"body{}", "one"}[i] || w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
			t.Fatal(path, w.Header())
		}
	}
	h := (&app{}).routes()
	for _, path := range []string{"/", "/api/websites", "/app.js"} {
		if get(h, path).Header().Get("Cache-Control") != "no-store" {
			t.Fatal(path)
		}
	}
}
