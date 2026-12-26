package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// The panel's files are embedded in the binary, so they carry no modification time and the
// file server sent neither Last-Modified nor ETag: browsers guessed, and after an update an
// admin could keep running the old screens. Every panel file now gets a content ETag and
// "no-cache" (always revalidate; an unchanged file costs a 304, not a download).
type staticTags struct {
	mu   sync.Mutex
	tags map[string]string // path|modtime|size -> etag
}

func (s *staticTags) tag(fsys fs.FS, name string) string {
	st, err := fs.Stat(fsys, name)
	if err != nil || st.IsDir() {
		return ""
	}
	key := fmt.Sprintf("%s|%d|%d", name, st.ModTime().UnixNano(), st.Size())
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, ok := s.tags[key]; ok {
		return t
	}
	f, err := fsys.Open(name)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	t := `"` + hex.EncodeToString(h.Sum(nil))[:20] + `"`
	if s.tags == nil {
		s.tags = map[string]string{}
	}
	s.tags[key] = t
	return t
}

// revalidate sets the caching headers for the panel file name before it is served.
func (s *staticTags) revalidate(w http.ResponseWriter, fsys fs.FS, name string) {
	name = strings.TrimPrefix(name, "/")
	if name == "" {
		name = "index.html"
	}
	w.Header().Set("Cache-Control", "no-cache")
	if t := s.tag(fsys, name); t != "" {
		w.Header().Set("ETag", t)
	}
}

// A CDN can replace "no-cache" with its own browser cache time (Cloudflare's default is 4 hours),
// and then a browser keeps running the old panel after an update, even after a reload. So every
// page names its own scripts and stylesheets with their content tag (/app.js?v=...): a changed
// file has a new address and is always fetched fresh.
var assetRef = regexp.MustCompile(`(src|href)="(/[A-Za-z0-9._/-]+\.(?:js|css))"`)

// servePage serves an HTML page of the panel with its local script and stylesheet addresses versioned.
func (s *staticTags) servePage(w http.ResponseWriter, r *http.Request, fsys fs.FS, name string) {
	raw, err := fs.ReadFile(fsys, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	out := assetRef.ReplaceAllFunc(raw, func(m []byte) []byte {
		sub := assetRef.FindSubmatch(m)
		t := strings.Trim(s.tag(fsys, strings.TrimPrefix(string(sub[2]), "/")), `"`)
		if t == "" {
			return m
		}
		return []byte(fmt.Sprintf(`%s="%s?v=%s"`, sub[1], sub[2], t))
	})
	sum := sha256.Sum256(out)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:])[:20]+`"`)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(out))
}
