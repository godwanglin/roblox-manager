package api

import (
	"bytes"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Read cache for Open Cloud / Roblox web lookups. Data store reads share their budget with
// the live game servers, so repeated page loads must not hit Roblox every time.
//
//   - Only GET responses with status 200 are stored, keyed by path + query.
//   - Any write under /api/universes/{u}/ (or a backup restore into {u}) drops that
//     universe's entries, so the dashboard never shows its own stale write.
//   - Header "X-Refresh: 1" skips the lookup and stores the fresh response.
const (
	cacheTTL      = 5 * time.Minute
	cacheMaxItems = 3000
	cacheMaxBody  = 4 << 20
)

type cacheItem struct {
	at     time.Time
	ctype  string
	body   []byte
	prefix string // "/api/universes/<u>/" or "" for non-universe routes
}

type readCache struct {
	mu    sync.Mutex
	items map[string]*cacheItem
}

func newReadCache() *readCache { return &readCache{items: map[string]*cacheItem{}} }

// cacheable reports whether a GET path is an upstream read worth caching.
func cacheable(path string) bool {
	if strings.HasPrefix(path, "/api/users/") {
		return true
	}
	// /api/universes/{u}/<something>; the bare list and /api/universes/{u} have their own caches
	if rest, ok := strings.CutPrefix(path, "/api/universes/"); ok {
		// live server list + streamer registry (local file, updated by the tracker) are never cached
		return strings.Contains(rest, "/") && !strings.HasSuffix(path, "/servers") && !strings.Contains(rest, "/streamer")
	}
	return false
}

// universePrefix returns "/api/universes/<u>/" for paths that belong to one universe.
func universePrefix(path string) string {
	if rest, ok := strings.CutPrefix(path, "/api/universes/"); ok {
		if u, _, ok := strings.Cut(rest, "/"); ok && u != "" {
			return "/api/universes/" + u + "/"
		}
	}
	// POST /api/backups/{u}/{snap}/restore writes into universe u
	if rest, ok := strings.CutPrefix(path, "/api/backups/"); ok && strings.HasSuffix(path, "/restore") {
		if u, _, ok := strings.Cut(rest, "/"); ok && u != "" {
			return "/api/universes/" + u + "/"
		}
	}
	return ""
}

func (c *readCache) get(key string) (*cacheItem, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	it, ok := c.items[key]
	if !ok || time.Since(it.at) > cacheTTL {
		return nil, false
	}
	return it, true
}

func (c *readCache) put(key string, it *cacheItem) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.items) >= cacheMaxItems {
		var oldestK string
		var oldestT time.Time
		for k, v := range c.items {
			if time.Since(v.at) > cacheTTL {
				delete(c.items, k)
				continue
			}
			if oldestK == "" || v.at.Before(oldestT) {
				oldestK, oldestT = k, v.at
			}
		}
		if len(c.items) >= cacheMaxItems && oldestK != "" {
			delete(c.items, oldestK)
		}
	}
	c.items[key] = it
}

func (c *readCache) dropPrefix(prefix string) {
	if prefix == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, v := range c.items {
		if v.prefix == prefix {
			delete(c.items, k)
		}
	}
}

type captureWriter struct {
	http.ResponseWriter
	code int
	buf  bytes.Buffer
	over bool
}

func (w *captureWriter) WriteHeader(c int) { w.code = c; w.ResponseWriter.WriteHeader(c) }
func (w *captureWriter) Write(b []byte) (int, error) {
	if !w.over {
		if w.buf.Len()+len(b) > cacheMaxBody {
			w.over = true
			w.buf.Reset()
		} else {
			w.buf.Write(b)
		}
	}
	return w.ResponseWriter.Write(b)
}

func (s *Server) cached(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if r.Method != http.MethodGet {
			prefix := universePrefix(path)
			s.cache.dropPrefix(prefix)
			next.ServeHTTP(w, r)
			s.cache.dropPrefix(prefix) // again: a read may have raced in during the write
			return
		}
		if !cacheable(path) {
			next.ServeHTTP(w, r)
			return
		}
		key := path + "?" + r.URL.Query().Encode()
		if r.Header.Get("X-Refresh") != "1" {
			if it, ok := s.cache.get(key); ok {
				w.Header().Set("Content-Type", it.ctype)
				w.Header().Set("X-Cache", "HIT")
				w.Header().Set("X-Cache-Age", strconv.Itoa(int(time.Since(it.at).Seconds())))
				w.WriteHeader(http.StatusOK)
				w.Write(it.body)
				return
			}
		}
		w.Header().Set("X-Cache", "MISS")
		cw := &captureWriter{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(cw, r)
		if cw.code == http.StatusOK && !cw.over {
			s.cache.put(key, &cacheItem{at: time.Now(), ctype: w.Header().Get("Content-Type"), body: bytes.Clone(cw.buf.Bytes()), prefix: universePrefix(path)})
		}
	})
}
