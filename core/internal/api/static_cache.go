package api

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"sync"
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
