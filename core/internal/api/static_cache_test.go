package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestStaticRevalidate(t *testing.T) {
	fsys := fstest.MapFS{"app.js": {Data: []byte("v1")}, "index.html": {Data: []byte("<html>")}}
	s := &staticTags{}
	srv := http.FileServer(http.FS(fsys))
	get := func(path, inm string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if inm != "" {
			r.Header.Set("If-None-Match", inm)
		}
		w := httptest.NewRecorder()
		s.revalidate(w, fsys, path)
		srv.ServeHTTP(w, r)
		return w
	}
	w := get("/app.js", "")
	tag := w.Header().Get("ETag")
	if w.Code != 200 || tag == "" || w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("first get: %d etag=%q cc=%q", w.Code, tag, w.Header().Get("Cache-Control"))
	}
	if w := get("/app.js", tag); w.Code != http.StatusNotModified {
		t.Fatalf("revalidate: got %d, want 304", w.Code)
	}
	fsys["app.js"] = &fstest.MapFile{Data: []byte("v2-longer")}
	if w := get("/app.js", tag); w.Code != 200 || w.Header().Get("ETag") == tag {
		t.Fatalf("after change: %d etag=%q", w.Code, w.Header().Get("ETag"))
	}
	if w := get("/", ""); w.Header().Get("ETag") == "" {
		t.Fatal("index has no ETag")
	}
}

func TestStaticPageVersions(t *testing.T) {
	fsys := fstest.MapFS{
		"app.js":     {Data: []byte("v1")},
		"app.css":    {Data: []byte("body{}")},
		"index.html": {Data: []byte(`<link rel="stylesheet" href="/app.css"><script src="/app.js" defer></script><script src="https://cdn.example/x.js"></script><script src="/missing.js"></script>`)},
	}
	s := &staticTags{}
	get := func(inm string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/", nil)
		if inm != "" {
			r.Header.Set("If-None-Match", inm)
		}
		w := httptest.NewRecorder()
		s.servePage(w, r, fsys, "index.html")
		return w
	}
	w := get("")
	body, tag := w.Body.String(), w.Header().Get("ETag")
	for _, want := range []string{`src="/app.js?v=`, `href="/app.css?v=`, `src="https://cdn.example/x.js"`, `src="/missing.js"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("page lacks %q: %s", want, body)
		}
	}
	if w.Code != 200 || tag == "" || w.Header().Get("Cache-Control") != "no-cache" || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("headers: %d etag=%q %v", w.Code, tag, w.Header())
	}
	if w := get(tag); w.Code != http.StatusNotModified {
		t.Fatalf("unchanged page: got %d, want 304", w.Code)
	}
	fsys["app.js"] = &fstest.MapFile{Data: []byte("v2-longer")}
	w2 := get(tag)
	if w2.Code != 200 || w2.Header().Get("ETag") == tag || w2.Body.String() == body {
		t.Fatalf("a changed script must change the page: %d", w2.Code)
	}
}
