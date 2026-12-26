package api

import (
	"net/http"
	"net/http/httptest"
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
